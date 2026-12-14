package controlplane_test

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5"

	v1 "github.com/CaravanOss/caravan/gen/caravan/v1"
	"github.com/CaravanOss/caravan/gen/caravan/v1/caravanv1connect"
	"github.com/CaravanOss/caravan/internal/agentlink"
	"github.com/CaravanOss/caravan/internal/controlplane"
)

const secretKey = "0123456789abcdef0123456789abcdef"

// testDatabase creates an empty database for the test on the server of
// CARAVAN_TEST_DATABASE_URL, and drops it at the end.
func testDatabase(t *testing.T) string {
	t.Helper()
	base := os.Getenv("CARAVAN_TEST_DATABASE_URL")
	if base == "" {
		t.Skip("set CARAVAN_TEST_DATABASE_URL to a PostgreSQL server to run the control plane tests")
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, base)
	if err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("caravan_test_%d", os.Getpid()) + "_" + strings.ToLower(strings.NewReplacer("/", "_", "-", "_").Replace(t.Name()))
	if _, err := admin.Exec(ctx, "CREATE DATABASE "+pgx.Identifier{name}.Sanitize()); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = admin.Exec(context.Background(), "DROP DATABASE "+pgx.Identifier{name}.Sanitize()+" WITH (FORCE)")
		admin.Close(context.Background())
	})
	u, _ := url.Parse(base)
	u.Path = "/" + name
	return u.String()
}

type env struct {
	srv      *controlplane.Server
	token    string
	clusters caravanv1connect.ClusterServiceClient
	repos    caravanv1connect.RepositoryServiceClient
	apps     caravanv1connect.ApplicationServiceClient
	gateway  string
}

func start(t *testing.T, dbURL string, adminToken string) *env {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	gw := "https://" + ln.Addr().String()
	srv, token, err := controlplane.New(context.Background(), controlplane.Options{
		DatabaseURL: dbURL, SecretKey: secretKey, AdminToken: adminToken, GatewayURL: gw,
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(srv.Close)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	srv.Start(ctx)
	gws := httptest.NewUnstartedServer(srv.GatewayHandler())
	gws.Listener = ln
	gws.TLS = srv.GatewayTLS()
	gws.EnableHTTP2 = true
	gws.StartTLS()
	t.Cleanup(gws.Close)
	api := httptest.NewServer(srv.APIHandler())
	t.Cleanup(api.Close)
	if adminToken != "" {
		token = adminToken
	}
	return &env{
		srv: srv, token: token, gateway: gw,
		clusters: caravanv1connect.NewClusterServiceClient(http.DefaultClient, api.URL, connect.WithInterceptors(bearer(token))),
		repos:    caravanv1connect.NewRepositoryServiceClient(http.DefaultClient, api.URL, connect.WithInterceptors(bearer(token))),
		apps:     caravanv1connect.NewApplicationServiceClient(http.DefaultClient, api.URL, connect.WithInterceptors(bearer(token))),
	}
}

func bearer(token string) connect.UnaryInterceptorFunc {
	return func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			if token != "" {
				req.Header().Set("Authorization", "Bearer "+token)
			}
			return next(ctx, req)
		}
	}
}

func code(err error) connect.Code {
	var cerr *connect.Error
	if errors.As(err, &cerr) {
		return cerr.Code()
	}
	return 0
}

