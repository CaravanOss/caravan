//go:build e2e

// Package e2e tests Caravan against a real Nomad agent, through the same HTTP
// API the web interface uses.
//
// It needs a disposable Nomad dev agent with the raw_exec driver enabled, and
// its address in CARAVAN_E2E_NOMAD_ADDR (never NOMAD_ADDR, so a real cluster is
// never used by mistake):
//
//	nomad agent -dev -config test/e2e/nomad.hcl &
//	CARAVAN_E2E_NOMAD_ADDR=http://127.0.0.1:4646 go test -tags e2e ./test/e2e/
//
// With ACLs enabled, CARAVAN_E2E_NOMAD_TOKEN is the token Caravan uses (one with
// deploy/nomad/caravan.policy.hcl checks that policy) and
// CARAVAN_E2E_NOMAD_MANAGEMENT_TOKEN the one the test uses to inspect Nomad.
package e2e

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/hashicorp/nomad/api"

	"github.com/CaravanOss/caravan/internal/agent"
	"github.com/CaravanOss/caravan/internal/config"
	"github.com/CaravanOss/caravan/internal/metrics"
	"github.com/CaravanOss/caravan/internal/reconcile"
	"github.com/CaravanOss/caravan/internal/server"
)

const jobID = "caravan-e2e-web"

func jobFile(count int) string {
	return fmt.Sprintf(`job %q {
  type = "service"

  update {
    min_healthy_time  = "1s"
    healthy_deadline  = "1m"
    progress_deadline = "2m"
  }

  group "web" {
    count = %d

    task "sleep" {
      driver = "raw_exec"
      config {
        command = "/bin/sleep"
        args    = ["3600"]
      }
      resources {
        cpu    = 20
        memory = 16
      }
    }
  }
}
`, jobID, count)
}

type repo struct {
	t   *testing.T
	dir string
}

func (r *repo) git(args ...string) string {
	r.t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = r.dir
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=e2e", "GIT_AUTHOR_EMAIL=e2e@example.com",
		"GIT_COMMITTER_NAME=e2e", "GIT_COMMITTER_EMAIL=e2e@example.com")
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (r *repo) commit(count int) string {
	r.t.Helper()
	if err := os.WriteFile(filepath.Join(r.dir, "apps/web/web.nomad.hcl"), []byte(jobFile(count)), 0o644); err != nil {
		r.t.Fatal(err)
	}
	r.git("add", "-A")
	r.git("commit", "-q", "-m", fmt.Sprintf("web: %d instances", count))
	return r.git("rev-parse", "HEAD")
}

type client struct {
	t     *testing.T
	base  string
	token string
}

func (c *client) call(method, path string, body, out any) (int, string) {
	c.t.Helper()
	var r io.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		r = bytes.NewReader(raw)
	}
	req, _ := http.NewRequest(method, c.base+path, r)
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	if out != nil && resp.StatusCode < 300 {
		if err := json.Unmarshal(raw, out); err != nil {
			c.t.Fatalf("%s %s: %v\n%s", method, path, err, raw)
		}
	}
	return resp.StatusCode, string(raw)
}

func (c *client) must(method, path string, body, out any) {
	c.t.Helper()
	if code, raw := c.call(method, path, body, out); code >= 300 {
		c.t.Fatalf("%s %s: %d %s", method, path, code, raw)
	}
}

func (c *client) app() reconcile.Application {
	var a reconcile.Application
	c.must("GET", "/api/v1/applications/web", nil, &a)
	return a
}

func waitFor(t *testing.T, what string, timeout time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(500 * time.Millisecond)
	}
}

type events struct {
	mu    sync.Mutex
	types []string
}

