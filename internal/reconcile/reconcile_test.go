package reconcile

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CaravanOss/caravan/internal/config"
	"github.com/CaravanOss/caravan/internal/health"
)

func jobFile(id, spec string, extra ...string) string {
	return "job \"" + id + "\" {\n  spec = \"" + spec + "\"\n" + strings.Join(extra, "\n") + "\n}\n"
}

type env struct {
	t       *testing.T
	git     *fakeGit
	cluster *fakeCluster
	ctrl    *Controller

	mu     sync.Mutex
	events []Event
}

// eventTypes returns the types of the events received so far and forgets
// them.
func (e *env) eventTypes() []string {
	e.mu.Lock()
	defer e.mu.Unlock()
	var out []string
	for _, ev := range e.events {
		out = append(out, ev.Type)
	}
	e.events = nil
	return out
}

func newEnv(t *testing.T, files map[string]string, apps ...config.Application) *env {
	t.Helper()
	cfg := &config.Config{
		Agent:        config.Agent{StateNamespace: "default", PollInterval: time.Hour},
		Cluster:      config.Cluster{Name: "test"},
		Applications: apps,
	}
	e := &env{t: t, git: newFakeGit(files), cluster: newFakeCluster()}
	hist, _ := NewHistoryStore("")
	e.ctrl = New(Options{
		Config:       cfg,
		Git:          e.git,
		Cluster:      e.cluster,
		History:      hist,
		Logger:       slog.New(slog.NewTextHandler(io.Discard, nil)),
		WaitInterval: time.Millisecond,
		Events: func(ev Event) {
			e.mu.Lock()
			e.events = append(e.events, ev)
			e.mu.Unlock()
		},
	})
	return e
}

func application(name, dir string, mutate ...func(*config.Application)) config.Application {
	a := config.Application{
		Name:        name,
		Project:     "default",
		Source:      config.Source{Repo: "https://example.com/repo.git", Revision: "main", Path: dir, Include: config.DefaultInclude},
		Destination: config.Destination{Cluster: "test", Namespace: "default"},
		SyncPolicy: config.SyncPolicy{
			HealthTimeout: time.Second,
			Retry:         config.Retry{Limit: 2, Backoff: time.Millisecond, Factor: 1, Max: time.Millisecond},
		},
	}
	for _, m := range mutate {
		m(&a)
	}
	return a
}

func automated(prune, selfHeal bool) func(*config.Application) {
	return func(a *config.Application) {
		a.SyncPolicy.Automated = &config.Automated{Prune: prune, SelfHeal: selfHeal}
	}
}

// cycle runs one refresh (and sync if requested) synchronously.
func (e *env) cycle(app string, req *SyncRequest) Application {
	e.t.Helper()
	r, _ := e.ctrl.runner(app)
	var job *syncJob
	if req != nil {
		job = &syncJob{id: newID(), req: *req}
	}
	r.cycle(context.Background(), job)
	return r.snapshot()
}

func (e *env) resource(a Application, name string) Resource {
	e.t.Helper()
	for _, r := range a.Resources {
		if r.Name == name {
			return r
		}
	}
	e.t.Fatalf("resource %s not found in %+v", name, a.Resources)
	return Resource{}
}

func TestManualSync(t *testing.T) {
	e := newEnv(t, map[string]string{
		"apps/web/web.nomad.hcl": jobFile("web", "v1"),
		"apps/web/api.nomad.hcl": jobFile("api", "v1"),
	}, application("web", "apps/web"))

	a := e.cycle("web", nil)
	if a.Sync.Status != OutOfSync || a.Sync.Changes != 2 {
		t.Fatalf("before sync: %s with %d changes", a.Sync.Status, a.Sync.Changes)
	}
	if e.cluster.registers != 0 {
		t.Fatal("a refresh must never change Nomad")
	}

	a = e.cycle("web", &SyncRequest{InitiatedBy: "user"})
	if a.Operation == nil || a.Operation.Phase != Succeeded {
		t.Fatalf("operation = %+v", a.Operation)
	}
	if a.Sync.Status != Synced || a.Health.Status != health.Healthy {
		t.Fatalf("after sync: %s / %s (%s)", a.Sync.Status, a.Health.Status, a.Health.Message)
	}
	if a.Sync.Deployed == nil || a.Sync.Deployed.SHA != a.Sync.Target.SHA {
		t.Errorf("deployed revision not recorded: %+v", a.Sync.Deployed)
	}
	if !e.resource(a, "web").Managed {
		t.Error("synced jobs must be owned by the application")
	}

	// Change Git: only the changed job is registered again.
	e.git.commit(func(f map[string]string) { f["apps/web/web.nomad.hcl"] = jobFile("web", "v2") })
	before := e.cluster.registers
	a = e.cycle("web", &SyncRequest{InitiatedBy: "user"})
	if e.cluster.registers-before != 1 {
		t.Errorf("%d registrations, want 1", e.cluster.registers-before)
	}
	if a.Sync.Status != Synced {
		t.Errorf("sync status = %s", a.Sync.Status)
	}
}

