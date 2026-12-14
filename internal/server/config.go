package server

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/CaravanOss/caravan/internal/agent"
	"github.com/CaravanOss/caravan/internal/config"
	"github.com/CaravanOss/caravan/internal/gitsrc"
	"github.com/CaravanOss/caravan/internal/nomadx"
)

// Admin changes the configuration of the agent.
type Admin interface {
	View() agent.View
	SetCluster(c config.ClusterDoc) error
	SetSettings(s config.SettingsDoc) error
	PutRepository(name string, r config.RepositoryDoc) error
	DeleteRepository(name string) error
	PutApplication(name string, a config.ApplicationDoc) error
	DeleteApplication(ctx context.Context, name string, stopJobs bool) error
	PutNotification(name string, n config.NotificationDoc) error
	DeleteNotification(name string) error
	RotateToken() (string, error)
	TestCluster(ctx context.Context, c config.ClusterDoc, stateNamespace string) (nomadx.Info, error)
	TestRepository(ctx context.Context, r config.RepositoryDoc, revision string) (gitsrc.Commit, error)
	TestNotification(ctx context.Context, n config.NotificationDoc) error
}

func (s *Server) configRoutes(mux *http.ServeMux) {
	a := s.opts.Admin
	mux.HandleFunc("GET /api/v1/config", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, a.View())
	})

	mux.HandleFunc("PUT /api/v1/config/cluster", s.change(func(r *http.Request) error {
		var c config.ClusterDoc
		if err := decode(r, &c); err != nil {
			return err
		}
		return a.SetCluster(c)
	}))
	mux.HandleFunc("POST /api/v1/config/cluster/test", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			config.ClusterDoc
			StateNamespace string `json:"stateNamespace"`
		}
		if err := decode(r, &body); err != nil {
			s.configError(w, err)
			return
		}
		info, err := a.TestCluster(r.Context(), body.ClusterDoc, body.StateNamespace)
		if err != nil {
			writeError(w, http.StatusBadRequest, "test_failed", tlsHint(err.Error()))
			return
		}
		writeJSON(w, http.StatusOK, info)
	})
	mux.HandleFunc("PUT /api/v1/config/settings", s.change(func(r *http.Request) error {
		var c config.SettingsDoc
		if err := decode(r, &c); err != nil {
			return err
		}
		return a.SetSettings(c)
	}))

	mux.HandleFunc("POST /api/v1/config/repositories", s.change(func(r *http.Request) error {
		var c config.RepositoryDoc
		if err := decode(r, &c); err != nil {
			return err
		}
		return a.PutRepository("", c)
	}))
	mux.HandleFunc("PUT /api/v1/config/repositories/{name}", s.change(func(r *http.Request) error {
		var c config.RepositoryDoc
		if err := decode(r, &c); err != nil {
			return err
		}
		return a.PutRepository(r.PathValue("name"), c)
	}))
	mux.HandleFunc("DELETE /api/v1/config/repositories/{name}", s.change(func(r *http.Request) error {
		return a.DeleteRepository(r.PathValue("name"))
	}))
	mux.HandleFunc("POST /api/v1/config/repositories/test", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			config.RepositoryDoc
			Revision string `json:"revision"`
		}
		if err := decode(r, &body); err != nil {
			s.configError(w, err)
			return
		}
		commit, err := a.TestRepository(r.Context(), body.RepositoryDoc, body.Revision)
		if err != nil {
			writeError(w, http.StatusBadRequest, "test_failed", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, commit)
	})

	mux.HandleFunc("POST /api/v1/config/applications", s.change(func(r *http.Request) error {
		var c config.ApplicationDoc
		if err := decode(r, &c); err != nil {
			return err
		}
		return a.PutApplication("", c)
	}))
	mux.HandleFunc("PUT /api/v1/config/applications/{name}", s.change(func(r *http.Request) error {
		var c config.ApplicationDoc
		if err := decode(r, &c); err != nil {
			return err
		}
		return a.PutApplication(r.PathValue("name"), c)
	}))
	mux.HandleFunc("DELETE /api/v1/config/applications/{name}", s.change(func(r *http.Request) error {
		return a.DeleteApplication(r.Context(), r.PathValue("name"), r.URL.Query().Get("stopJobs") == "true")
	}))

	mux.HandleFunc("POST /api/v1/config/notifications", s.change(func(r *http.Request) error {
		var c config.NotificationDoc
		if err := decode(r, &c); err != nil {
			return err
		}
		return a.PutNotification("", c)
	}))
	mux.HandleFunc("PUT /api/v1/config/notifications/{name}", s.change(func(r *http.Request) error {
		var c config.NotificationDoc
		if err := decode(r, &c); err != nil {
			return err
		}
		return a.PutNotification(r.PathValue("name"), c)
	}))
	mux.HandleFunc("DELETE /api/v1/config/notifications/{name}", s.change(func(r *http.Request) error {
		return a.DeleteNotification(r.PathValue("name"))
	}))
	mux.HandleFunc("POST /api/v1/config/notifications/test", func(w http.ResponseWriter, r *http.Request) {
		var c config.NotificationDoc
		if err := decode(r, &c); err != nil {
			s.configError(w, err)
			return
		}
		if err := a.TestNotification(r.Context(), c); err != nil {
			writeError(w, http.StatusBadRequest, "test_failed", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"status": "sent"})
	})

	mux.HandleFunc("POST /api/v1/config/token", func(w http.ResponseWriter, _ *http.Request) {
		tok, err := a.RotateToken()
		if err != nil {
			s.configError(w, err)
			return
		}
		s.log.Info("API token replaced from the web interface")
		writeJSON(w, http.StatusOK, map[string]string{"token": tok})
	})
}

