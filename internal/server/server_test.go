package server

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/CaravanOss/caravan/internal/config"
	"github.com/CaravanOss/caravan/internal/nomadx"
	"github.com/CaravanOss/caravan/internal/reconcile"
)

type fakeCtrl struct {
	synced    []reconcile.SyncRequest
	refreshed int
}

func (f *fakeCtrl) List() []reconcile.Application { return []reconcile.Application{{Name: "web"}} }
func (f *fakeCtrl) Get(name string) (reconcile.Application, error) {
	if name != "web" {
		return reconcile.Application{}, reconcile.ErrNotFound
	}
	return reconcile.Application{Name: "web"}, nil
}
func (f *fakeCtrl) History(string) ([]reconcile.Operation, error) { return nil, nil }
func (f *fakeCtrl) Refresh(string) error                          { f.refreshed++; return nil }
func (f *fakeCtrl) RefreshAll()                                   { f.refreshed++ }
func (f *fakeCtrl) Sync(_ string, req reconcile.SyncRequest) (string, error) {
	f.synced = append(f.synced, req)
	return "op1", nil
}
func (f *fakeCtrl) Promote(context.Context, string, string) error { return nil }
func (f *fakeCtrl) ClusterInfo(context.Context) (nomadx.Info, error) {
	return nomadx.Info{Version: "1.0"}, nil
}

func do(h http.Handler, method, path, body string, headers map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestAPI(t *testing.T) {
	ctrl := &fakeCtrl{}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := Static(config.Agent{APIToken: "s3cret", WebhookSecret: "hook"}, ctrl, log)
	auth := map[string]string{"Authorization": "Bearer s3cret", "Content-Type": "application/json"}

	if rec := do(h, "GET", "/api/v1/applications", "", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("no token: %d", rec.Code)
	}
	if rec := do(h, "GET", "/api/v1/applications", "", auth); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"web"`) {
		t.Errorf("list: %d %s", rec.Code, rec.Body)
	}
	if rec := do(h, "GET", "/api/v1/applications/nope", "", auth); rec.Code != http.StatusNotFound {
		t.Errorf("unknown app: %d", rec.Code)
	}

	// State-changing requests must be JSON (cross-site protection).
	form := map[string]string{"Authorization": "Bearer s3cret", "Content-Type": "application/x-www-form-urlencoded"}
	if rec := do(h, "POST", "/api/v1/applications/web/sync", "", form); rec.Code != http.StatusUnsupportedMediaType {
		t.Errorf("form post: %d", rec.Code)
	}
	if rec := do(h, "POST", "/api/v1/applications/web/sync", `{"prune":true}`, auth); rec.Code != http.StatusAccepted {
		t.Errorf("sync: %d %s", rec.Code, rec.Body)
	}
	if len(ctrl.synced) != 1 || !ctrl.synced[0].Prune || ctrl.synced[0].InitiatedBy == "" {
		t.Errorf("sync requests = %+v", ctrl.synced)
	}

	// Webhooks are authenticated by their signature, not the API token.
	body := `{"ref":"refs/heads/main"}`
	mac := hmac.New(sha256.New, []byte("hook"))
	mac.Write([]byte(body))
	sig := "sha256=" + hex.EncodeToString(mac.Sum(nil))
	if rec := do(h, "POST", "/api/v1/webhooks/git", body, map[string]string{"X-Hub-Signature-256": sig}); rec.Code != http.StatusAccepted {
		t.Errorf("signed webhook: %d", rec.Code)
	}
	if rec := do(h, "POST", "/api/v1/webhooks/git", body, map[string]string{"X-Hub-Signature-256": "sha256=00"}); rec.Code != http.StatusUnauthorized {
		t.Errorf("bad signature: %d", rec.Code)
	}
	if rec := do(h, "POST", "/api/v1/webhooks/git", body, map[string]string{"X-Gitlab-Token": "hook"}); rec.Code != http.StatusAccepted {
		t.Errorf("gitlab webhook: %d", rec.Code)
	}

	// Bearer prefix is required (case-insensitive).
	if rec := do(h, "GET", "/api/v1/applications", "", map[string]string{"Authorization": "s3cret"}); rec.Code != http.StatusUnauthorized {
		t.Errorf("missing Bearer scheme: %d", rec.Code)
	}
	if rec := do(h, "GET", "/api/v1/applications", "", map[string]string{"Authorization": "bearer s3cret"}); rec.Code != http.StatusOK {
		t.Errorf("lowercase bearer scheme: %d", rec.Code)
	}
}

func TestWebhookWithoutSecretAndMetricsAuth(t *testing.T) {
	ctrl := &fakeCtrl{}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	h := Static(config.Agent{APIToken: "s3cret", MetricsToken: "m3tric"}, ctrl, log)

	if rec := do(h, "POST", "/api/v1/webhooks/git", `{}`, nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("unauthenticated webhook without secret: %d", rec.Code)
	}
	if rec := do(h, "POST", "/api/v1/webhooks/git", `{}`, map[string]string{"Authorization": "Bearer s3cret"}); rec.Code != http.StatusAccepted {
		t.Errorf("authenticated webhook without secret: %d", rec.Code)
	}
	if ctrl.refreshed != 1 {
		t.Errorf("refreshed = %d, want 1", ctrl.refreshed)
	}

	if rec := do(h, "GET", "/metrics", "", nil); rec.Code != http.StatusUnauthorized {
		t.Errorf("metrics without token: %d", rec.Code)
	}
	if rec := do(h, "GET", "/metrics", "", map[string]string{"Authorization": "m3tric"}); rec.Code != http.StatusUnauthorized {
		t.Errorf("metrics without Bearer scheme: %d", rec.Code)
	}
	if rec := do(h, "GET", "/metrics", "", map[string]string{"Authorization": "Bearer m3tric"}); rec.Code != http.StatusOK {
		t.Errorf("metrics with token: %d", rec.Code)
	}
}