func TestDryRunChangesNothing(t *testing.T) {
	e := newEnv(t, map[string]string{"apps/web/web.nomad.hcl": jobFile("web", "v1")}, application("web", "apps/web"))
	a := e.cycle("web", &SyncRequest{DryRun: true})
	if e.cluster.registers != 0 {
		t.Fatal("dry run registered a job")
	}
	if a.Operation.Phase != Succeeded || len(a.Operation.Steps) != 1 || a.Operation.Steps[0].Action != "create" {
		t.Errorf("operation = %+v", a.Operation)
	}
}

func TestAutoSyncPruneAndSelfHeal(t *testing.T) {
	e := newEnv(t, map[string]string{
		"apps/web/web.nomad.hcl":    jobFile("web", "v1"),
		"apps/web/worker.nomad.hcl": jobFile("worker", "v1"),
	}, application("web", "apps/web", automated(true, true)))

	a := e.cycle("web", nil)
	if a.Sync.Status != Synced {
		t.Fatalf("auto-sync did not run: %s, op %+v", a.Sync.Status, a.Operation)
	}

	// Drift: someone stops a job by hand. Self-heal restores it.
	_ = e.cluster.Deregister(context.Background(), "default", "worker", false)
	e.ctrl.runners["web"].lastAttemptAt = time.Time{} // skip the self-heal delay
	a = e.cycle("web", nil)
	if a.Operation.InitiatedBy != "self-heal" || a.Sync.Status != Synced {
		t.Fatalf("self-heal did not run: %+v", a.Operation)
	}

	// Removing a file from Git prunes the job.
	e.git.commit(func(f map[string]string) { delete(f, "apps/web/worker.nomad.hcl") })
	a = e.cycle("web", nil)
	job, _ := e.cluster.GetJob(context.Background(), "default", "worker")
	if job == nil || !*job.Stop {
		t.Fatal("the removed job was not stopped")
	}
	if a.Sync.Status != Synced || len(a.Resources) != 1 {
		t.Errorf("after prune: %s, resources %+v", a.Sync.Status, a.Resources)
	}
}

func TestPruneSafety(t *testing.T) {
	e := newEnv(t, map[string]string{"apps/web/web.nomad.hcl": jobFile("web", "v1")},
		application("web", "apps/web", automated(true, false)))
	e.cycle("web", nil)

	// An empty source never deletes everything without confirmation.
	e.git.commit(func(f map[string]string) { delete(f, "apps/web/web.nomad.hcl") })
	a := e.cycle("web", nil)
	if a.Operation.Phase != Failed || !strings.Contains(a.Operation.Message, "no job") {
		t.Fatalf("operation = %+v", a.Operation)
	}
	if job, _ := e.cluster.GetJob(context.Background(), "default", "web"); *job.Stop {
		t.Fatal("the job was deleted")
	}

	a = e.cycle("web", &SyncRequest{Prune: true, ConfirmPrune: true})
	if a.Operation.Phase != Succeeded {
		t.Fatalf("confirmed prune failed: %s", a.Operation.Message)
	}
	if job, _ := e.cluster.GetJob(context.Background(), "default", "web"); !*job.Stop {
		t.Fatal("the confirmed prune did not stop the job")
	}
}

