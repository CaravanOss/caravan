package pki

import (
	"crypto/tls"
	"crypto/x509"
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

func TestAgentCertificate(t *testing.T) {
	ca, keyPEM, err := NewCA("default")
	if err != nil {
		t.Fatal(err)
	}
	// The CA survives a round trip through its PEM encoding.
	ca, err = LoadCA(ca.CertPEM, keyPEM)
	if err != nil {
		t.Fatal(err)
	}
	_, csr, err := NewKeyAndCSR("node-1")
	if err != nil {
		t.Fatal(err)
	}
	id := AgentIdentity{Org: "o1", Cluster: "c1", Agent: "a1"}
	_, cert, err := ca.SignAgent(csr, id, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := cert.Verify(x509.VerifyOptions{Roots: ca.Pool(), KeyUsages: []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}); err != nil {
		t.Fatalf("the agent certificate does not verify: %v", err)
	}
	got, err := IdentityFrom(cert)
	if err != nil || got != id {
		t.Fatalf("identity = %+v, %v", got, err)
	}
	if _, _, err := ca.SignAgent([]byte("nope"), id, time.Hour); err == nil {
		t.Error("an invalid request was signed")
	}
}

// An agent pinned to the CA reaches the gateway; a client trusting another
// CA does not.
func TestServerCertificate(t *testing.T) {
	ca, _, _ := NewCA("default")
	cert, err := ca.ServerCertificate([]string{"127.0.0.1", "caravan.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{Certificates: []tls.Certificate{cert}})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		for {
			c, err := ln.Accept()
			if err != nil {
				return
			}
			_, _ = io.WriteString(c, "ok")
			c.Close()
		}
	}()
	dial := func(roots *x509.CertPool) error {
		c, err := tls.DialWithDialer(&net.Dialer{Timeout: time.Second}, "tcp", ln.Addr().String(), &tls.Config{RootCAs: roots})
		if err == nil {
			_, err = io.ReadAll(c)
			c.Close()
		}
		return err
	}
	if err := dial(ca.Pool()); err != nil {
		t.Fatalf("pinned CA: %v", err)
	}
	other, _, _ := NewCA("other")
	if err := dial(other.Pool()); err == nil {
		t.Fatal("a certificate from another CA was accepted")
	}
}

func TestBox(t *testing.T) {
	if _, err := NewBox("short"); err == nil {
		t.Fatal("a short key was accepted")
	}
	key := strings.Repeat("k", 32)
	b, _ := NewBox(key)
	sealed := b.Seal([]byte("secret"))
	if strings.Contains(sealed, "secret") {
		t.Fatal("not encrypted")
	}
	if plain, err := b.Open(sealed); err != nil || string(plain) != "secret" {
		t.Fatalf("open: %q %v", plain, err)
	}
	other, _ := NewBox(strings.Repeat("x", 32))
	if _, err := other.Open(sealed); err == nil {
		t.Fatal("opened with another key")
	}
}
