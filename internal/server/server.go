// Package server exposes the Caravan HTTP API and the web interface.
package server

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"strings"
	"time"

	"github.com/CaravanOss/caravan/internal/config"
	"github.com/CaravanOss/caravan/internal/metrics"
	"github.com/CaravanOss/caravan/internal/nomadx"
	"github.com/CaravanOss/caravan/internal/reconcile"
	"github.com/CaravanOss/caravan/internal/ui"
	"github.com/CaravanOss/caravan/internal/version"
)

// Controller is the part of the reconciliation controller used by the API.
type Controller interface {
	List() []reconcile.Application
	Get(name string) (reconcile.Application, error)
	History(name string) ([]reconcile.Operation, error)
	Refresh(name string) error
	RefreshAll()
	Sync(name string, req reconcile.SyncRequest) (string, error)
	Promote(ctx context.Context, name, job string) error
	ClusterInfo(ctx context.Context) (nomadx.Info, error)
}

// Auth checks API tokens.
type Auth interface {
	AuthRequired() bool
	CheckToken(token string) bool
}

// Options configures a server.
type Options struct {
	// Agent returns the current agent settings.
	Agent func() config.Agent
	// Controller returns the current controller, or nil when it is not
	// running (for example while the cluster connection is invalid).
	Controller func() Controller
	// Admin, when set, serves the configuration endpoints.
	Admin Admin
	Auth  Auth
	// Mode is "file" or "ui".
	Mode string
	// Managed tells whether a control plane gives the agent its
	// applications and repositories.
	Managed func() bool
	// Configured reports whether the Nomad cluster is known.
	Configured func() bool
	UI         bool
	Logger     *slog.Logger
}

// Server serves the API and the UI.
type Server struct {
	opts    Options
	log     *slog.Logger
	mux     *http.ServeMux
	tickets tickets
}

type staticAuth struct{ token string }

func (a staticAuth) AuthRequired() bool { return a.token != "" }
func (a staticAuth) CheckToken(t string) bool {
	return a.token == "" || subtle.ConstantTimeCompare([]byte(t), []byte(a.token)) == 1
}

// Static returns a server for a fixed configuration and controller.
func Static(cfg config.Agent, ctrl Controller, log *slog.Logger) *Server {
	return New(Options{
		Agent:      func() config.Agent { return cfg },
		Controller: func() Controller { return ctrl },
		Auth:       staticAuth{cfg.APIToken},
		Mode:       "file",
		UI:         cfg.UI,
		Logger:     log,
	})
}

// New returns a server.
func New(opts Options) *Server {
	s := &Server{opts: opts, log: opts.Logger, mux: http.NewServeMux()}

	s.mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok\n"))
	})
	s.mux.HandleFunc("POST /api/v1/webhooks/git", s.webhook)
	s.mux.HandleFunc("GET /metrics", s.metrics)

	api := http.NewServeMux()
	api.HandleFunc("GET /api/v1/status", s.status)
	api.HandleFunc("GET /api/v1/applications", func(w http.ResponseWriter, r *http.Request) {
		// Before Nomad is configured there is simply no application yet.
		if ctrl := s.opts.Controller(); ctrl != nil {
			s.listApps(w, r, ctrl)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"applications": []reconcile.Application{}})
	})
	api.HandleFunc("GET /api/v1/applications/{name}", s.withCtrl(s.getApp))
	api.HandleFunc("GET /api/v1/applications/{name}/history", s.withCtrl(s.history))
	api.HandleFunc("POST /api/v1/applications/{name}/refresh", s.withCtrl(s.refresh))
	api.HandleFunc("POST /api/v1/applications/{name}/sync", s.withCtrl(s.sync))
	api.HandleFunc("POST /api/v1/applications/{name}/jobs/{job}/promote", s.withCtrl(s.promote))
	s.inspectRoutes(api)
	// The console WebSocket authenticates with a ticket from the API.
	s.mux.HandleFunc("GET /api/v1/console", s.console)
	if opts.Admin != nil {
		s.configRoutes(api)
	}
	api.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, "not_found", "Unknown API endpoint.")
	})
	s.mux.Handle("/api/", s.authenticate(api))

	if opts.UI {
		s.mux.Handle("/", ui.Handler())
	}
	return s
}

// ctrlHandler is a handler that needs the controller.
type ctrlHandler func(w http.ResponseWriter, r *http.Request, ctrl Controller)