func TestPruneAnnotation(t *testing.T) {
	e := newEnv(t, map[string]string{
		"apps/web/web.nomad.hcl": jobFile("web", "v1"),
		"apps/web/db.nomad.hcl":  "# caravan:prune = false\n" + jobFile("db", "v1"),
	}, application("web", "apps/web"))
	e.cycle("web", &SyncRequest{})
	e.git.commit(func(f map[string]string) { delete(f, "apps/web/db.nomad.hcl") })
	a := e.cycle("web", &SyncRequest{Prune: true})
	if a.Operation.Phase != Succeeded {
		t.Fatal(a.Operation.Message)
	}
	if job, _ := e.cluster.GetJob(context.Background(), "default", "db"); *job.Stop {
		t.Fatal("a job annotated with caravan:prune = false was deleted")
	}
}

func TestConcurrentChangeIsReplanned(t *testing.T) {
	e := newEnv(t, map[string]string{"apps/web/web.nomad.hcl": jobFile("web", "v1")}, application("web", "apps/web"))
	e.cycle("web", &SyncRequest{})
	e.git.commit(func(f map[string]string) { f["apps/web/web.nomad.hcl"] = jobFile("web", "v2") })
	e.cycle("web", nil)

	// Someone changes the job between the refresh and the registration.
	e.cluster.beforeRegister = func() {
		j, _ := e.cluster.GetJob(context.Background(), "default", "web")
		j.Meta = map[string]string{"spec": "manual"}
		e.cluster.mu.Lock()
		e.cluster.index++
		idx := e.cluster.index
		j.JobModifyIndex = &idx
		e.cluster.jobs[key("default", "web")] = j
		e.cluster.mu.Unlock()
	}
	r := e.ctrl.runners["web"]
	op := &Operation{ID: "x"}
	if err := r.sync(context.Background(), r.last, SyncRequest{}, op); err != nil {
		t.Fatalf("sync: %v", err)
	}
	job, _ := e.cluster.GetJob(context.Background(), "default", "web")
	if job.Meta["spec"] != "v2" {
		t.Errorf("spec = %q, want v2", job.Meta["spec"])
	}
}

func TestOwnershipConflict(t *testing.T) {
	e := newEnv(t, map[string]string{
		"apps/a/web.nomad.hcl": jobFile("web", "v1"),
		"apps/b/web.nomad.hcl": jobFile("web", "v2"),
	}, application("a", "apps/a"), application("b", "apps/b"))

	e.cycle("a", &SyncRequest{})
	b := e.cycle("b", &SyncRequest{})
	if b.Operation.Phase != Failed || !strings.Contains(b.Operation.Message, `managed by application "a"`) {
		t.Fatalf("operation = %+v", b.Operation)
	}
	if e.resource(b, "web").OwnedBy != "a" {
		t.Error("the conflict must be visible on the resource")
	}
	job, _ := e.cluster.GetJob(context.Background(), "default", "web")
	if job.Meta["spec"] != "v1" {
		t.Error("application b overwrote a job owned by application a")
	}
}

func TestExistingJobIsNotAdoptedAutomatically(t *testing.T) {
	e := newEnv(t, map[string]string{"apps/web/web.nomad.hcl": jobFile("web", "v2")},
		application("web", "apps/web", automated(false, false)))
	// The job already exists in Nomad, deployed by something else.
	existing, _ := e.cluster.ParseJob(context.Background(), jobFile("web", "v1"), "")
	_ = e.cluster.Register(context.Background(), existing, nomadxRegister())

	a := e.cycle("web", nil)
	if a.Operation != nil {
		t.Fatalf("auto-sync took over an existing job: %+v", a.Operation)
	}
	if !hasCondition(a, "not managed by Caravan") {
		t.Errorf("conditions = %+v", a.Conditions)
	}
	a = e.cycle("web", &SyncRequest{InitiatedBy: "user"})
	if a.Operation.Phase != Succeeded || !e.resource(a, "web").Managed {
		t.Fatalf("manual sync must adopt the job: %+v", a.Operation)
	}
}

