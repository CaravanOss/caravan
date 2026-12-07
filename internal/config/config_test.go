package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/zclconf/go-cty/cty"
)

func TestParseFullConfig(t *testing.T) {
	t.Setenv("TEST_NOMAD_TOKEN", "secret-token")
	src := `
agent {
  listen        = "0.0.0.0:9090"
  poll_interval = "1m"
}

cluster "prod" {
  address = "https://nomad.example.com:4646"
  token   = env("TEST_NOMAD_TOKEN")
}

repository "deploy" {
  url      = "https://git.example.com/deploy.git"
  username = "caravan"
  password = "pw"
}

application "payments-api" {
  project = "backend"
  source {
    repo      = "https://git.example.com/deploy.git"
    revision  = "main"
    path      = "apps/payments"
    var_files = ["envs/prod.vars.hcl"]
    vars      = { image_tag = "1.2.3", replicas = 3 }
  }
  destination {
    namespace = "payments"
  }
  sync_policy {
    automated {
      prune     = true
      self_heal = true
    }
    retry {
      limit   = 3
      backoff = "5s"
    }
    max_prune = 2
  }
  ignore_differences {
    paths = ["TaskGroups[*].Count"]
  }
}
`
	cfg, err := Parse("test.hcl", []byte(src))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if cfg.Agent.Listen != "0.0.0.0:9090" || cfg.Agent.PollInterval != time.Minute {
		t.Errorf("agent = %+v", cfg.Agent)
	}
	if cfg.Cluster.Name != "prod" || cfg.Cluster.Token != "secret-token" {
		t.Errorf("cluster = %+v", cfg.Cluster)
	}
	app, ok := cfg.Application("payments-api")
	if !ok {
		t.Fatal("application not found")
	}
	if app.Source.VarFiles[0] != "apps/payments/envs/prod.vars.hcl" {
		t.Errorf("var file path = %q, want it relative to the repository root", app.Source.VarFiles[0])
	}
	if app.Destination.Cluster != "prod" {
		t.Errorf("destination cluster defaults to the agent cluster, got %q", app.Destination.Cluster)
	}
	if a := app.SyncPolicy.Automated; a == nil || !a.Prune || !a.SelfHeal {
		t.Errorf("automated = %+v", a)
	}
	if r := app.SyncPolicy.Retry; r.Limit != 3 || r.Backoff != 5*time.Second || r.Factor != 2 {
		t.Errorf("retry = %+v", r)
	}
	if len(app.Source.Vars) != 2 {
		t.Errorf("vars = %v", app.Source.Vars)
	}
	if repo, ok := cfg.RepositoryFor(app.Source.Repo); !ok || repo.Username != "caravan" {
		t.Errorf("repository credentials not found")
	}
}

func TestParseDefaults(t *testing.T) {
	cfg, err := Parse("test.hcl", []byte(`
application "web" {
  source {
    repo = "https://example.com/r.git"
  }
}`))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	app := cfg.Applications[0]
	if app.Source.Revision != "HEAD" || app.Source.Path != "." || app.Destination.Namespace != "default" {
		t.Errorf("unexpected defaults: %+v", app)
	}
	if app.SyncPolicy.Automated != nil {
		t.Error("auto-sync must be off by default")
	}
	if cfg.Agent.Listen != DefaultListen {
		t.Errorf("listen = %q", cfg.Agent.Listen)
	}
}

// app returns an application block with the given source attributes.
func app(name, source string) string {
	return "application \"" + name + "\" {\n  source {\n" + source + "\n  }\n}\n"
}

func TestParseErrors(t *testing.T) {
	tests := []struct {
		name string
		src  string
		want string
	}{
		{"bad name", app("Web_App", `repo = "x"`), "lowercase"},
		{"duplicate", app("a", `repo = "x"`) + app("a", `repo = "x"`), "declared twice"},
		{"path escape", app("a", "repo = \"x\"\npath = \"../secrets\""), "outside the repository"},
		{"bad duration", `agent { poll_interval = "often" }`, "not a duration"},
		{"short poll", `agent { poll_interval = "1s" }`, "at least 10s"},
		{"unknown attribute", `agent { colour = "blue" }`, "Unsupported argument"},
		{"option injection", app("a", "repo = \"x\"\nrevision = \"--upload-pack=evil\""), "not a valid Git revision"},
		{"wrong cluster", `
cluster "prod" {}
application "a" {
  source {
    repo = "x"
  }
  destination {
    cluster = "staging"
  }
}`, "not managed by this agent"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Parse("test.hcl", []byte(tt.src))
			if err == nil {
				t.Fatal("expected an error")
			}
			if !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error %q does not contain %q", err, tt.want)
			}
		})
	}
}

