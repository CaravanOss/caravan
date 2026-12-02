// Package server exposes the Ward HTTP API and the web interface.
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

	"github.com/Ward-Oss/ward/internal/config"
	"github.com/Ward-Oss/ward/internal/nomadx"
	"github.com/Ward-Oss/ward/internal/reconcile"
	"github.com/Ward-Oss/ward/internal/ui"
	"github.com/Ward-Oss/ward/internal/version"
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

// Server serves the API and the UI.
type Server struct {
	cfg  config.Agent
	ctrl Controller
	log  *slog.Logger
	mux  *http.ServeMux
}

// New returns a server.
func New(cfg config.Agent, ctrl Controller, log *slog.Logger) *Server {
	s := &Server{cfg: cfg, ctrl: ctrl, log: log, mux: http.NewServeMux()}

	s.mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("ok\n"))
	})
	s.mux.HandleFunc("POST /api/v1/webhooks/git", s.webhook)

	api := http.NewServeMux()
	api.HandleFunc("GET /api/v1/status", s.status)
	api.HandleFunc("GET /api/v1/applications", s.listApps)
	api.HandleFunc("GET /api/v1/applications/{name}", s.getApp)
	api.HandleFunc("GET /api/v1/applications/{name}/history", s.history)
	api.HandleFunc("POST /api/v1/applications/{name}/refresh", s.refresh)
	api.HandleFunc("POST /api/v1/applications/{name}/sync", s.sync)
	api.HandleFunc("POST /api/v1/applications/{name}/jobs/{job}/promote", s.promote)
	api.HandleFunc("/api/", func(w http.ResponseWriter, _ *http.Request) {
		writeError(w, http.StatusNotFound, "not_found", "Unknown API endpoint.")
	})
	s.mux.Handle("/api/", s.authenticate(api))

	if cfg.UI {
		s.mux.Handle("/", ui.Handler())
	}
	return s
}

// ServeHTTP implements http.Handler.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:")
	s.mux.ServeHTTP(w, r)
}

// authenticate checks the API token and protects state-changing requests
// against cross-site requests.
func (s *Server) authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.cfg.APIToken != "" {
			got := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")
			if subtle.ConstantTimeCompare([]byte(got), []byte(s.cfg.APIToken)) != 1 {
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
	resp := statusResponse{Version: version.Version, Commit: version.Commit, AuthRequired: s.cfg.APIToken != ""}
	info, err := s.ctrl.ClusterInfo(ctx)
	resp.Cluster = clusterInfo{Info: info, Connected: err == nil}
	if err != nil {
		resp.Cluster.Error = err.Error()
	}
	for _, a := range s.ctrl.List() {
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

func (s *Server) listApps(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"applications": s.ctrl.List()})
}

func (s *Server) getApp(w http.ResponseWriter, r *http.Request) {
	app, err := s.ctrl.Get(r.PathValue("name"))
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, app)
}

func (s *Server) history(w http.ResponseWriter, r *http.Request) {
	ops, err := s.ctrl.History(r.PathValue("name"))
	if err != nil {
		s.fail(w, err)
		return
	}
	if ops == nil {
		ops = []reconcile.Operation{}
	}
	writeJSON(w, http.StatusOK, map[string]any{"operations": ops})
}

func (s *Server) refresh(w http.ResponseWriter, r *http.Request) {
	if err := s.ctrl.Refresh(r.PathValue("name")); err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "refresh queued"})
}

func (s *Server) sync(w http.ResponseWriter, r *http.Request) {
	var req reconcile.SyncRequest
	if err := json.NewDecoder(io.LimitReader(r.Body, 1<<16)).Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "bad_request", "The request body is not valid JSON.")
		return
	}
	if ua := r.Header.Get("User-Agent"); strings.HasPrefix(ua, "ward-cli") {
		req.InitiatedBy = "user (CLI)"
	} else {
		req.InitiatedBy = "user (web UI)"
	}
	id, err := s.ctrl.Sync(r.PathValue("name"), req)
	if err != nil {
		s.fail(w, err)
		return
	}
	s.log.Info("sync requested", "app", r.PathValue("name"), "operation", id, "dryRun", req.DryRun, "prune", req.Prune)
	writeJSON(w, http.StatusAccepted, map[string]string{"operationId": id})
}

func (s *Server) promote(w http.ResponseWriter, r *http.Request) {
	if err := s.ctrl.Promote(r.Context(), r.PathValue("name"), r.PathValue("job")); err != nil {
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
	if secret := s.cfg.WebhookSecret; secret != "" && !verifyWebhook(r, body, secret) {
		writeError(w, http.StatusUnauthorized, "unauthorized", "Invalid webhook signature.")
		return
	}
	s.ctrl.RefreshAll()
	writeJSON(w, http.StatusAccepted, map[string]string{"status": "refresh queued"})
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
