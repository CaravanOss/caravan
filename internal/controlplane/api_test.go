package controlplane_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"

	v1 "github.com/CaravanOss/caravan/gen/caravan/v1"
	"github.com/CaravanOss/caravan/internal/agentlink"
	"github.com/CaravanOss/caravan/internal/health"
	"github.com/CaravanOss/caravan/internal/reconcile"
)

// startReportingAgent creates a cluster and runs an agent in it that reports apps.
func startReportingAgent(t *testing.T, e *env, cluster string, apps ...reconcile.Application) {
	t.Helper()
	ctx := context.Background()
	if _, err := e.clusters.CreateCluster(ctx, connect.NewRequest(&v1.CreateClusterRequest{Name: cluster})); err != nil {
		t.Fatal(err)
	}
	tok, err := e.clusters.CreateEnrollmentToken(ctx, connect.NewRequest(&v1.CreateEnrollmentTokenRequest{Cluster: cluster}))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if _, err := agentlink.Join(ctx, dir, tok.Msg.Token, cluster+"-node", "test", false); err != nil {
		t.Fatal(err)
	}
	ctrl := &fakeController{}
	ctrl.set(apps...)
	client := &agentlink.Client{
		DataDir: dir, Hostname: cluster + "-node", Version: "test",
		Controller:        func() agentlink.Controller { return ctrl },
		Logger:            slog.New(slog.NewTextHandler(io.Discard, nil)),
		HeartbeatInterval: 50 * time.Millisecond, StatusInterval: 20 * time.Millisecond,
	}
	runCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { client.Run(runCtx); close(done) }()
	t.Cleanup(func() { cancel(); <-done })
}

func TestListApplicationStatuses(t *testing.T) {
	ctx := context.Background()
	e := start(t, testDatabase(t), "")
	startReportingAgent(t, e, "staging", app("web", health.Progressing))
	startReportingAgent(t, e, "prod", app("web", health.Healthy), app("api", health.Healthy))
	if _, err := e.clusters.CreateCluster(ctx, connect.NewRequest(&v1.CreateClusterRequest{Name: "empty"})); err != nil {
		t.Fatal(err)
	}

	// Each status as cluster/name/health, in the order of the response.
	list := func(cluster string) []string {
		t.Helper()
		resp, err := e.clusters.ListApplicationStatuses(ctx, connect.NewRequest(&v1.ListApplicationStatusesRequest{Cluster: cluster}))
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, s := range resp.Msg.Applications {
			out = append(out, s.Cluster+"/"+s.Name+"/"+s.HealthStatus)
		}
		return out
	}
	eventually(t, "the statuses of both agents", func() bool { return len(list("")) == 3 })

	for _, tc := range []struct {
		cluster string
		want    []string
	}{
		{"", []string{"prod/api/Healthy", "prod/web/Healthy", "staging/web/Progressing"}},
		{"prod", []string{"prod/api/Healthy", "prod/web/Healthy"}},
		{"staging", []string{"staging/web/Progressing"}},
		{"empty", nil},
	} {
		if got := list(tc.cluster); !slices.Equal(got, tc.want) {
			t.Errorf("cluster %q: got %v, want %v", tc.cluster, got, tc.want)
		}
	}
	if _, err := e.clusters.ListApplicationStatuses(ctx, connect.NewRequest(&v1.ListApplicationStatusesRequest{Cluster: "nope"})); code(err) != connect.CodeNotFound {
		t.Errorf("unknown cluster: %v", err)
	}
}

// The web interface loads and recognises the control plane before sign-in;
// the API itself stays closed.
func TestPublicRoutes(t *testing.T) {
	url := apiURL(t, start(t, testDatabase(t), ""))
	get := func(path string) (*http.Response, []byte) {
		t.Helper()
		resp, err := http.Get(url + path)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		body, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		return resp, body
	}

	resp, body := get("/api/v1/status")
	var status struct {
		ControlPlane bool   `json:"controlPlane"`
		Version      string `json:"version"`
	}
	if err := json.Unmarshal(body, &status); err != nil {
		t.Fatalf("status: %v in %q", err, body)
	}
	if resp.StatusCode != http.StatusOK || !status.ControlPlane || status.Version == "" {
		t.Errorf("status: %d %s", resp.StatusCode, body)
	}

	// Without a built interface these serve a placeholder page, also HTML.
	for _, path := range []string{"/", "/clusters/prod"} {
		resp, body := get(path)
		if resp.StatusCode != http.StatusOK || !strings.HasPrefix(resp.Header.Get("Content-Type"), "text/html") ||
			!strings.Contains(strings.ToLower(string(body)), "<!doctype html>") {
			t.Errorf("GET %s: %d %s", path, resp.StatusCode, resp.Header.Get("Content-Type"))
		}
	}

	// An agent's API path is an error here, not a page.
	if resp, _ := get("/api/v1/applications"); resp.StatusCode != http.StatusNotFound {
		t.Errorf("unknown API path: %d", resp.StatusCode)
	}

	for _, method := range []string{"ClusterService/ListClusters", "ApplicationService/ListApplications", "RepositoryService/ListRepositories"} {
		resp, err := http.Post(url+"/caravan.v1."+method, "application/json", strings.NewReader("{}"))
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != http.StatusUnauthorized {
			t.Errorf("%s without a token: %d", method, resp.StatusCode)
		}
	}
}

