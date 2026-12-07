package reconcile

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/hashicorp/nomad/api"

	"github.com/CaravanOss/caravan/internal/gitsrc"
	"github.com/CaravanOss/caravan/internal/nomadx"
	"github.com/CaravanOss/caravan/internal/render"
)

// fakeGit is an in-memory Git repository: every call to commit creates a new
// revision. Older revisions stay readable.
type fakeGit struct {
	mu      sync.Mutex
	files   map[string]string
	sha     int
	history map[string]map[string]string
	failure error
}

func newFakeGit(files map[string]string) *fakeGit {
	g := &fakeGit{files: files, sha: 1, history: map[string]map[string]string{}}
	g.history[g.head()] = copyFiles(files)
	return g
}

func (g *fakeGit) head() string { return fmt.Sprintf("%040d", g.sha) }

func copyFiles(files map[string]string) map[string]string {
	out := map[string]string{}
	for k, v := range files {
		out[k] = v
	}
	return out
}

func (g *fakeGit) commit(change func(files map[string]string)) {
	g.mu.Lock()
	defer g.mu.Unlock()
	change(g.files)
	g.sha++
	g.history[g.head()] = copyFiles(g.files)
}

func (g *fakeGit) Resolve(_ context.Context, _ gitsrc.Repo, rev string) (gitsrc.Commit, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.failure != nil {
		return gitsrc.Commit{}, g.failure
	}
	if _, ok := g.history[rev]; ok {
		return gitsrc.Commit{SHA: rev, Message: "commit"}, nil
	}
	if len(rev) == 40 {
		return gitsrc.Commit{}, fmt.Errorf("revision %q was not found", rev)
	}
	return gitsrc.Commit{SHA: g.head(), Message: "commit"}, nil
}

func (g *fakeGit) Source(_ gitsrc.Repo, sha string) render.Source {
	g.mu.Lock()
	defer g.mu.Unlock()
	if files, ok := g.history[sha]; ok {
		return memSource(copyFiles(files))
	}
	return memSource(copyFiles(g.files))
}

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
		return nil, fmt.Errorf("file %s does not exist", p)
	}
	return []byte(c), nil
}

// fakeCluster is an in-memory Nomad. Job files are tiny: `job "<id>" <spec>`
// where the spec is any text; a change of the text is a change of the job.
type fakeCluster struct {
	mu         sync.Mutex
	jobs       map[string]*api.Job
	namespaces map[string]bool
	vars       map[string]*api.Variable
	index      uint64
	registers  int
	// beforeRegister runs before each registration (to simulate races).
	beforeRegister func()
	failRegister   error
	// failAllocs makes every allocation fail.
	failAllocs bool
}

func newFakeCluster() *fakeCluster {
	return &fakeCluster{
		jobs:       map[string]*api.Job{},
		namespaces: map[string]bool{"default": true},
		vars:       map[string]*api.Variable{},
		index:      100,
	}
}

func key(ns, id string) string { return ns + "/" + id }

func spec(j *api.Job) string { return j.Meta["spec"] }

func (f *fakeCluster) Info(context.Context) (nomadx.Info, error) {
	return nomadx.Info{Version: "fake"}, nil
}

var (
	jobRe   = regexp.MustCompile(`job "([^"]+)"`)
	specRe  = regexp.MustCompile(`spec\s*=\s*"([^"]*)"`)
	countRe = regexp.MustCompile(`count\s*=\s*(\d+)`)
)

// ParseJob understands files such as:
//
//	job "web" {
//	  spec  = "v1"
//	  count = 2
//	  type  = "batch"
//	}
func (f *fakeCluster) ParseJob(_ context.Context, hcl, _ string) (*api.Job, error) {
	m := jobRe.FindStringSubmatch(hcl)
	if m == nil {
		return nil, errors.New("invalid job file")
	}
	id := m[1]
	typ := "service"
	if strings.Contains(hcl, `type = "batch"`) {
		typ = "batch"
	}
	specVal := ""
	if sm := specRe.FindStringSubmatch(hcl); sm != nil {
		specVal = sm[1]
	}
	count := 1
	if cm := countRe.FindStringSubmatch(hcl); cm != nil {
		count, _ = strconv.Atoi(cm[1])
	}
	ns := "default"
	return &api.Job{
		ID: &id, Name: &id, Type: &typ, Namespace: &ns,
		Meta:       map[string]string{"spec": specVal},
		TaskGroups: []*api.TaskGroup{{Name: &id, Count: &count}},
	}, nil
}

func (f *fakeCluster) GetJob(_ context.Context, ns, id string) (*api.Job, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	j, ok := f.jobs[key(ns, id)]
	if !ok {
		return nil, nomadx.ErrNotFound
	}
	cp := *j
	return &cp, nil
}