func TestNotificationsAndCommitStatus(t *testing.T) {
	src := `
repository "deploy" {
  url = "git@github.com:acme/deploy.git"
  commit_status { token = "t" }
}
repository "self" {
  url = "https://git.example.com/platform/infra/deploy.git"
  commit_status {
    provider = "gitlab"
    token    = "t"
  }
}
notification "ops" {
  type = "slack"
  url  = "https://hooks.slack.com/services/x"
}
notification "audit" {
  type         = "webhook"
  url          = "https://audit.example.com/caravan"
  events       = ["sync.failed"]
  applications = ["payments"]
}
`
	cfg, err := Parse("caravan.hcl", []byte(src))
	if err != nil {
		t.Fatal(err)
	}
	gh := cfg.Repositories[0].CommitStatus
	if gh.Provider != ProviderGitHub || gh.Repository != "acme/deploy" || gh.APIURL != "https://api.github.com" {
		t.Errorf("github commit status = %+v", gh)
	}
	gl := cfg.Repositories[1].CommitStatus
	if gl.Repository != "platform/infra/deploy" || gl.APIURL != "https://git.example.com/api/v4" {
		t.Errorf("gitlab commit status = %+v", gl)
	}
	ops := cfg.Notifications[0]
	if !ops.Wants(EventSyncFailed, "anything") || ops.Wants(EventDriftDetected, "x") {
		t.Errorf("default events not applied: %v", ops.Events)
	}
	audit := cfg.Notifications[1]
	if audit.Wants(EventSyncFailed, "web") || !audit.Wants(EventSyncFailed, "payments") {
		t.Error("application filter not applied")
	}
}

func TestInvalidNotification(t *testing.T) {
	_, err := Parse("caravan.hcl", []byte(`
notification "x" {
  type   = "pager"
  url    = "ftp://nope"
  events = ["sync.exploded"]
}
repository "local" {
  url = "/srv/git/deploy"
  commit_status { token = "t" }
}`))
	if err == nil {
		t.Fatal("expected errors")
	}
	for _, want := range []string{"pager", "url must be", "sync.exploded", "cannot be guessed"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error %q does not mention %q", err, want)
		}
	}
}

func TestFromDocument(t *testing.T) {
	dir := t.TempDir()
	doc := &Document{
		Cluster:      ClusterDoc{Address: "https://nomad:4646", CACert: "-----BEGIN CERTIFICATE-----\n"},
		Settings:     SettingsDoc{PollInterval: "1m"},
		Repositories: []RepositoryDoc{{Name: "deploy", URL: "git@github.com:acme/deploy.git", SSHKey: "KEY"}},
		Applications: []ApplicationDoc{{
			Name: "web", Repo: "git@github.com:acme/deploy.git", Path: "apps/web", VarFiles: []string{"prod.vars.hcl"},
			Vars: map[string]string{"count": "3", "image": "nginx"}, AutoSync: true, SelfHeal: true,
		}},
		Notifications: []NotificationDoc{{Name: "ops", Type: "discord", URL: "https://discord.com/api/webhooks/1", Applications: []string{"web"}}},
	}
	cfg, err := FromDocument(doc, Process{Listen: "0.0.0.0:9090", DataDir: dir}, filepath.Join(dir, "secrets"))
	if err != nil {
		t.Fatal(err)
	}
	app := cfg.Applications[0]
	if app.Source.VarFiles[0] != "apps/web/prod.vars.hcl" || app.Destination.Namespace != "default" || !app.SyncPolicy.Automated.SelfHeal {
		t.Errorf("application = %+v", app)
	}
	if !app.Source.Vars["count"].Type().Equals(cty.Number) {
		t.Errorf("count should be a number, got %s", app.Source.Vars["count"].Type().FriendlyName())
	}
	if cfg.Agent.PollInterval != time.Minute || cfg.Agent.Listen != "0.0.0.0:9090" {
		t.Errorf("agent = %+v", cfg.Agent)
	}
	key, err := os.ReadFile(cfg.Repositories[0].SSHKeyFile)
	if err != nil || string(key) != "KEY\n" {
		t.Errorf("ssh key file = %q, %v", key, err)
	}
	if _, err := os.Stat(cfg.Cluster.CACert); err != nil {
		t.Error(err)
	}

	doc.Applications[0].Name = "Invalid Name"
	if _, err := FromDocument(doc, Process{}, dir); err == nil || !strings.Contains(err.Error(), "lowercase") {
		t.Errorf("expected a name error, got %v", err)
	}
}