func TestEnrolment(t *testing.T) {
	ctx := context.Background()
	dbURL := testDatabase(t)
	e := start(t, dbURL, "")
	if !strings.HasPrefix(e.token, "cvna_") {
		t.Fatalf("no administrator token generated on the first start: %q", e.token)
	}

	// A restart keeps the certificate authority and the token.
	again := start(t, dbURL, "")
	if again.token != "" {
		t.Fatal("a second start generated another administrator token")
	}
	if again.srv.CAFingerprint() != e.srv.CAFingerprint() {
		t.Fatal("the certificate authority changed between two starts")
	}

	// Clusters.
	if _, err := e.clusters.CreateCluster(ctx, connect.NewRequest(&v1.CreateClusterRequest{Name: "Prod EU"})); code(err) != connect.CodeInvalidArgument {
		t.Fatalf("invalid name: %v", err)
	}
	if _, err := e.clusters.CreateCluster(ctx, connect.NewRequest(&v1.CreateClusterRequest{Name: "prod-eu", Labels: map[string]string{"env": "prod"}})); err != nil {
		t.Fatal(err)
	}
	if _, err := e.clusters.CreateCluster(ctx, connect.NewRequest(&v1.CreateClusterRequest{Name: "prod-eu"})); code(err) != connect.CodeAlreadyExists {
		t.Fatalf("duplicate: %v", err)
	}
	if _, err := e.clusters.CreateEnrollmentToken(ctx, connect.NewRequest(&v1.CreateEnrollmentTokenRequest{Cluster: "nope"})); code(err) != connect.CodeNotFound {
		t.Fatalf("token for an unknown cluster: %v", err)
	}

	// Enrolment.
	tok, err := e.clusters.CreateEnrollmentToken(ctx, connect.NewRequest(&v1.CreateEnrollmentTokenRequest{Cluster: "prod-eu"}))
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	id, err := agentlink.Join(ctx, dir, tok.Msg.Token, "node-1", "test", false)
	if err != nil {
		t.Fatalf("join: %v", err)
	}
	if id.ClusterName != "prod-eu" || id.AgentID == "" {
		t.Fatalf("identity = %+v", id)
	}
	if _, err := agentlink.Join(ctx, dir, tok.Msg.Token, "node-1", "test", false); !errors.Is(err, agentlink.ErrAlreadyEnrolled) {
		t.Fatalf("second join in the same directory: %v", err)
	}
	if _, err := agentlink.Join(ctx, t.TempDir(), tok.Msg.Token, "node-2", "test", false); err == nil || !strings.Contains(err.Error(), "not valid") {
		t.Fatalf("a token was used twice: %v", err)
	}

	got, err := e.clusters.GetCluster(ctx, connect.NewRequest(&v1.GetClusterRequest{Name: "prod-eu"}))
	if err != nil {
		t.Fatal(err)
	}
	if c := got.Msg.Cluster; len(c.Agents) != 1 || c.Agents[0].Id != id.AgentID || c.Agents[0].Hostname != "node-1" || c.Labels["env"] != "prod" {
		t.Fatalf("cluster = %+v", c)
	}

	// The stored certificate authenticates the agent to the gateway.
	cfg, err := agentlink.TLSConfig(dir, "127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	conn, err := tls.Dial("tcp", strings.TrimPrefix(e.gateway, "https://"), cfg)
	if err != nil {
		t.Fatalf("mutual TLS with the stored certificate: %v", err)
	}
	if len(conn.ConnectionState().PeerCertificates) == 0 {
		t.Fatal("no server certificate")
	}
	conn.Close()

	// Deleting the cluster removes its agents.
	if _, err := e.clusters.DeleteCluster(ctx, connect.NewRequest(&v1.DeleteClusterRequest{Name: "prod-eu"})); err != nil {
		t.Fatal(err)
	}
	list, err := e.clusters.ListClusters(ctx, connect.NewRequest(&v1.ListClustersRequest{}))
	if err != nil || len(list.Msg.Clusters) != 0 {
		t.Fatalf("after delete: %+v %v", list, err)
	}
}

func TestAuthentication(t *testing.T) {
	ctx := context.Background()
	fixed := strings.Repeat("a", 40)
	e := start(t, testDatabase(t), fixed)
	if _, err := e.clusters.ListClusters(ctx, connect.NewRequest(&v1.ListClustersRequest{})); err != nil {
		t.Fatalf("with the fixed token: %v", err)
	}
	for _, token := range []string{"", "cvna_wrong"} {
		c := *e
		c.clusters = caravanv1connect.NewClusterServiceClient(http.DefaultClient, apiURL(t, e), connect.WithInterceptors(bearer(token)))
		if _, err := c.clusters.ListClusters(ctx, connect.NewRequest(&v1.ListClustersRequest{})); code(err) != connect.CodeUnauthenticated {
			t.Errorf("token %q: %v", token, err)
		}
	}
}

// apiURL starts another API server on the same control plane.
func apiURL(t *testing.T, e *env) string {
	s := httptest.NewServer(e.srv.APIHandler())
	t.Cleanup(s.Close)
	return s.URL
}

// A token whose CA fingerprint does not match the gateway is refused before
// its secret is sent.
func TestJoinChecksTheCA(t *testing.T) {
	ctx := context.Background()
	e := start(t, testDatabase(t), "")
	if _, err := e.clusters.CreateCluster(ctx, connect.NewRequest(&v1.CreateClusterRequest{Name: "c1"})); err != nil {
		t.Fatal(err)
	}
	tok, _ := e.clusters.CreateEnrollmentToken(ctx, connect.NewRequest(&v1.CreateEnrollmentTokenRequest{Cluster: "c1"}))
	parsed, err := controlplane.ParseEnrollmentToken(tok.Msg.Token)
	if err != nil {
		t.Fatal(err)
	}
	parsed.CA = strings.Repeat("0", 64)
	if _, err := agentlink.Join(ctx, t.TempDir(), parsed.Encode(), "n", "test", false); err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatalf("join with a wrong CA: %v", err)
	}
	// The real token still works: the secret was never sent.
	if _, err := agentlink.Join(ctx, t.TempDir(), tok.Msg.Token, "n", "test", false); err != nil {
		t.Fatalf("join after the refused attempt: %v", err)
	}
}