// The last operation comes with its steps, such as the result of a dry
// run, when one application is asked for.
func TestLastOperation(t *testing.T) {
	ctx := context.Background()
	e := start(t, testDatabase(t), "")
	finished := time.Now()
	web := app("web", health.Healthy)
	web.Operation = &reconcile.Operation{
		ID: "op-7", Kind: "sync", Phase: reconcile.Succeeded, Message: "Dry run completed: no change was made.",
		DryRun: true, StartedAt: finished.Add(-time.Second), FinishedAt: &finished,
		Steps: []reconcile.Step{{Resource: "web/old", Action: "delete", Phase: reconcile.Succeeded, Message: "Would stop the job.", Time: finished}},
	}
	startReportingAgent(t, e, "prod", web, app("api", health.Healthy))

	list := func(application string) []*v1.ApplicationStatus {
		t.Helper()
		resp, err := e.clusters.ListApplicationStatuses(ctx, connect.NewRequest(&v1.ListApplicationStatusesRequest{Cluster: "prod", Application: application}))
		if err != nil {
			t.Fatal(err)
		}
		return resp.Msg.Applications
	}
	eventually(t, "the statuses", func() bool { return len(list("")) == 2 })
	for _, s := range list("") {
		if s.Operation != nil {
			t.Errorf("the list carries the operation of %s", s.Name)
		}
	}
	got := list("web")
	if len(got) != 1 {
		t.Fatalf("web: %d statuses", len(got))
	}
	op := got[0].Operation
	if op == nil || op.Id != "op-7" || !op.DryRun || op.FinishedAt == nil || len(op.Steps) != 1 ||
		op.Steps[0].Resource != "web/old" || op.Steps[0].Action != "delete" {
		t.Errorf("operation = %v", op)
	}
	if got := list("api"); len(got) != 1 || got[0].Operation != nil {
		t.Errorf("api = %v", got)
	}
}

// Of several creations with the same name at once, one wins and the others
// fail without changing it.
func TestCreateOnly(t *testing.T) {
	ctx := context.Background()
	e := start(t, testDatabase(t), "")
	if _, err := e.clusters.CreateCluster(ctx, connect.NewRequest(&v1.CreateClusterRequest{Name: "prod"})); err != nil {
		t.Fatal(err)
	}
	const n = 8
	race := func(create func(i int) error) (winner int) {
		t.Helper()
		errs := make([]error, n)
		var wg sync.WaitGroup
		for i := range n {
			wg.Add(1)
			go func() { defer wg.Done(); errs[i] = create(i) }()
		}
		wg.Wait()
		winner = -1
		for i, err := range errs {
			switch {
			case err == nil && winner < 0:
				winner = i
			case err == nil:
				t.Errorf("creations %d and %d both succeeded", winner, i)
			case code(err) != connect.CodeAlreadyExists:
				t.Errorf("creation %d: %v", i, err)
			}
		}
		if winner < 0 {
			t.Fatal("no creation succeeded")
		}
		return winner
	}

	putApp := func(path string, createOnly bool) error {
		_, err := e.apps.PutApplication(ctx, connect.NewRequest(&v1.PutApplicationRequest{CreateOnly: createOnly, Application: &v1.Application{
			Name: "web", Cluster: "prod", Repo: "https://git.example.com/deploy.git", Path: path,
		}}))
		return err
	}
	won := race(func(i int) error { return putApp(fmt.Sprintf("apps/%d", i), true) })
	apps, err := e.apps.ListApplications(ctx, connect.NewRequest(&v1.ListApplicationsRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	if got := apps.Msg.Applications; len(got) != 1 || got[0].Path != fmt.Sprintf("apps/%d", won) {
		t.Errorf("applications = %v, want the one of creation %d", got, won)
	}
	if err := putApp("apps/new", false); err != nil {
		t.Errorf("replacing: %v", err)
	}

	won = race(func(i int) error {
		_, err := e.repos.PutRepository(ctx, connect.NewRequest(&v1.PutRepositoryRequest{CreateOnly: true, Repository: &v1.Repository{
			Name: "deploy", Url: fmt.Sprintf("https://git.example.com/%d.git", i),
		}}))
		return err
	})
	repos, err := e.repos.ListRepositories(ctx, connect.NewRequest(&v1.ListRepositoriesRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	if got := repos.Msg.Repositories; len(got) != 1 || got[0].Url != fmt.Sprintf("https://git.example.com/%d.git", won) {
		t.Errorf("repositories = %v, want the one of creation %d", got, won)
	}
}
