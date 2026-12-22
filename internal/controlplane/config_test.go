package controlplane_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"connectrpc.com/connect"
	"google.golang.org/protobuf/proto"

	v1 "github.com/CaravanOss/caravan/gen/caravan/v1"
	"github.com/CaravanOss/caravan/internal/agentlink"
)

// fakeAgent records the configurations an agent receives.
type fakeAgent struct {
	mu     sync.Mutex
	last   *v1.ConfigSnapshot
	refuse string
}

func (f *fakeAgent) apply(s *v1.ConfigSnapshot) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.refuse != "" {
		return errors.New(f.refuse)
	}
	f.last = proto.Clone(s).(*v1.ConfigSnapshot)
	return nil
}

func (f *fakeAgent) snapshot() *v1.ConfigSnapshot {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.last
}

func names(s *v1.ConfigSnapshot) string {
	if s == nil {
		return "<none>"
	}
	var n []string
	for _, a := range s.Applications {
		n = append(n, a.Name)
	}
	for _, r := range s.Repositories {
		n = append(n, "repo:"+r.Name)
	}
	return strings.Join(n, ",")
}

func enrol(t *testing.T, e *env, cluster string, gateway string) string {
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
	if _, err := agentlink.Join(ctx, dir, tok.Msg.Token, cluster+"-1", "test", false); err != nil {
		t.Fatal(err)
	}
	rewriteGateway(t, dir, gateway)
	return dir
}

func runAgent(t *testing.T, dir string, f *fakeAgent) (stop func()) {
	ctx, cancel := context.WithCancel(context.Background())
	client := &agentlink.Client{
		DataDir: dir, Hostname: "node", Version: "test",
		Controller:        func() agentlink.Controller { return &fakeController{} },
		Apply:             f.apply,
		Logger:            slog.New(slog.NewTextHandler(io.Discard, nil)),
		HeartbeatInterval: 50 * time.Millisecond, StatusInterval: 20 * time.Millisecond,
	}
	done := make(chan struct{})
	go func() { client.Run(ctx); close(done) }()
	stopped := false
	stop = func() {
		if !stopped {
			stopped = true
			cancel()
			<-done
		}
	}
	t.Cleanup(stop)
	return stop
}

