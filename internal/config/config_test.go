package config

import (
	"strings"
	"testing"
	"time"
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
  username = "ward"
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
	if repo, ok := cfg.RepositoryFor(app.Source.Repo); !ok || repo.Username != "ward" {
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
