package notify

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CaravanOss/caravan/internal/config"
	"github.com/CaravanOss/caravan/internal/gitsrc"
	"github.com/CaravanOss/caravan/internal/reconcile"
)

type request struct {
	path    string
	headers http.Header
	body    map[string]any
	raw     []byte
}

type recorder struct {
	mu   sync.Mutex
	reqs []request
	fail int // number of requests to answer with 503
}

func (r *recorder) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	raw, _ := io.ReadAll(req.Body)
	var body map[string]any
	_ = json.Unmarshal(raw, &body)
	r.mu.Lock()
	defer r.mu.Unlock()
	r.reqs = append(r.reqs, request{req.URL.EscapedPath(), req.Header.Clone(), body, raw})
	if r.fail > 0 {
		r.fail--
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	w.WriteHeader(http.StatusCreated)
}

func (r *recorder) wait(t *testing.T, n int) []request {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		r.mu.Lock()
		got := append([]request{}, r.reqs...)
		r.mu.Unlock()
		if len(got) >= n {
			return got
		}
		if time.Now().After(deadline) {
			t.Fatalf("got %d requests, want %d", len(got), n)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func start(t *testing.T, cfg *config.Config) *Notifier {
	n := New(slog.New(slog.NewTextHandler(io.Discard, nil)))
	n.retryDelays = []time.Duration{time.Millisecond, time.Millisecond}
	n.Configure(cfg)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go n.Run(ctx)
	return n
}

var commit = &gitsrc.Commit{SHA: "0123456789abcdef0123456789abcdef01234567", Message: "Bump image @everyone", Author: "Ada"}

func TestChatNotifications(t *testing.T) {
	rec := &recorder{fail: 1}
	srv := httptest.NewServer(rec)
	defer srv.Close()
	cfg := &config.Config{
		Agent: config.Agent{ExternalURL: "https://caravan.example.com"},
		Notifications: []config.Notification{
			{Name: "slack", Type: "slack", URL: srv.URL + "/slack", Events: config.DefaultEvents},
			{Name: "discord", Type: "discord", URL: srv.URL + "/discord", Events: config.DefaultEvents},
			{Name: "hook", Type: "webhook", URL: srv.URL + "/hook", Secret: "s3cret", Events: []string{config.EventSyncFailed}},
			{Name: "other", Type: "slack", URL: srv.URL + "/other", Events: config.DefaultEvents, Applications: []string{"api"}},
		},
	}
	n := start(t, cfg)
	n.Handle(reconcile.Event{Type: config.EventSyncSucceeded, App: "web", Namespace: "prod", Message: "Sync completed.", Commit: commit})
	n.Handle(reconcile.Event{Type: config.EventSyncFailed, App: "web", Message: "boom"})

	reqs := rec.wait(t, 5) // 4 deliveries + 1 retry
	byPath := map[string][]request{}
	for _, r := range reqs {
		byPath[r.path] = append(byPath[r.path], r)
	}
	if len(byPath["/other"]) != 0 {
		t.Error("application filter ignored")
	}
	slack := byPath["/slack"]
	if len(slack) < 2 {
		t.Fatalf("slack got %d requests (retry expected)", len(slack))
	}
	var text string
	for _, r := range slack {
		if t, _ := r.body["text"].(string); strings.Contains(t, "web synced") {
			text = t
		}
	}
	if !strings.Contains(text, "Commit 0123456: Bump image") || !strings.Contains(text, "<https://caravan.example.com/applications/web|Open in Caravan>") {
		t.Errorf("slack text = %q", text)
	}
	discord := byPath["/discord"]
	if len(discord) == 0 {
		t.Fatal("no discord request")
	}
	if am := discord[0].body["allowed_mentions"].(map[string]any); len(am["parse"].([]any)) != 0 {
		t.Error("discord mentions not disabled")
	}
	hook := byPath["/hook"]
	if len(hook) != 1 || hook[0].body["type"] != config.EventSyncFailed {
		t.Fatalf("webhook = %+v", hook)
	}
	mac := hmac.New(sha256.New, []byte("s3cret"))
	mac.Write(hook[0].raw)
	if got := hook[0].headers.Get("X-Caravan-Signature"); got != "sha256="+hex.EncodeToString(mac.Sum(nil)) {
		t.Errorf("signature = %q", got)
	}
}

func TestCommitStatuses(t *testing.T) {
	rec := &recorder{}
	srv := httptest.NewServer(rec)
	defer srv.Close()
	cfg := &config.Config{Repositories: []config.Repository{
		{URL: "https://github.com/acme/deploy.git", CommitStatus: &config.CommitStatus{Provider: "github", Token: "gh", APIURL: srv.URL + "/gh", Repository: "acme/deploy"}},
		{URL: "https://gitlab.example.com/a/b/deploy.git", CommitStatus: &config.CommitStatus{Provider: "gitlab", Token: "gl", APIURL: srv.URL + "/gl", Repository: "a/b/deploy"}},
		{URL: "https://codeberg.org/acme/deploy.git", CommitStatus: &config.CommitStatus{Provider: "gitea", Token: "gt", APIURL: srv.URL + "/gt", Repository: "acme/deploy"}},
	}}
	n := start(t, cfg)
	n.Handle(reconcile.Event{Type: config.EventSyncStarted, App: "web", Namespace: "prod", Repo: "https://github.com/acme/deploy.git", Commit: commit})
	n.Handle(reconcile.Event{Type: config.EventSyncFailed, App: "web", Repo: "https://gitlab.example.com/a/b/deploy.git", Commit: commit, Message: "wave 0 failed"})
	n.Handle(reconcile.Event{Type: config.EventSyncSucceeded, App: "web", Repo: "https://codeberg.org/acme/deploy.git", Commit: commit})
	n.Handle(reconcile.Event{Type: config.EventHealthDegraded, App: "web", Repo: "https://github.com/acme/deploy.git", Commit: commit})

	reqs := rec.wait(t, 3)
	time.Sleep(20 * time.Millisecond)
	if len(rec.reqs) != 3 {
		t.Errorf("health events must not post commit statuses: %d requests", len(rec.reqs))
	}
	for _, r := range reqs {
		switch {
		case strings.HasPrefix(r.path, "/gh/"):
			if r.path != "/gh/repos/acme/deploy/statuses/"+commit.SHA || r.body["state"] != "pending" || r.body["context"] != "caravan/web" ||
				r.headers.Get("Authorization") != "Bearer gh" {
				t.Errorf("github request = %s %v %v", r.path, r.body, r.headers)
			}
		case strings.HasPrefix(r.path, "/gl/"):
			if r.path != "/gl/projects/a%2Fb%2Fdeploy/statuses/"+commit.SHA || r.body["state"] != "failed" || r.headers.Get("PRIVATE-TOKEN") != "gl" {
				t.Errorf("gitlab request = %s %v", r.path, r.body)
			}
		case strings.HasPrefix(r.path, "/gt/"):
			if r.body["state"] != "success" || r.headers.Get("Authorization") != "token gt" {
				t.Errorf("gitea request = %s %v", r.path, r.body)
			}
		default:
			t.Errorf("unexpected request %s", r.path)
		}
	}
}

func TestPermanentErrorsAreNotRetried(t *testing.T) {
	var calls int
	var mu sync.Mutex
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		calls++
		mu.Unlock()
		http.Error(w, "invalid token", http.StatusUnauthorized)
	}))
	defer srv.Close()
	n := New(slog.New(slog.NewTextHandler(io.Discard, nil)))
	err := n.Test(context.Background(), config.Notification{Type: "slack", URL: srv.URL}, "")
	if err == nil || !strings.Contains(err.Error(), "401") || !strings.Contains(err.Error(), "invalid token") {
		t.Errorf("error = %v", err)
	}
	if strings.Contains(err.Error(), srv.URL) {
		t.Error("the error must not reveal the webhook URL")
	}
}