func TestConfigDelivery(t *testing.T) {
	ctx := context.Background()
	dbURL := testDatabase(t)
	admin := strings.Repeat("t", 40)
	a := start(t, dbURL, admin) // The agents connect here,
	b := start(t, dbURL, admin) // the changes are made here.

	prodDir := enrol(t, b, "prod", a.gateway)
	stagingDir := enrol(t, b, "staging", a.gateway)
	prod, staging := &fakeAgent{}, &fakeAgent{}
	stopProd := runAgent(t, prodDir, prod)
	runAgent(t, stagingDir, staging)

	// A new agent receives an empty configuration.
	eventually(t, "the first configuration", func() bool { return prod.snapshot() != nil && staging.snapshot() != nil })

	password := "s3cret"
	if _, err := b.repos.PutRepository(ctx, connect.NewRequest(&v1.PutRepositoryRequest{Repository: &v1.Repository{
		Name: "deploy", Url: "https://git.example.com/deploy.git", Username: "bot", Password: &password,
	}})); err != nil {
		t.Fatal(err)
	}
	put := func(name, cluster string) {
		t.Helper()
		if _, err := b.apps.PutApplication(ctx, connect.NewRequest(&v1.PutApplicationRequest{Application: &v1.Application{
			Name: name, Cluster: cluster, Repo: "https://git.example.com/deploy.git", Path: "apps/" + name,
			SyncPolicy: &v1.SyncPolicy{AutoSync: true},
		}})); err != nil {
			t.Fatal(err)
		}
	}
	put("web", "prod")
	put("api", "prod")
	put("docs", "staging")

	// Each agent gets its applications and the credentials they use.
	eventually(t, "the applications of prod", func() bool { return names(prod.snapshot()) == "api,web,repo:deploy" })
	eventually(t, "the applications of staging", func() bool { return names(staging.snapshot()) == "docs,repo:deploy" })
	if r := prod.snapshot().Repositories[0]; r.GetPassword() != password || r.Username != "bot" {
		t.Errorf("the agent got the repository %v", r)
	}

	// The API never returns secrets.
	repos, err := b.repos.ListRepositories(ctx, connect.NewRequest(&v1.ListRepositoriesRequest{}))
	if err != nil {
		t.Fatal(err)
	}
	if r := repos.Msg.Repositories[0]; r.Password != nil || !r.PasswordSet {
		t.Errorf("listed repository: %v", r)
	}
	// A change without the password keeps it.
	if _, err := b.repos.PutRepository(ctx, connect.NewRequest(&v1.PutRepositoryRequest{Repository: &v1.Repository{
		Name: "deploy", Url: "https://git.example.com/deploy.git", Username: "deploy-bot",
	}})); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the new user name", func() bool {
		r := prod.snapshot().Repositories
		return len(r) == 1 && r[0].Username == "deploy-bot" && r[0].GetPassword() == password
	})

	// The agent reports the version it runs.
	cluster := func(name string) *v1.Cluster {
		resp, err := b.clusters.GetCluster(ctx, connect.NewRequest(&v1.GetClusterRequest{Name: name}))
		if err != nil {
			t.Fatal(err)
		}
		return resp.Msg.Cluster
	}
	eventually(t, "the agent to report its version", func() bool {
		c := cluster("prod")
		return c.Agents[0].ConfigVersion == c.ConfigVersion && c.Agents[0].ConfigError == ""
	})

	// Moving an application changes both clusters.
	put("api", "staging")
	eventually(t, "the move", func() bool {
		return names(prod.snapshot()) == "web,repo:deploy" && names(staging.snapshot()) == "api,docs,repo:deploy"
	})

	// A refused configuration is reported, and the last one stays.
	staging.mu.Lock()
	staging.refuse = "namespace web: no such thing"
	staging.mu.Unlock()
	put("docs", "staging")
	eventually(t, "the refusal", func() bool { return cluster("staging").Agents[0].ConfigError == "namespace web: no such thing" })

	// A repository in use cannot be deleted.
	if _, err := b.repos.DeleteRepository(ctx, connect.NewRequest(&v1.DeleteRepositoryRequest{Name: "deploy"})); code(err) != connect.CodeFailedPrecondition {
		t.Errorf("deleting a repository in use: %v", err)
	}

	// Changes made while the agent is away reach it when it comes back,
	// and the agent starts with the last configuration it applied.
	stopProd()
	if _, err := b.apps.DeleteApplication(ctx, connect.NewRequest(&v1.DeleteApplicationRequest{Name: "web"})); err != nil {
		t.Fatal(err)
	}
	restarted := &fakeAgent{}
	runAgent(t, prodDir, restarted)
	eventually(t, "the configuration after a restart", func() bool { return restarted.snapshot() != nil && names(restarted.snapshot()) == "" })

	// Invalid applications are refused by the API.
	for _, app := range []*v1.Application{
		{Name: "Bad Name", Cluster: "prod", Repo: "https://x/y.git"},
		{Name: "nocluster", Repo: "https://x/y.git"},
		{Name: "unknown", Cluster: "nope", Repo: "https://x/y.git"},
		{Name: "norepo", Cluster: "prod"},
		{Name: "badtimeout", Cluster: "prod", Repo: "https://x/y.git", SyncPolicy: &v1.SyncPolicy{HealthTimeout: "soon"}},
	} {
		_, err := b.apps.PutApplication(ctx, connect.NewRequest(&v1.PutApplicationRequest{Application: app}))
		if c := code(err); c != connect.CodeInvalidArgument && c != connect.CodeNotFound {
			t.Errorf("application %s: %v", app.Name, err)
		}
	}
}
