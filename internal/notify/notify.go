// Package notify sends Caravan events to chats, HTTP endpoints and Git hosting
// services (commit statuses).
//
// Events are queued and delivered in the background with retries, so a slow
// or failing endpoint never delays a sync.
package notify

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/CaravanOss/caravan/internal/config"
	"github.com/CaravanOss/caravan/internal/metrics"
	"github.com/CaravanOss/caravan/internal/reconcile"
	"github.com/CaravanOss/caravan/internal/version"
)

// queueSize bounds the number of deliveries waiting to be sent.
const queueSize = 256

// delivery is one HTTP request to send.
type delivery struct {
	kind  string // slack, discord, webhook, github, gitlab, gitea
	label string // for logs
	send  func(ctx context.Context) error
}

// Notifier turns events into deliveries.
type Notifier struct {
	log    *slog.Logger
	client *http.Client
	queue  chan delivery
	// retryDelays are the waits between attempts (tests shorten them).
	retryDelays []time.Duration

	mu  sync.RWMutex
	cfg *config.Config
}

// New returns a notifier. Call Run to start delivering.
func New(log *slog.Logger) *Notifier {
	return &Notifier{
		log:         log,
		client:      &http.Client{Timeout: 10 * time.Second},
		queue:       make(chan delivery, queueSize),
		retryDelays: []time.Duration{2 * time.Second, 10 * time.Second},
	}
}

// Configure replaces the notification settings.
func (n *Notifier) Configure(cfg *config.Config) {
	n.mu.Lock()
	n.cfg = cfg
	n.mu.Unlock()
}

func (n *Notifier) config() *config.Config {
	n.mu.RLock()
	defer n.mu.RUnlock()
	return n.cfg
}

// Run delivers queued notifications until ctx is cancelled.
func (n *Notifier) Run(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case d := <-n.queue:
			n.deliver(ctx, d)
		}
	}
}

// Handle queues the deliveries for an event. It never blocks.
func (n *Notifier) Handle(e reconcile.Event) {
	cfg := n.config()
	if cfg == nil {
		return
	}
	var out []delivery
	for _, nc := range cfg.Notifications {
		if nc.Wants(e.Type, e.App) {
			out = append(out, n.chat(nc, e, cfg.Agent.ExternalURL))
		}
	}
	if d, ok := n.commitStatus(cfg, e); ok {
		out = append(out, d)
	}
	for _, d := range out {
		select {
		case n.queue <- d:
		default:
			n.log.Warn("notification dropped: too many waiting", "to", d.label)
			metrics.NotificationSent(d.kind, false)
		}
	}
}

// Test sends a test message through a notification and reports the error,
// if any. It is used by the "Send a test" button of the web interface.
func (n *Notifier) Test(ctx context.Context, nc config.Notification, externalURL string) error {
	e := reconcile.Event{
		Type: config.EventSyncSucceeded, App: "example", Namespace: "default", Project: "default",
		Message: "This is a test notification from Caravan.", Time: time.Now().UTC(),
	}
	d := n.chat(nc, e, externalURL)
	return d.send(ctx)
}

func (n *Notifier) deliver(ctx context.Context, d delivery) {
	var err error
	for attempt := 0; ; attempt++ {
		err = d.send(ctx)
		if err == nil {
			metrics.NotificationSent(d.kind, true)
			return
		}
		var pe *permanentError
		if errors.As(err, &pe) || attempt >= len(n.retryDelays) {
			break
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(n.retryDelays[attempt]):
		}
	}
	metrics.NotificationSent(d.kind, false)
	n.log.Warn("notification failed", "to", d.label, "error", err)
}

// chat builds the delivery for a notification channel.
func (n *Notifier) chat(nc config.Notification, e reconcile.Event, externalURL string) delivery {
	link := appLink(externalURL, e.App)
	var body []byte
	headers := map[string]string{}
	switch nc.Type {
	case config.NotifySlack:
		text := slackEscape(title(e)) + "\n" + slackEscape(details(e))
		if link != "" {
			text += "\n<" + link + "|Open in Caravan>"
		}
		body, _ = json.Marshal(map[string]any{"text": text})
	case config.NotifyDiscord:
		text := "**" + title(e) + "**\n" + details(e)
		if link != "" {
			text += "\n[Open in Caravan](<" + link + ">)"
		}
		body, _ = json.Marshal(map[string]any{
			"username": "Caravan",
			"content":  truncate(text, 1900),
			// Commit messages must never ping @everyone or roles.
			"allowed_mentions": map[string]any{"parse": []string{}},
		})
	default: // webhook
		payload := struct {
			reconcile.Event
			URL string `json:"url,omitempty"`
		}{e, link}
		body, _ = json.Marshal(payload)
		headers["X-Caravan-Event"] = e.Type
		if nc.Secret != "" {
			mac := hmac.New(sha256.New, []byte(nc.Secret))
			mac.Write(body)
			headers["X-Caravan-Signature"] = "sha256=" + hex.EncodeToString(mac.Sum(nil))
		}
	}
	return delivery{
		kind:  nc.Type,
		label: "notification " + nc.Name,
		send: func(ctx context.Context) error {
			return n.post(ctx, nc.URL, body, headers)
		},
	}
}

