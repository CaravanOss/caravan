package controlplane_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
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
