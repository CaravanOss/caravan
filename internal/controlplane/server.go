package controlplane

import (
	"context"
	"crypto/subtle"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"connectrpc.com/connect"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/CaravanOss/caravan/gen/caravan/v1/caravanv1connect"
	"github.com/CaravanOss/caravan/internal/controlplane/db"
	"github.com/CaravanOss/caravan/internal/controlplane/db/dbq"
	"github.com/CaravanOss/caravan/internal/controlplane/pki"
	"github.com/CaravanOss/caravan/internal/ui"
	"github.com/CaravanOss/caravan/internal/version"
)

// Options configures a control plane server.
type Options struct {
	// DatabaseURL is a PostgreSQL connection string.
	DatabaseURL string
	// SecretKey encrypts the secrets stored in the database. Every server
	// of an installation must use the same one.
	SecretKey string
	// AdminToken, when set, is the only administrator API token. Otherwise
	// one is generated on the first start.
	AdminToken string
	// GatewayURL is the address agents use to reach the agent gateway, for
	// example https://caravan.example.com:9443. It goes into enrollment
	// tokens, and its host name into the gateway's certificate.
	GatewayURL string
	Logger     *slog.Logger
}

// Server is the control plane.
type Server struct {
	opts Options
	log  *slog.Logger
	db   *db.DB
	org  pgtype.UUID
	ca   *pki.CA
	box  *pki.Box
	hub  *hub

	gatewayCert tls.Certificate
}

// New connects to the database, migrates it and loads the certificate
// authority, creating it on the first start. It returns the administrator
// token when it has just been generated, to be shown once.
func New(ctx context.Context, opts Options) (*Server, string, error) {
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	box, err := pki.NewBox(opts.SecretKey)
	if err != nil {
		return nil, "", fmt.Errorf("CARAVAN_SECRET_KEY: %w", err)
	}
	gw, err := url.Parse(opts.GatewayURL)
	if err != nil || gw.Scheme != "https" || gw.Hostname() == "" {
		return nil, "", fmt.Errorf("the gateway URL %q must look like https://caravan.example.com:9443", opts.GatewayURL)
	}
	d, err := db.Open(ctx, opts.DatabaseURL)
	if err != nil {
		return nil, "", err
	}
	s := &Server{opts: opts, log: opts.Logger, db: d}
	s.hub = newHub(s)
	org, err := d.DefaultOrganization(ctx)
	if err != nil {
		d.Close()
		return nil, "", err
	}
	s.org = org.ID
	s.box = box
	if s.ca, err = s.loadCA(ctx, box); err != nil {
		d.Close()
		return nil, "", err
	}
	if s.gatewayCert, err = s.ca.ServerCertificate([]string{gw.Hostname(), "localhost", "127.0.0.1"}); err != nil {
		d.Close()
		return nil, "", err
	}
	token, err := s.bootstrapAdminToken(ctx)
	if err != nil {
		d.Close()
		return nil, "", err
	}
	return s, token, nil
}

// Close releases the database connections.
func (s *Server) Close() { s.db.Close() }

func (s *Server) loadCA(ctx context.Context, box *pki.Box) (*pki.CA, error) {
	for range 2 {
		row, err := s.db.GetCertificateAuthority(ctx, s.org)
		if err == nil {
			key, err := box.Open(row.PrivateKey)
			if err != nil {
				return nil, err
			}
			return pki.LoadCA([]byte(row.Certificate), key)
		}
		if !db.IsNotFound(err) {
			return nil, err
		}
		ca, keyPEM, err := pki.NewCA("default")
		if err != nil {
			return nil, err
		}
		n, err := s.db.CreateCertificateAuthority(ctx, dbq.CreateCertificateAuthorityParams{
			OrgID: s.org, Certificate: string(ca.CertPEM), PrivateKey: box.Seal(keyPEM),
		})
		if err != nil {
			return nil, err
		}
		if n == 1 {
			s.log.Info("created Caravan's certificate authority", "fingerprint", ca.Fingerprint())
			return ca, nil
		}
		// Another server created it at the same time: load theirs.
	}
	return nil, errors.New("cannot create the certificate authority")
}

func (s *Server) bootstrapAdminToken(ctx context.Context) (string, error) {
	if s.opts.AdminToken != "" {
		if len(s.opts.AdminToken) < 32 {
			return "", errors.New("CARAVAN_ADMIN_TOKEN must be at least 32 characters; generate one with: openssl rand -hex 32")
		}
		return "", s.db.Tx(ctx, func(q *dbq.Queries) error {
			if err := q.DeleteAdminTokens(ctx, s.org); err != nil {
				return err
			}
			_, err := q.CreateAdminToken(ctx, dbq.CreateAdminTokenParams{OrgID: s.org, Name: "CARAVAN_ADMIN_TOKEN", TokenHash: hashSecret(s.opts.AdminToken)})
			return err
		})
	}
	n, err := s.db.CountAdminTokens(ctx, s.org)
	if err != nil || n > 0 {
		return "", err
	}
	return s.ResetAdminToken(ctx)
}

// ResetAdminToken replaces every administrator token with a new one.
func (s *Server) ResetAdminToken(ctx context.Context) (string, error) {
	token := "cvna_" + newSecret()
	err := s.db.Tx(ctx, func(q *dbq.Queries) error {
		if err := q.DeleteAdminTokens(ctx, s.org); err != nil {
			return err
		}
		_, err := q.CreateAdminToken(ctx, dbq.CreateAdminTokenParams{OrgID: s.org, Name: "generated", TokenHash: hashSecret(token)})
		return err
	})
	return token, err
}