// commitStatus builds the commit status delivery of a sync event.
func (n *Notifier) commitStatus(cfg *config.Config, e reconcile.Event) (delivery, bool) {
	if e.Commit == nil || e.Commit.SHA == "" {
		return delivery{}, false
	}
	repo, ok := cfg.RepositoryFor(e.Repo)
	if !ok || repo.CommitStatus == nil {
		return delivery{}, false
	}
	cs := repo.CommitStatus
	var state, desc string
	switch e.Type {
	case config.EventSyncStarted:
		state, desc = "pending", "Deploying to "+e.Namespace
	case config.EventSyncSucceeded:
		state, desc = "success", "Deployed to "+e.Namespace
	case config.EventSyncFailed:
		state, desc = "failure", "Sync failed: "+e.Message
	default:
		return delivery{}, false
	}
	desc = truncate(desc, 140)
	contextName := "caravan/" + e.App
	link := appLink(cfg.Agent.ExternalURL, e.App)
	sha := e.Commit.SHA

	var target string
	body := map[string]any{"description": desc}
	if link != "" {
		body["target_url"] = link
	}
	headers := map[string]string{}
	switch cs.Provider {
	case config.ProviderGitHub:
		target = fmt.Sprintf("%s/repos/%s/statuses/%s", cs.APIURL, cs.Repository, sha)
		body["state"], body["context"] = state, contextName
		headers["Authorization"] = "Bearer " + cs.Token
		headers["Accept"] = "application/vnd.github+json"
		headers["X-GitHub-Api-Version"] = "2022-11-28"
	case config.ProviderGitea:
		target = fmt.Sprintf("%s/repos/%s/statuses/%s", cs.APIURL, cs.Repository, sha)
		body["state"], body["context"] = state, contextName
		headers["Authorization"] = "token " + cs.Token
	case config.ProviderGitLab:
		glState := map[string]string{"pending": "running", "success": "success", "failure": "failed"}[state]
		target = fmt.Sprintf("%s/projects/%s/statuses/%s", cs.APIURL, url.PathEscape(cs.Repository), sha)
		body["state"], body["name"] = glState, contextName
		headers["PRIVATE-TOKEN"] = cs.Token
	default:
		return delivery{}, false
	}
	raw, _ := json.Marshal(body)
	return delivery{
		kind:  cs.Provider,
		label: fmt.Sprintf("%s commit status for %s", cs.Provider, cs.Repository),
		send: func(ctx context.Context) error {
			return n.post(ctx, target, raw, headers)
		},
	}, true
}

// permanentError marks an error that a retry cannot fix.
type permanentError struct{ msg string }

func (e *permanentError) Error() string { return e.msg }

func (n *Notifier) post(ctx context.Context, target string, body []byte, headers map[string]string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		return &permanentError{err.Error()}
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "caravan/"+version.Version)
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := n.client.Do(req)
	if err != nil {
		// Never log the URL: chat webhook URLs contain their credentials.
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return fmt.Errorf("request failed: %w", err)
	}
	defer resp.Body.Close()
	snippet, _ := io.ReadAll(io.LimitReader(resp.Body, 300))
	if resp.StatusCode < 300 {
		return nil
	}
	msg := fmt.Sprintf("the server answered %s", resp.Status)
	if s := strings.TrimSpace(string(snippet)); s != "" {
		msg += ": " + s
	}
	if resp.StatusCode >= 400 && resp.StatusCode < 500 && resp.StatusCode != http.StatusTooManyRequests {
		return &permanentError{msg}
	}
	return errors.New(msg)
}

func title(e reconcile.Event) string {
	rollback := e.Operation != nil && e.Operation.Kind == "rollback"
	switch e.Type {
	case config.EventSyncStarted:
		if rollback {
			return "↩️ Rolling back " + e.App
		}
		return "🔄 Syncing " + e.App
	case config.EventSyncSucceeded:
		if rollback {
			return "↩️ " + e.App + " rolled back"
		}
		return "✅ " + e.App + " synced"
	case config.EventSyncFailed:
		return "❌ Sync of " + e.App + " failed"
	case config.EventHealthDegraded:
		return "🔴 " + e.App + " is degraded"
	case config.EventHealthRecovered:
		return "🟢 " + e.App + " is healthy again"
	case config.EventDriftDetected:
		return "🟠 " + e.App + " no longer matches Git"
	}
	return e.App + ": " + e.Type
}

func details(e reconcile.Event) string {
	var b strings.Builder
	b.WriteString(e.Message)
	if c := e.Commit; c != nil && c.SHA != "" {
		sha := c.SHA
		if len(sha) > 7 {
			sha = sha[:7]
		}
		fmt.Fprintf(&b, "\nCommit %s", sha)
		if c.Message != "" {
			fmt.Fprintf(&b, ": %s", firstLine(c.Message))
		}
		if c.Author != "" {
			fmt.Fprintf(&b, " (%s)", c.Author)
		}
	}
	if e.Namespace != "" {
		fmt.Fprintf(&b, "\nNamespace %s", e.Namespace)
	}
	if e.Operation != nil && e.Operation.InitiatedBy != "" {
		fmt.Fprintf(&b, " · started by %s", e.Operation.InitiatedBy)
	}
	return b.String()
}

func appLink(base, app string) string {
	if base == "" {
		return ""
	}
	return strings.TrimRight(base, "/") + "/applications/" + url.PathEscape(app)
}

func slackEscape(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;").Replace(s)
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(s, "\n")
	return truncate(s, 100)
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}