func (f *fakeCluster) Plan(_ context.Context, job *api.Job) (*api.JobPlanResponse, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	live, ok := f.jobs[key(*job.Namespace, *job.ID)]
	resp := &api.JobPlanResponse{Diff: &api.JobDiff{Type: "None"}}
	switch {
	case !ok:
		resp.Diff.Type = "Added"
		resp.Diff.Fields = []*api.FieldDiff{{Type: "Added", Name: "ID", New: *job.ID}}
	default:
		resp.JobModifyIndex = *live.JobModifyIndex
		if *live.Stop {
			resp.Diff.Type = "Edited"
			resp.Diff.Fields = append(resp.Diff.Fields, &api.FieldDiff{Type: "Edited", Name: "Stop", Old: "true", New: "false"})
		}
		if spec(live) != spec(job) {
			resp.Diff.Type = "Edited"
			resp.Diff.Fields = append(resp.Diff.Fields, &api.FieldDiff{Type: "Edited", Name: "Spec", Old: spec(live), New: spec(job)})
		}
		if *live.TaskGroups[0].Count != *job.TaskGroups[0].Count {
			resp.Diff.Type = "Edited"
			resp.Diff.TaskGroups = []*api.TaskGroupDiff{{Type: "Edited", Name: *job.ID, Fields: []*api.FieldDiff{
				{Type: "Edited", Name: "Count", Old: fmt.Sprint(*live.TaskGroups[0].Count), New: fmt.Sprint(*job.TaskGroups[0].Count)},
			}}}
		}
	}
	return resp, nil
}

func (f *fakeCluster) Register(_ context.Context, job *api.Job, opts nomadx.RegisterOptions) error {
	if f.beforeRegister != nil {
		hook := f.beforeRegister
		f.beforeRegister = nil
		hook()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.failRegister != nil {
		return f.failRegister
	}
	if !f.namespaces[*job.Namespace] {
		return fmt.Errorf("namespace %q not found", *job.Namespace)
	}
	k := key(*job.Namespace, *job.ID)
	live, exists := f.jobs[k]
	current := uint64(0)
	if exists {
		current = *live.JobModifyIndex
	}
	if opts.ModifyIndex != current {
		return nomadx.ErrConflict
	}
	var cp api.Job
	raw, _ := json.Marshal(job)
	_ = json.Unmarshal(raw, &cp)
	f.index++
	version := uint64(0)
	if exists {
		version = *live.Version + 1
		if opts.PreserveCounts {
			cp.TaskGroups[0].Count = live.TaskGroups[0].Count
		}
	}
	stop := false
	cp.JobModifyIndex, cp.Version, cp.Stop = &f.index, &version, &stop
	idx := f.index
	cp.JobModifyIndex = &idx
	f.jobs[k] = &cp
	f.registers++
	return nil
}

func (f *fakeCluster) Deregister(_ context.Context, ns, id string, purge bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	k := key(ns, id)
	j, ok := f.jobs[k]
	if !ok {
		return nil
	}
	if purge {
		delete(f.jobs, k)
		return nil
	}
	stop := true
	f.index++
	idx := f.index
	j.Stop, j.JobModifyIndex = &stop, &idx
	return nil
}

func (f *fakeCluster) Allocations(_ context.Context, ns, id string) ([]*api.AllocationListStub, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	j, ok := f.jobs[key(ns, id)]
	if !ok || *j.Stop {
		return nil, nil
	}
	status := "running"
	if *j.Type == "batch" {
		status = "complete"
	}
	if f.failAllocs {
		status = "failed"
	}
	var out []*api.AllocationListStub
	for i := 0; i < *j.TaskGroups[0].Count; i++ {
		out = append(out, &api.AllocationListStub{JobVersion: *j.Version, ClientStatus: status, DesiredStatus: "run"})
	}
	return out, nil
}

func (f *fakeCluster) LatestDeployment(context.Context, string, string) (*api.Deployment, error) {
	return nil, nil
}

func (f *fakeCluster) PromoteDeployment(context.Context, string, string) error { return nil }

func (f *fakeCluster) NamespaceExists(_ context.Context, name string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.namespaces[name], nil
}

func (f *fakeCluster) EnsureNamespace(_ context.Context, name string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.namespaces[name] {
		return false, nil
	}
	f.namespaces[name] = true
	return true, nil
}

func (f *fakeCluster) ReadVariable(_ context.Context, ns, p string) (*api.Variable, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	v, ok := f.vars[key(ns, p)]
	if !ok {
		return nil, nomadx.ErrNotFound
	}
	cp := *v
	return &cp, nil
}

func (f *fakeCluster) WriteVariable(_ context.Context, v *api.Variable) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	k := key(v.Namespace, v.Path)
	current := uint64(0)
	if existing, ok := f.vars[k]; ok {
		current = existing.ModifyIndex
	}
	if v.ModifyIndex != current {
		return nomadx.ErrConflict
	}
	f.index++
	cp := *v
	cp.ModifyIndex = f.index
	f.vars[k] = &cp
	return nil
}

func (f *fakeCluster) DeleteVariable(_ context.Context, ns, p string, _ uint64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.vars, key(ns, p))
	return nil
}

func (f *fakeCluster) ListVariables(_ context.Context, ns, prefix string) ([]*api.VariableMetadata, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []*api.VariableMetadata
	for _, v := range f.vars {
		if v.Namespace == ns && strings.HasPrefix(v.Path, prefix) {
			out = append(out, &api.VariableMetadata{Namespace: ns, Path: v.Path})
		}
	}
	return out, nil
}

func nomadxRegister() nomadx.RegisterOptions { return nomadx.RegisterOptions{} }