func (s *Server) withCtrl(h ctrlHandler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctrl := s.opts.Controller()
		if ctrl == nil {
			writeError(w, http.StatusServiceUnavailable, "not_running", "Caravan is not connected to Nomad. Check the cluster settings.")
			return
		}
		h(w, r, ctrl)
	}
}

// ServeHTTP implements http.Handler.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; connect-src 'self' ws: wss:; style-src 'self' 'unsafe-inline'; img-src 'self' data:; base-uri 'self'; form-action 'self'; frame-ancestors 'none'")
	s.mux.ServeHTTP(w, r)
}

// authenticate checks the API token and protects state-changing requests
// against cross-site requests.
func (s *Server) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.opts.Auth.AuthRequired() {
			got, ok := bearerToken(r)
			if !ok || !s.opts.Auth.CheckToken(got) {
				writeError(w, http.StatusUnauthorized, "unauthorized", "A valid API token is required.")
				return
			}
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			// Browsers cannot send a JSON body cross-origin without a CORS
			// preflight, which this server never allows.
			mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
			if mt != "application/json" {
				writeError(w, http.StatusUnsupportedMediaType, "bad_content_type", "Requests must use Content-Type: application/json.")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

type statusResponse struct {
	Version      string       `json:"version"`
	Commit       string       `json:"commit"`
	Cluster      clusterInfo  `json:"cluster"`
	Applications statusCounts `json:"applications"`
	AuthRequired bool         `json:"authRequired"`
	// Mode is "ui" when the configuration is edited in the web interface,
	// "file" when it comes from a configuration file.
	Mode string `json:"mode"`
	// Managed is true when a control plane gives the agent its
	// applications and repositories: they are read-only here.
	Managed     bool   `json:"managed"`
	ExternalURL string `json:"externalUrl,omitempty"`
	// SetupNeeded is true until the Nomad cluster is configured.
	SetupNeeded bool `json:"setupNeeded"`
	Console     bool `json:"console"`
}

type clusterInfo struct {
	nomadx.Info
	Connected bool   `json:"connected"`
	Error     string `json:"error,omitempty"`
}

type statusCounts struct {
	Total       int `json:"total"`
	Synced      int `json:"synced"`
	OutOfSync   int `json:"outOfSync"`
	Healthy     int `json:"healthy"`
	Progressing int `json:"progressing"`
	Degraded    int `json:"degraded"`
}

func (s *Server) status(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	resp := statusResponse{
		Version: version.Version, Commit: version.Commit, AuthRequired: s.opts.Auth.AuthRequired(),
		Mode: s.opts.Mode, Managed: s.opts.Managed != nil && s.opts.Managed(), ExternalURL: s.opts.Agent().ExternalURL,
		SetupNeeded: s.opts.Configured != nil && !s.opts.Configured(),
		Console:     s.opts.Agent().Console,
	}
	ctrl := s.opts.Controller()
	if ctrl == nil {
		resp.Cluster.Error = "Caravan is not connected to Nomad yet."
		writeJSON(w, http.StatusOK, resp)
		return
	}
	info, err := ctrl.ClusterInfo(ctx)
	resp.Cluster = clusterInfo{Info: info, Connected: err == nil}
	if err != nil {
		resp.Cluster.Error = err.Error()
	}
	for _, a := range ctrl.List() {
		resp.Applications.Total++
		switch a.Sync.Status {
		case reconcile.Synced:
			resp.Applications.Synced++
		case reconcile.OutOfSync:
			resp.Applications.OutOfSync++
		}
		switch a.Health.Status {
		case "Healthy":
			resp.Applications.Healthy++
		case "Progressing", "Suspended":
			resp.Applications.Progressing++
		case "Degraded", "Missing":
			resp.Applications.Degraded++
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) listApps(w http.ResponseWriter, _ *http.Request, ctrl Controller) {
	writeJSON(w, http.StatusOK, map[string]any{"applications": ctrl.List()})
}

func (s *Server) getApp(w http.ResponseWriter, r *http.Request, ctrl Controller) {
	app, err := ctrl.Get(r.PathValue("name"))
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, app)
}

func (s *Server) history(w http.ResponseWriter, r *http.Request, ctrl Controller) {
	ops, err := ctrl.History(r.PathValue("name"))
	if err != nil {
		s.fail(w, err)
		return
	}
	if ops == nil {
		ops = []reconcile.Operation{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"operations": ops})
}

func (s *Server) refresh(w http.ResponseWriter, r *http.Request, ctrl Controller) {
	if err := ctrl.Refresh(r.PathValue("name")); err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "refresh queued"})
}

func (s *Server) sync(w http.ResponseWriter, r *http.Request, ctrl Controller) {
	var req reconcile.SyncRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "bad_request", "The request body is not valid JSON.")
		return
	}
	if ua := r.Header.Get("User-Agent"); strings.HasPrefix(ua, "caravan-cli") {
		req.InitiatedBy = "user (CLI)"
	} else {
		req.InitiatedBy = "user (web UI)"
	}
	id, err := ctrl.Sync(r.PathValue("name"), req)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.log.Info("sync requested", "app", r.PathValue("name"), "operation", id, "dryRun", req.DryRun, "prune", req.Prune, "revision", req.Revision)
	writeJSON(w, http.StatusAccepted, map[string]string{"operationId": id})
}