func (e *events) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Type string `json:"type"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	e.mu.Lock()
	e.types = append(e.types, body.Type)
	e.mu.Unlock()
}

func (e *events) has(t string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, v := range e.types {
		if v == t {
			return true
		}
	}
	return false
}

func TestEndToEnd(t *testing.T) {
	nomadAddr := os.Getenv("CARAVAN_E2E_NOMAD_ADDR")
	if nomadAddr == "" {
		t.Skip("CARAVAN_E2E_NOMAD_ADDR is not set")
	}
	nomad, err := api.NewClient(&api.Config{Address: nomadAddr, SecretID: os.Getenv("CARAVAN_E2E_NOMAD_MANAGEMENT_TOKEN")})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _, _ = nomad.Jobs().Deregister(jobID, true, nil) })
	jobCount := func() int {
		j, _, err := nomad.Jobs().Info(jobID, nil)
		if err != nil || j.Stop != nil && *j.Stop {
			return 0
		}
		return *j.TaskGroups[0].Count
	}

	// A Git repository with one job.
	r := &repo{t: t, dir: t.TempDir()}
	r.git("init", "-q", "-b", "main")
	if err := os.MkdirAll(filepath.Join(r.dir, "apps/web"), 0o755); err != nil {
		t.Fatal(err)
	}
	first := r.commit(1)

	// An agent configured from the API, like the web interface does.
	log := slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelWarn}))
	a, err := agent.New(agent.Options{DataDir: t.TempDir(), Logger: log})
	if err != nil {
		t.Fatal(err)
	}
	token, err := a.FirstToken()
	if err != nil || token == "" {
		t.Fatalf("first token: %q %v", token, err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { a.Run(ctx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
	metrics.Watch(a)

	srv := httptest.NewServer(server.New(server.Options{
		Agent: func() config.Agent { return a.Config().Agent },
		Controller: func() server.Controller {
			if c := a.Controller(); c != nil {
				return c
			}
			return nil
		},
		Admin: a, Auth: a, Mode: a.Mode(), Configured: a.Configured, Logger: log,
	}))
	t.Cleanup(srv.Close)
	c := &client{t: t, base: srv.URL, token: token}

	if code, _ := (&client{t: t, base: srv.URL, token: "wrong"}).call("GET", "/api/v1/status", nil, nil); code != http.StatusUnauthorized {
		t.Fatalf("a wrong token was accepted: %d", code)
	}

	hooks := &events{}
	hookSrv := httptest.NewServer(hooks)
	t.Cleanup(hookSrv.Close)

	cluster := config.ClusterDoc{Address: nomadAddr, Token: os.Getenv("CARAVAN_E2E_NOMAD_TOKEN")}
	c.must("POST", "/api/v1/config/cluster/test", cluster, nil)
	c.must("PUT", "/api/v1/config/cluster", cluster, nil)
	if code, raw := c.call("POST", "/api/v1/config/repositories/test", config.RepositoryDoc{Name: "deploy", URL: r.dir}, nil); code != 200 {
		t.Fatalf("repository test: %d %s", code, raw)
	}
	c.must("POST", "/api/v1/config/repositories", config.RepositoryDoc{Name: "deploy", URL: r.dir}, nil)
	c.must("POST", "/api/v1/config/notifications", config.NotificationDoc{
		Name: "audit", Type: "webhook", URL: hookSrv.URL, Events: config.Events,
	}, nil)
	if code, raw := c.call("POST", "/api/v1/config/applications", config.ApplicationDoc{Name: "Bad name"}, nil); code != 400 {
		t.Fatalf("invalid application accepted: %d %s", code, raw)
	}
	c.must("POST", "/api/v1/config/applications", config.ApplicationDoc{
		Name: "web", Repo: r.dir, Revision: "main", Path: "apps/web", Namespace: "default",
		AutoSync: true, Prune: true, SelfHeal: true,
	}, nil)

	// 1. Auto-sync deploys the job.
	waitFor(t, "the first sync", 2*time.Minute, func() bool {
		app := c.app()
		return app.Sync.Status == reconcile.Synced && app.Health.Status == "Healthy" && jobCount() == 1
	})
	waitFor(t, "the sync.succeeded notification", 30*time.Second, func() bool { return hooks.has(config.EventSyncSucceeded) })

	// 2. A new commit is deployed after a webhook.
	r.commit(2)
	c.must("POST", "/api/v1/webhooks/git", map[string]string{}, nil)
	waitFor(t, "the second commit", 2*time.Minute, func() bool {
		app := c.app()
		return jobCount() == 2 && app.Sync.Status == reconcile.Synced && app.Health.Status == "Healthy"
	})

	// 3. Self-heal restores a job stopped by hand.
	if _, _, err := nomad.Jobs().Deregister(jobID, false, nil); err != nil {
		t.Fatal(err)
	}
	waitFor(t, "self-heal", 2*time.Minute, func() bool { return jobCount() == 2 })
	waitFor(t, "the drift notification", 30*time.Second, func() bool { return hooks.has(config.EventDriftDetected) })

	// 4. Rollback to the first commit, which stays deployed.
	c.must("POST", "/api/v1/applications/web/sync", reconcile.SyncRequest{Revision: first}, nil)
	waitFor(t, "the rollback", 2*time.Minute, func() bool {
		app := c.app()
		return jobCount() == 1 && app.Sync.Pinned && app.Operation != nil && app.Operation.Phase == reconcile.Succeeded
	})
	c.must("POST", "/api/v1/applications/web/refresh", map[string]string{}, nil)
	time.Sleep(3 * time.Second)
	if jobCount() != 1 {
		t.Fatal("auto-sync undid the rollback")
	}

	// 5. A sync without revision returns to the latest commit.
	c.must("POST", "/api/v1/applications/web/sync", reconcile.SyncRequest{}, nil)
	waitFor(t, "the return to the latest commit", 2*time.Minute, func() bool {
		app := c.app()
		return jobCount() == 2 && !app.Sync.Pinned && app.Sync.Status == reconcile.Synced
	})

	// 6. Metrics.
	resp, err := http.Get(srv.URL + "/metrics")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	for _, want := range []string{`caravan_app_info{application="web"`, `caravan_sync_total{application="web",result="succeeded"}`, "caravan_nomad_up 1"} {
		if !strings.Contains(string(body), want) {
			t.Errorf("metrics do not contain %s", want)
		}
	}

	// 6b. Looking inside the job: allocations, logs, and the console,
	// which is off by default.
	var allocs struct {
		Allocations []struct {
			ID, Namespace, Status string
			Tasks                 []struct{ Name string }
		}
	}
	c.must("GET", "/api/v1/applications/web/jobs/default/"+jobID+"/allocations", nil, &allocs)
	var running string
	for _, a := range allocs.Allocations {
		if a.Status == "running" && len(a.Tasks) == 1 && a.Tasks[0].Name == "sleep" {
			running = a.ID
		}
	}
	if running == "" {
		t.Fatalf("no running allocation with the sleep task: %+v", allocs)
	}
	allocPath := "/api/v1/applications/web/allocations/default/" + running
	if code, raw := c.call("GET", allocPath+"/logs?task=sleep&type=stderr", nil, nil); code != http.StatusOK {
		t.Errorf("logs: %d %s", code, raw)
	}
	if code, raw := c.call("GET", allocPath+"/stats", nil, nil); code != http.StatusOK {
		t.Errorf("stats: %d %s", code, raw)
	}
	if code, _ := c.call("POST", allocPath+"/exec", map[string]string{"task": "sleep"}, nil); code != http.StatusForbidden {
		t.Errorf("console while turned off: got %d, want 403", code)
	}
	if code, _ := c.call("GET", "/api/v1/applications/web/jobs/default/not-caravan-job/allocations", nil, nil); code != http.StatusNotFound {
		t.Errorf("allocations of a job outside the application: got %d, want 404", code)
	}

	// 7. Changing settings live: disable auto-sync, then delete the
	// application and stop its job.
	var view agent.View
	c.must("GET", "/api/v1/config", nil, &view)
	if view.Mode != agent.ModeUI || len(view.Document.Applications) != 1 {
		t.Fatalf("config view = %+v", view)
	}
	appDoc := view.Document.Applications[0]
	appDoc.AutoSync = false
	c.must("PUT", "/api/v1/config/applications/web", appDoc, nil)
	waitFor(t, "the new policy", 30*time.Second, func() bool { return !c.app().Policy.AutoSync })

	c.must("DELETE", "/api/v1/config/applications/web?stopJobs=true", nil, nil)
	waitFor(t, "the job to stop", 30*time.Second, func() bool { return jobCount() == 0 })
	if code, _ := c.call("GET", "/api/v1/applications/web", nil, nil); code != http.StatusNotFound {
		t.Errorf("deleted application still served: %d", code)
	}
}