// change wraps a configuration change: on success it answers with the new
// configuration.
func (s *Server) change(fn func(r *http.Request) error) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if err := fn(r); err != nil {
			s.configError(w, err)
			return
		}
		s.log.Info("configuration changed", "method", r.Method, "path", r.URL.Path)
		writeJSON(w, http.StatusOK, s.opts.Admin.View())
	}
}

type badRequest struct{ msg string }

func (e *badRequest) Error() string { return e.msg }

func decode(r *http.Request, v any) error {
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return &badRequest{"The request body is not valid: " + err.Error()}
	}
	return nil
}

func (s *Server) configError(w http.ResponseWriter, err error) {
	var bad *badRequest
	var invalid *agent.ValidationError
	switch {
	case errors.As(err, &bad):
		writeError(w, http.StatusBadRequest, "bad_request", bad.msg)
	case errors.As(err, &invalid):
		writeError(w, http.StatusBadRequest, "invalid", friendly(invalid.Error()))
	case errors.Is(err, agent.ErrManaged):
		writeError(w, http.StatusConflict, "managed",
			"This agent's applications and repositories come from its control plane. Change them there.")
	case errors.Is(err, agent.ErrReadOnly):
		writeError(w, http.StatusConflict, "read_only",
			"This agent is configured by a file. Edit the file and restart the agent to change its configuration.")
	case errors.Is(err, agent.ErrBusy):
		writeError(w, http.StatusConflict, "busy", capitalize(err.Error()))
	case errors.Is(err, agent.ErrExists):
		writeError(w, http.StatusConflict, "exists", capitalize(strings.TrimPrefix(err.Error(), agent.ErrExists.Error()+": ")))
	case errors.Is(err, agent.ErrNotFound):
		writeError(w, http.StatusNotFound, "not_found", "It does not exist (anymore). Reload the page.")
	default:
		writeError(w, http.StatusInternalServerError, "internal", err.Error())
	}
}

// friendly rewrites configuration file vocabulary for the web interface.
// tlsHint explains the usual TLS failures when connecting to Nomad.
func tlsHint(msg string) string {
	switch {
	case strings.Contains(msg, "certificate is valid for"), strings.Contains(msg, "doesn't contain any IP SANs"):
		return msg + ". The certificate does not list this address: set the server name (for example server.global.nomad), or connect with a name or IP it lists."
	case strings.Contains(msg, "certificate signed by unknown authority"):
		return msg + ". Paste the certificate authority (CA) that signed Nomad's certificate in the TLS section."
	case strings.Contains(msg, "server gave HTTP response to HTTPS client"):
		return msg + ". Nomad does not use TLS on this port: use http:// in the address."
	case strings.Contains(msg, "malformed HTTP response"):
		return msg + ". Nomad uses TLS on this port: use https:// in the address."
	}
	return msg
}

func friendly(msg string) string {
	r := strings.NewReplacer(
		"source.repo", "Repository",
		"source.revision", "Revision",
		"source.path", "Path",
		"source.var_files", "Variable files",
		"source.include", "File patterns",
		"source.vars", "Variables",
		"sync_policy.health_timeout", "Health timeout",
		"sync_policy.max_prune", "Maximum deletions",
		"sync_policy.retry", "Retries",
		"agent.poll_interval", "Poll interval",
		"agent.external_url", "External URL",
		"commit_status:", "commit statuses:",
		"set provider", "choose the provider",
		"set repository", "enter the repository path",
		"set api_url", "enter the API URL",
		"ignore_differences", "Ignored differences",
	)
	return capitalize(r.Replace(msg))
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}
