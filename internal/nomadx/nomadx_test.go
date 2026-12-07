package nomadx

import (
	"context"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CaravanOss/caravan/internal/config"
)

// The certificate of httptest is valid for example.com and 127.0.0.1, not
// for localhost: like a Nomad certificate reached by an unlisted address.
func TestTLSServerName(t *testing.T) {
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`"127.0.0.1:4647"`))
	}))
	defer srv.Close()
	ca := filepath.Join(t.TempDir(), "ca.pem")
	pemCert := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	if err := os.WriteFile(ca, pemCert, 0o600); err != nil {
		t.Fatal(err)
	}
	addr := strings.Replace(srv.URL, "127.0.0.1", "localhost", 1)

	c, err := New(config.Cluster{Address: addr, CACert: ca})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Info(context.Background()); err == nil || !strings.Contains(err.Error(), "certificate is valid for") {
		t.Fatalf("without a server name: got %v, want a certificate name error", err)
	}

	c, err = New(config.Cluster{Address: addr, CACert: ca, TLSServerName: "example.com"})
	if err != nil {
		t.Fatal(err)
	}
	info, err := c.Info(context.Background())
	if err != nil {
		t.Fatalf("with the server name: %v", err)
	}
	if info.Leader != "127.0.0.1:4647" {
		t.Fatalf("leader = %q", info.Leader)
	}
}
