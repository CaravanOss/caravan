package controlplane_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"

	v1 "github.com/CaravanOss/caravan/gen/caravan/v1"
	"github.com/CaravanOss/caravan/internal/agentlink"
	"github.com/CaravanOss/caravan/internal/controlplane/pki"
	"github.com/CaravanOss/caravan/internal/health"
	"github.com/CaravanOss/caravan/internal/reconcile"
)

// fakeController stands for the agent's reconciliation controller.
type fakeController struct {
	mu     sync.Mutex
	apps   []reconcile.Application
	syncs  []reconcile.SyncRequest
	synced []string
}

func (f *fakeController) List() []reconcile.Application {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]reconcile.Application{}, f.apps...)
}

func (f *fakeController) Refresh(name string) error {
	if !f.has(name) {
		return reconcile.ErrNotFound
	}
	return nil
}

func (f *fakeController) Sync(name string, req reconcile.SyncRequest) (string, error) {
	if !f.has(name) {
		return "", reconcile.ErrNotFound
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.syncs = append(f.syncs, req)
	f.synced = append(f.synced, name)
	return "op-1", nil
}

func (f *fakeController) has(name string) bool {
	for _, a := range f.List() {
		if a.Name == name {
			return true
		}
	}
	return false
}

func (f *fakeController) set(apps ...reconcile.Application) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.apps = apps
}

func app(name string, h health.Status) reconcile.Application {
	return reconcile.Application{
		Name: name, Project: "default", Destination: reconcile.Destination{Namespace: "web"},
		Sync: reconcile.SyncInfo{Status: reconcile.Synced}, Health: health.Report{Status: h, Message: string(h)},
	}
}