func TestRetryStopsAfterLimit(t *testing.T) {
	e := newEnv(t, map[string]string{"apps/web/web.nomad.hcl": jobFile("web", "v1")},
		application("web", "apps/web", automated(false, false)))
	e.cluster.failRegister = errors.New("boom")

	for i := 0; i < 4; i++ {
		e.cycle("web", nil)
		time.Sleep(2 * time.Millisecond)
	}
	r := e.ctrl.runners["web"]
	if r.attempts != 2 {
		t.Errorf("attempts = %d, want the retry limit (2)", r.attempts)
	}
	a := r.snapshot()
	if !hasCondition(a, "Automatic sync stopped") {
		t.Errorf("conditions = %+v", a.Conditions)
	}

	// A new commit resets the retries.
	e.cluster.failRegister = nil
	e.git.commit(func(f map[string]string) { f["apps/web/web.nomad.hcl"] = jobFile("web", "v2") })
	a = e.cycle("web", nil)
	if a.Sync.Status != Synced {
		t.Errorf("new commit not synced: %+v", a.Operation)
	}
}

func TestHooksAndWaves(t *testing.T) {
	e := newEnv(t, map[string]string{
		"apps/web/db.nomad.hcl":      "# caravan:sync-wave = -1\n" + jobFile("db", "v1"),
		"apps/web/web.nomad.hcl":     jobFile("web", "v1"),
		"apps/web/migrate.nomad.hcl": "# caravan:hook = PreSync\n# caravan:hook-delete-policy = HookSucceeded\n" + jobFile("migrate", "v1", `type = "batch"`),
	}, application("web", "apps/web"))

	a := e.cycle("web", &SyncRequest{})
	if a.Operation.Phase != Succeeded {
		t.Fatalf("sync failed: %s", a.Operation.Message)
	}
	var order []string
	for _, s := range a.Operation.Steps {
		if s.Phase == Succeeded {
			order = append(order, s.Resource)
		}
	}
	want := "default/migrate,default/db,default/web"
	if got := strings.Join(order, ","); got != want {
		t.Errorf("order = %s, want %s", got, want)
	}
	if _, err := e.cluster.GetJob(context.Background(), "default", "migrate"); err == nil {
		t.Error("a HookSucceeded hook must be purged after success")
	}
	if a.Sync.Status != Synced {
		t.Errorf("hooks must not make the application OutOfSync: %+v", a.Resources)
	}
}

func TestIgnoreDifferences(t *testing.T) {
	e := newEnv(t, map[string]string{"apps/web/web.nomad.hcl": jobFile("web", "v1", "count = 2")},
		application("web", "apps/web", func(a *config.Application) {
			a.IgnoreDifferences = []config.IgnoreDifferences{{Paths: []string{"TaskGroups[*].Count"}}}
		}))
	e.cycle("web", &SyncRequest{})

	// The autoscaler changes the count.
	j, _ := e.cluster.GetJob(context.Background(), "default", "web")
	five := 5
	j.TaskGroups[0].Count = &five
	e.cluster.jobs[key("default", "web")] = j

	a := e.cycle("web", nil)
	if a.Sync.Status != Synced {
		t.Fatalf("an ignored count change made the app %s", a.Sync.Status)
	}

	// A real change is applied without resetting the count.
	e.git.commit(func(f map[string]string) { f["apps/web/web.nomad.hcl"] = jobFile("web", "v2", "count = 2") })
	e.cycle("web", &SyncRequest{})
	j, _ = e.cluster.GetJob(context.Background(), "default", "web")
	if *j.TaskGroups[0].Count != 5 || j.Meta["spec"] != "v2" {
		t.Errorf("count = %d, spec = %s", *j.TaskGroups[0].Count, j.Meta["spec"])
	}
}

func TestGitErrorIsReported(t *testing.T) {
	e := newEnv(t, map[string]string{}, application("web", "apps/web"))
	e.git.failure = errors.New("authentication failed")
	a := e.cycle("web", nil)
	if a.Sync.Status != Unknown || !hasCondition(a, "Cannot fetch the Git repository") {
		t.Errorf("status = %s, conditions = %+v", a.Sync.Status, a.Conditions)
	}
}

func hasCondition(a Application, text string) bool {
	for _, c := range a.Conditions {
		if strings.Contains(c.Title, text) || strings.Contains(c.Message, text) {
			return true
		}
	}
	return false
}
