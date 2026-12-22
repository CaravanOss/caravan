package agent

import (
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CaravanOss/caravan/internal/config"
)

func newTestAgent(t *testing.T) *Agent {
	t.Helper()
	a, err := New(Options{DataDir: t.TempDir(), Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestRemoteConfiguration(t *testing.T) {
	a := newTestAgent(t)
	if err := a.SetCluster(config.ClusterDoc{Name: "prod", Address: "http://127.0.0.1:4646"}); err != nil {
		t.Fatal(err)
	}
	if err := a.Manage(); err != nil {
		t.Fatal(err)
	}
	if !a.Managed() {
		t.Fatal("not managed")
	}

	repos := []config.RepositoryDoc{{Name: "deploy", URL: "git@example.com:acme/deploy.git", SSHKey: "-----BEGIN KEY-----\nabc\n-----END KEY-----"}}
	apps := []config.ApplicationDoc{{Name: "web", Repo: "git@example.com:acme/deploy.git", Path: "web", AutoSync: true}}
	if err := a.ApplyRemote(repos, apps); err != nil {
		t.Fatal(err)
	}
	cfg := a.Config()
	if len(cfg.Applications) != 1 || cfg.Applications[0].Destination.Cluster != "prod" {
		t.Fatalf("applications: %+v", cfg.Applications)
	}
	repo, ok := cfg.RepositoryFor("git@example.com:acme/deploy.git")
	if !ok {
		t.Fatal("the repository is missing")
	}
	if key, err := os.ReadFile(repo.SSHKeyFile); err != nil || string(key) != repos[0].SSHKey+"\n" {
		t.Errorf("SSH key: %q, %v", key, err)
	}
	if filepath.Dir(repo.SSHKeyFile) != filepath.Join(cfg.Agent.DataDir, "controlplane", "secrets") {
		t.Errorf("the SSH key is in %s", repo.SSHKeyFile)
	}

	// The web interface shows them, without their secrets.
	view := a.View()
	if !view.Managed || len(view.Document.Applications) != 1 || len(view.Document.Repositories) != 1 {
		t.Fatalf("view: managed %v, %+v", view.Managed, view.Document)
	}
	if key := view.Document.Repositories[0].SSHKey; key == "" || strings.Contains(key, "abc") {
		t.Errorf("SSH key in the view: %q", key)
	}

	// Local changes to applications are refused; other settings apply and
	// keep the applications of the control plane.
	if err := a.PutApplication("", config.ApplicationDoc{Name: "local", Repo: "https://x/y.git"}); !errors.Is(err, ErrManaged) {
		t.Errorf("local application: %v", err)
	}
	if err := a.DeleteRepository("deploy"); !errors.Is(err, ErrManaged) {
		t.Errorf("deleting a repository: %v", err)
	}
	if err := a.SetSettings(config.SettingsDoc{PollInterval: "1m"}); err != nil {
		t.Fatal(err)
	}
	if cfg := a.Config(); len(cfg.Applications) != 1 || cfg.Agent.PollInterval.String() != "1m0s" {
		t.Errorf("after a settings change: %d applications, poll %s", len(cfg.Applications), cfg.Agent.PollInterval)
	}

	// An invalid configuration is refused and the current one stays.
	bad := []config.ApplicationDoc{{Name: "web", Repo: "git@example.com:acme/deploy.git", HealthTimeout: "soon"}}
	if err := a.ApplyRemote(repos, bad); err == nil {
		t.Error("an invalid configuration was applied")
	}
	if len(a.Config().Applications) != 1 {
		t.Error("the current configuration was lost")
	}
	// Removing every application.
	if err := a.ApplyRemote(nil, nil); err != nil || len(a.Config().Applications) != 0 {
		t.Errorf("empty configuration: %v, %d applications", err, len(a.Config().Applications))
	}
}

func TestManageRefusesLocalApplications(t *testing.T) {
	a := newTestAgent(t)
	if err := a.PutApplication("", config.ApplicationDoc{Name: "web", Repo: "https://example.com/deploy.git"}); err != nil {
		t.Fatal(err)
	}
	if err := a.Manage(); err == nil {
		t.Fatal("an agent with local applications was handed to a control plane")
	}
}