func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func TestAgentStream(t *testing.T) {
	ctx := context.Background()
	dbURL := testDatabase(t)
	admin := strings.Repeat("t", 40)
	// Two replicas of the control plane share the database: the agent
	// connects to the first, the API calls go to the second.
	a := start(t, dbURL, admin)
	b := start(t, dbURL, admin)

	for _, name := range []string{"prod", "empty"} {
		if _, err := b.clusters.CreateCluster(ctx, connect.NewRequest(&v1.CreateClusterRequest{Name: name})); err != nil {
			t.Fatal(err)
		}
	}
	tok, err := b.clusters.CreateEnrollmentToken(ctx, connect.NewRequest(&v1.CreateEnrollmentTokenRequest{Cluster: "prod"}))
	if err != nil {
		t.Fatal(err)
	}
	// The token of replica B names B's gateway; the agent may use A's: both
	// share the certificate authority.
	dir := t.TempDir()
	if _, err := agentlink.Join(ctx, dir, tok.Msg.Token, "node-1", "test", false); err != nil {
		t.Fatal(err)
	}
	rewriteGateway(t, dir, a.gateway)

	ctrl := &fakeController{}
	ctrl.set(app("web", health.Healthy), app("api", health.Progressing))
	client := &agentlink.Client{
		DataDir: dir, Hostname: "node-1", Version: "test",
		Controller:        func() agentlink.Controller { return ctrl },
		Logger:            slog.New(slog.NewTextHandler(io.Discard, nil)),
		HeartbeatInterval: 50 * time.Millisecond, StatusInterval: 20 * time.Millisecond,
	}
	runCtx, cancelRun := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { client.Run(runCtx); close(done) }()
	stop := func() { cancelRun(); <-done }
	defer cancelRun()

	apps := func() map[string]*v1.ApplicationStatus {
		resp, err := b.clusters.ListApplicationStatuses(ctx, connect.NewRequest(&v1.ListApplicationStatusesRequest{Cluster: "prod"}))
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]*v1.ApplicationStatus{}
		for _, s := range resp.Msg.Applications {
			out[s.Name] = s
		}
		return out
	}
	eventually(t, "the statuses", func() bool { return len(apps()) == 2 })
	if s := apps()["api"]; s.HealthStatus != "Progressing" || s.Namespace != "web" || s.SyncStatus != "Synced" {
		t.Errorf("api = %+v", s)
	}
	cl, _ := b.clusters.GetCluster(ctx, connect.NewRequest(&v1.GetClusterRequest{Name: "prod"}))
	if ag := cl.Msg.Cluster.Agents; len(ag) != 1 || !ag[0].Connected || ag[0].Hostname != "node-1" {
		t.Fatalf("agents = %+v", ag)
	}

	// Commands go from replica B to the agent on replica A, and back.
	resp, err := b.clusters.SyncApplication(ctx, connect.NewRequest(&v1.SyncApplicationRequest{Cluster: "prod", Application: "web", Prune: true, ConfirmPrune: true}))
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if resp.Msg.OperationId != "op-1" || len(ctrl.syncs) != 1 || !ctrl.syncs[0].Prune || !ctrl.syncs[0].ConfirmPrune || ctrl.syncs[0].InitiatedBy != "control plane" {
		t.Fatalf("sync = %+v, agent got %+v", resp.Msg, ctrl.syncs)
	}
	if _, err := b.clusters.SyncApplication(ctx, connect.NewRequest(&v1.SyncApplicationRequest{Cluster: "prod", Application: "nope"})); code(err) != connect.CodeFailedPrecondition ||
		!strings.Contains(err.Error(), "no application") {
		t.Errorf("unknown application: %v", err)
	}
	if _, err := b.clusters.RefreshApplication(ctx, connect.NewRequest(&v1.RefreshApplicationRequest{Cluster: "prod", Application: "api"})); err != nil {
		t.Errorf("refresh: %v", err)
	}
	if _, err := b.clusters.RefreshApplication(ctx, connect.NewRequest(&v1.RefreshApplicationRequest{Cluster: "empty", Application: "x"})); code(err) != connect.CodeFailedPrecondition {
		t.Errorf("cluster without agent: %v", err)
	}

	// Changes are reported; removed applications are forgotten.
	ctrl.set(app("web", health.Degraded))
	eventually(t, "the new statuses", func() bool {
		s := apps()
		return len(s) == 1 && s["web"] != nil && s["web"].HealthStatus == "Degraded"
	})

	// Renewal gives a new certificate the gateway accepts.
	before := certSerial(t, dir)
	if err := client.Renew(ctx); err != nil {
		t.Fatalf("renew: %v", err)
	}
	if certSerial(t, dir) == before {
		t.Fatal("the certificate did not change")
	}
	ctrl.set(app("web", health.Healthy))
	eventually(t, "a report after the renewal", func() bool { return apps()["web"].HealthStatus == "Healthy" })

	// A stopped agent shows as disconnected at once, and commands fail
	// without waiting for it.
	stop()
	eventually(t, "the disconnection", func() bool {
		cl, _ := b.clusters.GetCluster(ctx, connect.NewRequest(&v1.GetClusterRequest{Name: "prod"}))
		return !cl.Msg.Cluster.Agents[0].Connected
	})
	started := time.Now()
	if _, err := b.clusters.RefreshApplication(ctx, connect.NewRequest(&v1.RefreshApplicationRequest{Cluster: "prod", Application: "web"})); code(err) != connect.CodeFailedPrecondition ||
		time.Since(started) > 2*time.Second {
		t.Errorf("refresh with the agent stopped: %v after %s", err, time.Since(started))
	}

	// Deleting the cluster revokes the agent.
	if _, err := b.clusters.DeleteCluster(ctx, connect.NewRequest(&v1.DeleteClusterRequest{Name: "prod"})); err != nil {
		t.Fatal(err)
	}
	if err := client.Renew(ctx); err == nil || !strings.Contains(err.Error(), "no longer enrolled") {
		t.Fatalf("renew after deletion: %v", err)
	}
}

// rewriteGateway points an enrolled agent at another replica's gateway.
func rewriteGateway(t *testing.T, dir, gateway string) {
	t.Helper()
	p := filepath.Join(dir, "controlplane", "agent.json")
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	var id map[string]any
	if err := json.Unmarshal(raw, &id); err != nil {
		t.Fatal(err)
	}
	id["gateway"] = gateway
	raw, _ = json.Marshal(id)
	if err := os.WriteFile(p, raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

func certSerial(t *testing.T, dir string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(dir, "controlplane", "agent.crt"))
	if err != nil {
		t.Fatal(err)
	}
	c, err := pki.ParseCertificate(raw)
	if err != nil {
		t.Fatal(err)
	}
	return c.SerialNumber.String()
}