// CAFingerprint returns the fingerprint of the certificate authority.
func (s *Server) CAFingerprint() string { return s.ca.Fingerprint() }

// APIHandler serves the public API, for the CLI, the web interface and
// automation, and the web interface itself. Every API call needs an
// administrator token.
func (s *Server) APIHandler() http.Handler {
	mux := http.NewServeMux()
	auth := connect.WithInterceptors(s.adminAuth())
	mux.Handle(caravanv1connect.NewClusterServiceHandler(&clusterService{s: s}, auth))
	mux.Handle(caravanv1connect.NewRepositoryServiceHandler(&repositoryService{s: s}, auth))
	mux.Handle(caravanv1connect.NewApplicationServiceHandler(&applicationService{s: s}, auth))
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		if err := s.db.Pool.Ping(r.Context()); err != nil {
			http.Error(w, "database unreachable", http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte("ok\n"))
	})
	// Tells the web interface it talks to a control plane, before sign-in.
	mux.HandleFunc("GET /api/v1/status", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"controlPlane": true, "version": version.Version, "commit": version.Commit})
	})
	// Unknown API paths are errors, not pages of the web interface.
	mux.Handle("/api/", http.NotFoundHandler())
	mux.Handle("/", ui.Handler())
	return securityHeaders(mux)
}

// securityHeaders protects the web interface, which holds an administrator
// token, as the agent's does.
func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; base-uri 'self'; form-action 'self'; frame-ancestors 'none'")
		next.ServeHTTP(w, r)
	})
}

// adminAuth checks the bearer token of API calls.
func (s *Server) adminAuth() connect.UnaryInterceptorFunc {
	return func(next connect.UnaryFunc) connect.UnaryFunc {
		return func(ctx context.Context, req connect.AnyRequest) (connect.AnyResponse, error) {
			token, ok := strings.CutPrefix(req.Header().Get("Authorization"), "Bearer ")
			if !ok || token == "" {
				return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("an API token is required (--token or CARAVAN_TOKEN)"))
			}
			org, err := s.db.UseAdminToken(ctx, hashSecret(token))
			if db.IsNotFound(err) {
				return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("the API token is not valid"))
			}
			if err != nil {
				return nil, internal(s.log, err)
			}
			if subtle.ConstantTimeCompare(org.Bytes[:], s.org.Bytes[:]) != 1 {
				return nil, connect.NewError(connect.CodePermissionDenied, errors.New("the API token belongs to another organization"))
			}
			return next(ctx, req)
		}
	}
}

// GatewayHandler serves the agent gateway.
func (s *Server) GatewayHandler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle(caravanv1connect.NewAgentServiceHandler(&agentService{s: s}))
	return withPeerIdentity(mux)
}

// GatewayTLS is the TLS configuration of the agent gateway. Client
// certificates are optional at the TLS level, because enrolment happens
// before the agent has one; each call checks what it needs.
func (s *Server) GatewayTLS() *tls.Config {
	return &tls.Config{
		Certificates: []tls.Certificate{s.gatewayCert},
		ClientAuth:   tls.VerifyClientCertIfGiven,
		ClientCAs:    s.ca.Pool(),
		MinVersion:   tls.VersionTLS13,
	}
}

// Start runs the background work of the server (the database
// notifications that carry agent commands) until ctx is cancelled.
func (s *Server) Start(ctx context.Context) {
	go s.hub.listen(ctx)
}

// Serve runs the API on api and the agent gateway on gateway until ctx is
// cancelled.
func (s *Server) Serve(ctx context.Context, api, gateway net.Listener) error {
	s.Start(ctx)
	apiSrv := &http.Server{Handler: s.APIHandler(), ReadHeaderTimeout: 10 * time.Second, Protocols: h1h2c()}
	gwSrv := &http.Server{Handler: s.GatewayHandler(), ReadHeaderTimeout: 10 * time.Second, TLSConfig: s.GatewayTLS()}
	errc := make(chan error, 2)
	go func() { errc <- apiSrv.Serve(api) }()
	go func() { errc <- gwSrv.ServeTLS(gateway, "", "") }()
	select {
	case <-ctx.Done():
	case err := <-errc:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = apiSrv.Shutdown(shutdown)
	_ = gwSrv.Shutdown(shutdown)
	return nil
}

// h1h2c accepts HTTP/1.1 and unencrypted HTTP/2, so gRPC clients work
// behind a TLS-terminating proxy.
func h1h2c() *http.Protocols {
	p := new(http.Protocols)
	p.SetHTTP1(true)
	p.SetUnencryptedHTTP2(true)
	return p
}

// internal logs an unexpected error and hides its details from the caller.
func internal(log *slog.Logger, err error) error {
	log.Error("request failed", "error", err)
	return connect.NewError(connect.CodeInternal, errors.New("internal error; see the server logs"))
}

// ResetAdminTokenAt replaces the administrator tokens stored in the
// database at url, for "caravan server token reset".
func ResetAdminTokenAt(ctx context.Context, url string, log *slog.Logger) (string, error) {
	d, err := db.Open(ctx, url)
	if err != nil {
		return "", err
	}
	defer d.Close()
	org, err := d.DefaultOrganization(ctx)
	if err != nil {
		return "", err
	}
	s := &Server{db: d, org: org.ID, log: log}
	return s.ResetAdminToken(ctx)
}
