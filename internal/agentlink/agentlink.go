// Package agentlink is the agent's side of its connection to the control
// plane ("caravan server"): enrolment now, the command stream next.
package agentlink

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"time"

	"connectrpc.com/connect"

	v1 "github.com/CaravanOss/caravan/gen/caravan/v1"
	"github.com/CaravanOss/caravan/gen/caravan/v1/caravanv1connect"
	"github.com/CaravanOss/caravan/internal/controlplane"
	"github.com/CaravanOss/caravan/internal/controlplane/pki"
)

// Files in <data dir>/controlplane.
const (
	dirName      = "controlplane"
	keyFile      = "agent.key"
	certFile     = "agent.crt"
	caFile       = "ca.crt"
	identityFile = "agent.json"
)

// Identity is what an enrolled agent knows about itself.
type Identity struct {
	Gateway     string    `json:"gateway"`
	AgentID     string    `json:"agentId"`
	ClusterID   string    `json:"clusterId"`
	ClusterName string    `json:"clusterName"`
	EnrolledAt  time.Time `json:"enrolledAt"`
}

// ErrAlreadyEnrolled is returned by Join when the data directory already
// holds an identity.
var ErrAlreadyEnrolled = errors.New("this agent is already enrolled")

// Join enrols the agent whose data is in dataDir with the token of
// "caravan cluster token".
func Join(ctx context.Context, dataDir, token, hostname, version string, force bool) (Identity, error) {
	t, err := controlplane.ParseEnrollmentToken(token)
	if err != nil {
		return Identity{}, err
	}
	dir := filepath.Join(dataDir, dirName)
	if existing, err := Load(dataDir); err == nil && !force {
		return existing, fmt.Errorf("%w with cluster %q (%s); use --force to enrol it again", ErrAlreadyEnrolled, existing.ClusterName, existing.Gateway)
	}
	keyPEM, csrPEM, err := pki.NewKeyAndCSR(hostname)
	if err != nil {
		return Identity{}, err
	}
	gw, err := url.Parse(t.Gateway)
	if err != nil {
		return Identity{}, err
	}
	client := caravanv1connect.NewAgentServiceClient(&http.Client{
		Timeout:   30 * time.Second,
		Transport: &http.Transport{TLSClientConfig: pinnedTLS(t.CA, gw.Hostname()), ForceAttemptHTTP2: true},
	}, t.Gateway)
	resp, err := client.Enroll(ctx, connect.NewRequest(&v1.EnrollRequest{Token: t.Secret, Csr: csrPEM, Hostname: hostname, Version: version}))
	if err != nil {
		var cerr *connect.Error
		if errors.As(err, &cerr) && cerr.Code() != connect.CodeUnavailable && cerr.Code() != connect.CodeUnknown {
			return Identity{}, errors.New(cerr.Message())
		}
		return Identity{}, fmt.Errorf("cannot reach the agent gateway at %s: %w", t.Gateway, err)
	}
	ca, err := pki.ParseCertificate(resp.Msg.CaCertificate)
	if err != nil || pki.Fingerprint(ca) != t.CA {
		return Identity{}, errors.New("the gateway returned a certificate authority that does not match the token")
	}
	id := Identity{
		Gateway: t.Gateway, AgentID: resp.Msg.AgentId, ClusterID: resp.Msg.ClusterId,
		ClusterName: resp.Msg.ClusterName, EnrolledAt: time.Now().UTC(),
	}
	raw, _ := json.MarshalIndent(id, "", "  ")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return Identity{}, err
	}
	for name, data := range map[string][]byte{keyFile: keyPEM, certFile: resp.Msg.Certificate, caFile: resp.Msg.CaCertificate, identityFile: raw} {
		if err := writeFile(filepath.Join(dir, name), data); err != nil {
			return Identity{}, err
		}
	}
	return id, nil
}

// Load reads the identity of an enrolled agent.
func Load(dataDir string) (Identity, error) {
	var id Identity
	raw, err := os.ReadFile(filepath.Join(dataDir, dirName, identityFile))
	if err != nil {
		return id, err
	}
	return id, json.Unmarshal(raw, &id)
}

// TLSConfig returns the configuration an enrolled agent uses to reach the
// gateway: its client certificate, and only Caravan's CA as a root.
func TLSConfig(dataDir string, serverName string) (*tls.Config, error) {
	dir := filepath.Join(dataDir, dirName)
	cert, err := tls.LoadX509KeyPair(filepath.Join(dir, certFile), filepath.Join(dir, keyFile))
	if err != nil {
		return nil, fmt.Errorf("reading the agent certificate: %w", err)
	}
	caPEM, err := os.ReadFile(filepath.Join(dir, caFile))
	if err != nil {
		return nil, err
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(caPEM) {
		return nil, errors.New("the stored CA certificate is invalid")
	}
	return &tls.Config{Certificates: []tls.Certificate{cert}, RootCAs: pool, ServerName: serverName, MinVersion: tls.VersionTLS13}, nil
}

// pinnedTLS trusts the gateway only if its chain contains the certificate
// authority with the given fingerprint, and its certificate, signed by that
// authority, is valid for host.
func pinnedTLS(fingerprint, host string) *tls.Config {
	return &tls.Config{
		MinVersion: tls.VersionTLS13,
		// The chain is checked below, against the pinned CA instead of the
		// system roots.
		InsecureSkipVerify: true, //nolint:gosec
		VerifyConnection: func(cs tls.ConnectionState) error {
			if len(cs.PeerCertificates) == 0 {
				return errors.New("the gateway sent no certificate")
			}
			var ca *x509.Certificate
			for _, c := range cs.PeerCertificates {
				if pki.Fingerprint(c) == fingerprint {
					ca = c
				}
			}
			if ca == nil {
				return errors.New("the gateway's certificate authority does not match the token: check the gateway address, or create a new token")
			}
			roots := x509.NewCertPool()
			roots.AddCert(ca)
			_, err := cs.PeerCertificates[0].Verify(x509.VerifyOptions{Roots: roots, DNSName: host})
			return err
		},
	}
}

func writeFile(path string, data []byte) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
