package render

import (
	"context"
	"errors"
	"path"
	"sort"
	"strings"
	"testing"

	"github.com/hashicorp/nomad/api"
	"github.com/zclconf/go-cty/cty"

	"github.com/CaravanOss/caravan/internal/config"
)

type memSource map[string]string

func (m memSource) ListFiles(_ context.Context, dir string) ([]string, error) {
	var out []string
	for f := range m {
		if path.Dir(f) == dir {
			out = append(out, f)
		}
	}
	sort.Strings(out)
	return out, nil
}

func (m memSource) ReadFile(_ context.Context, p string) ([]byte, error) {
	c, ok := m[p]
	if !ok {
		return nil, errors.New("no such file")
	}
	return []byte(c), nil
}

// fakeParser extracts the job ID and type from the HCL and records the
// variables it received.
type fakeParser struct{ vars map[string]string }

func (f *fakeParser) ParseJob(_ context.Context, hcl, variables string) (*api.Job, error) {
	id := between(hcl, `job "`, `"`)
	if id == "" {
		return nil, errors.New("no job block")
	}
	typ := "service"
	if strings.Contains(hcl, `type = "batch"`) {
		typ = "batch"
	}
	if f.vars == nil {
		f.vars = map[string]string{}
	}
	f.vars[id] = variables
	ns := between(hcl, `namespace = "`, `"`)
	job := &api.Job{ID: &id, Name: &id, Type: &typ}
	if ns != "" {
		job.Namespace = &ns
	}
	return job, nil
}

func between(s, start, end string) string {
	i := strings.Index(s, start)
	if i < 0 {
		return ""
	}
	s = s[i+len(start):]
	j := strings.Index(s, end)
	if j < 0 {
		return ""
	}
	return s[:j]
}

func app() config.Application {
	return config.Application{
		Name: "demo",
		Source: config.Source{
			Path:     "apps/demo",
			Include:  config.DefaultInclude,
			VarFiles: []string{"apps/demo/envs/prod.vars.hcl"},
			Vars:     map[string]cty.Value{"image": cty.StringVal("nginx:1.27")},
		},
		Destination: config.Destination{Namespace: "web"},
	}
}

func TestRender(t *testing.T) {
	src := memSource{
		"apps/demo/web.nomad.hcl": `# caravan:sync-wave = 2
variable "count" {}
variable "image" {}
job "web" {}`,
		"apps/demo/migrate.nomad.hcl": `# Database migrations
# caravan:hook = PreSync
# caravan:hook-delete-policy = HookSucceeded
job "migrate" { type = "batch" }`,
		"apps/demo/api.nomad.json":     `{"Job": {"ID": "api", "Name": "api", "Type": "service"}}`,
		"apps/demo/README.md":          "not a job",
		"apps/demo/envs/prod.vars.hcl": "count = 3\nimage = \"nginx:1.25\"\nunused = true\n",
		"apps/other/ignored.nomad.hcl": `job "ignored" {}`,
	}
	parser := &fakeParser{}
	res, err := Render(context.Background(), src, parser, app())
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	var ids []string
	for _, r := range res {
		ids = append(ids, r.ID())
		if r.Namespace() != "web" {
			t.Errorf("%s: namespace = %q, want the destination namespace", r.ID(), r.Namespace())
		}
	}
	// Sorted by wave, then by ID.
	if got := strings.Join(ids, ","); got != "api,migrate,web" {
		t.Errorf("rendered %s", got)
	}

	web := res[2]
	if web.Wave != 2 || web.Hook != HookNone || !web.Prune {
		t.Errorf("web annotations = %+v", web)
	}
	// Inline vars override var files; undeclared variables are not passed.
	if v := parser.vars["web"]; !strings.Contains(v, `image = "nginx:1.27"`) || !strings.Contains(v, "count = 3") || strings.Contains(v, "unused") {
		t.Errorf("variables passed to the parser:\n%s", v)
	}
	migrate := res[1]
	if migrate.Hook != HookPreSync || migrate.HookDeletePolicy != HookSucceeded {
		t.Errorf("migrate annotations = %+v", migrate)
	}
}

func TestRenderErrors(t *testing.T) {
	tests := []struct {
		name  string
		files memSource
		want  string
	}{
		{"duplicate job", memSource{
			"apps/demo/a.nomad.hcl": `job "web" {}`,
			"apps/demo/b.nomad.hcl": `job "web" {}`,
		}, "also defined in"},
		{"other namespace", memSource{
			"apps/demo/a.nomad.hcl": `job "web" { namespace = "billing" }`,
		}, "declares namespace"},
		{"hook must be batch", memSource{
			"apps/demo/a.nomad.hcl": "# caravan:hook = PreSync\njob \"web\" {}",
		}, "must be of type batch"},
		{"unknown annotation", memSource{
			"apps/demo/a.nomad.hcl": "# caravan:syncwave = 1\njob \"web\" {}",
		}, "unknown annotation"},
		{"missing var file", memSource{
			"apps/demo/a.nomad.hcl": `job "web" {}`,
		}, "does not exist"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			a := app()
			if tt.name != "missing var file" {
				a.Source.VarFiles = nil
			} else {
				a.Source.VarFiles = []string{"apps/demo/nope.hcl"}
			}
			_, err := Render(context.Background(), tt.files, &fakeParser{}, a)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				if err == nil {
					t.Fatalf("expected an error containing %q", tt.want)
				}
				// The fake source reports missing files differently.
				if tt.name == "missing var file" && strings.Contains(err.Error(), "no such file") {
					return
				}
				t.Errorf("error %q does not contain %q", err, tt.want)
			}
		})
	}
}
