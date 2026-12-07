package reconcile

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/CaravanOss/caravan/internal/config"
)

func TestRollbackPinsTheCommit(t *testing.T) {
	e := newEnv(t, map[string]string{"apps/web/web.nomad.hcl": jobFile("web", "v1")},
		application("web", "apps/web", automated(false, true)))
	a := e.cycle("web", nil)
	first := a.Sync.Target.SHA

	e.git.commit(func(f map[string]string) { f["apps/web/web.nomad.hcl"] = jobFile("web", "v2") })
	a = e.cycle("web", nil)
	if live, _ := e.cluster.GetJob(context.Background(), "default", "web"); spec(live) != "v2" {
		t.Fatalf("auto-sync did not deploy v2: %s", spec(live))
	}

	// Roll back to the first commit.
	a = e.cycle("web", &SyncRequest{Revision: first, InitiatedBy: "user"})
	if a.Operation.Kind != "rollback" || a.Operation.Phase != Succeeded {
		t.Fatalf("operation = %+v", a.Operation)
	}
	if live, _ := e.cluster.GetJob(context.Background(), "default", "web"); spec(live) != "v1" {
		t.Fatalf("rollback did not deploy v1: %s", spec(live))
	}
	if !a.Sync.Pinned || a.Sync.Target.SHA != first || a.Sync.Latest == nil || a.Sync.Status != Synced {
		t.Fatalf("after rollback: %+v", a.Sync)
	}

	// Auto-sync does not undo the rollback, but self-heal keeps it.
	a = e.cycle("web", nil)
	if live, _ := e.cluster.GetJob(context.Background(), "default", "web"); spec(live) != "v1" {
		t.Fatal("auto-sync redeployed the latest commit while pinned")
	}
	_ = e.cluster.Deregister(context.Background(), "default", "web", false)
	r, _ := e.ctrl.runner("web")
	r.lastAttemptAt = time.Time{}
	e.cycle("web", nil)
	if live, _ := e.cluster.GetJob(context.Background(), "default", "web"); *live.Stop || spec(live) != "v1" {
		t.Fatal("self-heal did not restore the pinned commit")
	}

	// A manual sync without revision returns to the latest commit.
	a = e.cycle("web", &SyncRequest{InitiatedBy: "user"})
	if live, _ := e.cluster.GetJob(context.Background(), "default", "web"); spec(live) != "v2" {
		t.Fatalf("sync did not return to v2: %s", spec(live))
	}
	if a.Sync.Pinned || a.Sync.Latest != nil {
		t.Errorf("pin not cleared: %+v", a.Sync)
	}
}

func TestRollbackDryRunKeepsState(t *testing.T) {
	e := newEnv(t, map[string]string{"apps/web/web.nomad.hcl": jobFile("web", "v1")}, application("web", "apps/web"))
	first := e.cycle("web", &SyncRequest{InitiatedBy: "user"}).Sync.Target.SHA
	e.git.commit(func(f map[string]string) { f["apps/web/web.nomad.hcl"] = jobFile("web", "v2") })
	e.cycle("web", &SyncRequest{InitiatedBy: "user"})

	a := e.cycle("web", &SyncRequest{Revision: first, DryRun: true})
	if a.Sync.Pinned || a.Sync.Target.SHA == first {
		t.Errorf("a dry run must not pin: %+v", a.Sync)
	}
	if a.Operation.Steps[0].Action != "update" {
		t.Errorf("dry run steps = %+v", a.Operation.Steps)
	}
	if _, err := e.ctrl.Get("web"); err != nil {
		t.Fatal(err)
	}
	a = e.cycle("web", &SyncRequest{Revision: "0000000000000000000000000000000000000099", InitiatedBy: "user"})
	if a.Operation.Phase != Failed {
		t.Errorf("unknown commit: %+v", a.Operation)
	}
}

func TestEvents(t *testing.T) {
	e := newEnv(t, map[string]string{"apps/web/web.nomad.hcl": jobFile("web", "v1")},
		application("web", "apps/web", automated(false, false)))
	e.cycle("web", nil)
	if got := e.eventTypes(); !slices.Equal(got, []string{config.EventSyncStarted, config.EventSyncSucceeded}) {
		t.Fatalf("events after first sync = %v", got)
	}

	// Drift: the job is changed in Nomad.
	live, _ := e.cluster.GetJob(context.Background(), "default", "web")
	live.Meta["spec"] = "edited"
	e.cluster.jobs[key("default", "web")] = live
	e.cycle("web", nil)
	if got := e.eventTypes(); !slices.Contains(got, config.EventDriftDetected) {
		t.Errorf("no drift event: %v", got)
	}

	// Health changes.
	e.cluster.failAllocs = true
	e.cycle("web", nil)
	if got := e.eventTypes(); !slices.Contains(got, config.EventHealthDegraded) {
		t.Errorf("no degraded event: %v", got)
	}
	e.cluster.failAllocs = false
	e.cycle("web", nil)
	if got := e.eventTypes(); !slices.Contains(got, config.EventHealthRecovered) {
		t.Errorf("no recovered event: %v", got)
	}

	// Dry runs are silent.
	e.cycle("web", &SyncRequest{DryRun: true})
	if got := e.eventTypes(); len(got) != 0 {
		t.Errorf("dry run sent %v", got)
	}
}

func TestUpdateApplications(t *testing.T) {
	e := newEnv(t, map[string]string{
		"apps/web/web.nomad.hcl": jobFile("web", "v1"),
		"apps/api/api.nomad.hcl": jobFile("api", "v1"),
	}, application("web", "apps/web"))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { e.ctrl.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()

	cfg := *e.ctrl.config()
	cfg.Applications = []config.Application{
		application("web", "apps/web", automated(false, false)),
		application("api", "apps/api"),
	}
	e.ctrl.Update(&cfg)

	waitFor(t, func() bool {
		a, err := e.ctrl.Get("api")
		return err == nil && a.Sync.Status == OutOfSync
	})
	waitFor(t, func() bool {
		a, _ := e.ctrl.Get("web")
		return a.Policy.AutoSync && a.Sync.Status == Synced
	})

	cfg2 := cfg
	cfg2.Applications = cfg.Applications[1:]
	e.ctrl.Update(&cfg2)
	if _, err := e.ctrl.Get("web"); err != ErrNotFound {
		t.Errorf("removed application still listed: %v", err)
	}
	if names := e.ctrl.List(); len(names) != 1 || names[0].Name != "api" {
		t.Errorf("list = %+v", names)
	}
	if err := e.ctrl.Release(context.Background(), "web", true); err != nil {
		t.Fatal(err)
	}
	if live, _ := e.cluster.GetJob(context.Background(), "default", "web"); live != nil && !*live.Stop {
		t.Error("Release did not stop the job")
	}
}

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not met in time")
		}
		time.Sleep(10 * time.Millisecond)
	}
}