func (s *Server) promote(w http.ResponseWriter, r *http.Request, ctrl Controller) {
	if err := ctrl.Promote(r.Context(), r.PathValue("name"), r.PathValue("job")); err != nil {
		s.fail(w, err)
		return
	}
	s.log.Info("deployment promoted", "app", r.PathValue("name"), "job", r.PathValue("job"))
	writeJSON(w, http.StatusOK, map[string]string{"status": "promoted"})
}

// webhook refreshes every application when a Git provider reports a push.
// GitHub/Gitea/Forgejo signatures and GitLab tokens are supported.
func (s *Server) webhook(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "Cannot read the request body.")
		return
	}
	if secret := s.opts.Agent().WebhookSecret; secret != "" {
		if !verifyWebhook(r, body, secret) {
			writeError(w, http.StatusUnauthorized, "unauthorized", "Invalid webhook signature.")
			return
		}
	} else if s.opts.Auth.AuthRequired() {
		if got, ok := bearerToken(r); !ok || !s.opts.Auth.CheckToken(got) {
			writeError(w, http.StatusUnauthorized, "unauthorized", "Configure a webhook secret or authenticate with the API token.")
			return
		}
	}
	if ctrl := s.opts.Controller(); ctrl != nil {
		ctrl.RefreshAll()
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "refresh queued"})
}

// metrics serves Prometheus metrics, protected by the metrics token when one
// is set.
func (s *Server) metrics(w http.ResponseWriter, r *http.Request) {
	if tok := s.opts.Agent().MetricsToken; tok != "" {
		got, ok := bearerToken(r)
		if !ok || subtle.ConstantTimeCompare([]byte(got), []byte(tok)) != 1 {
			writeError(w, http.StatusUnauthorized, "unauthorized", "A valid metrics token is required.")
			return
		}
	}
	metrics.Handler().ServeHTTP(w, r)
}

func bearerToken(r *http.Request) (string, bool) {
	scheme, token, ok := strings.Cut(r.Header.Get("Authorization"), " ")
	if !ok || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	token = strings.TrimSpace(token)
	if token == "" {
		return "", false
	}
	return token, true
}

func verifyWebhook(r *http.Request, body []byte, secret string) bool {
	if tok := r.Header.Get("X-Gitlab-Token"); tok != "" {
		return subtle.ConstantTimeCompare([]byte(tok), []byte(secret)) == 1
	}
	sig := r.Header.Get("X-Hub-Signature-256")
	if sig == "" {
		sig = r.Header.Get("X-Gitea-Signature")
		if sig != "" {
			sig = "sha256=" + sig
		}
	}
	if !strings.HasPrefix(sig, "sha256=") {
		return false
	}
	want, err := hex.DecodeString(strings.TrimPrefix(sig, "sha256="))
	if err != nil {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return hmac.Equal(mac.Sum(nil), want)
}

func (s *Server) fail(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, reconcile.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "This application does not exist.")
	case errors.Is(err, reconcile.ErrBusy):
		writeError(w, http.StatusConflict, "busy", "An operation is already running for this application. Wait for it to finish.")
	case errors.Is(err, reconcile.ErrNoDeployment):
		writeError(w, http.StatusConflict, "no_deployment", "There is no deployment waiting for promotion.")
	default:
		writeError(w, http.StatusInternalServerError, "internal", err.Error())
	}
}

type apiError struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func writeError(w http.ResponseWriter, status int, code, msg string) {
	var e apiError
	e.Error.Code, e.Error.Message = code, msg
	writeJSON(w, status, e)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
