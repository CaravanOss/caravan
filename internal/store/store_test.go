package store

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CaravanOss/caravan/internal/config"
)

func TestSecretsAreEncrypted(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	ok := func(*config.Document) error { return nil }
	err = s.Update(func(d *config.Document) error {
		d.Cluster.Address = "http://nomad:4646"
		d.Cluster.Token = "nomad-secret"
		d.Repositories = []config.RepositoryDoc{{Name: "r", URL: "https://x/y.git", Password: "git-secret"}}
		return nil
	}, ok)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, configFile))
	if strings.Contains(string(raw), "secret") || !strings.Contains(string(raw), "http://nomad:4646") {
		t.Fatalf("secrets are not encrypted:\n%s", raw)
	}
	if info, _ := os.Stat(filepath.Join(dir, configFile)); info.Mode().Perm() != 0o600 {
		t.Errorf("config mode = %v", info.Mode().Perm())
	}

	again, err := Open(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if d := again.Document(); d.Cluster.Token != "nomad-secret" || d.Repositories[0].Password != "git-secret" {
		t.Errorf("secrets not restored: %+v", d)
	}
	if _, err := Open(dir, "another key"); err == nil {
		t.Error("expected an error with a different key")
	}

	// A rejected update changes nothing.
	err = again.Update(func(d *config.Document) error { d.Cluster.Address = "bad"; return nil },
		func(*config.Document) error { return errors.New("invalid") })
	if err == nil || again.Document().Cluster.Address != "http://nomad:4646" {
		t.Error("rejected update was applied")
	}
}

func TestTokens(t *testing.T) {
	dir := t.TempDir()
	tk, err := OpenTokens(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if !tk.Empty() || tk.Check("") {
		t.Fatal("new store should have no token")
	}
	tok, err := tk.Rotate()
	if err != nil {
		t.Fatal(err)
	}
	reopened, _ := OpenTokens(dir, "")
	if !reopened.Check(tok) || reopened.Check(tok+"x") {
		t.Error("token check failed after reopening")
	}
	fixed, _ := OpenTokens(dir, "from-env")
	if !fixed.Check("from-env") || fixed.Check(tok) {
		t.Error("fixed token not enforced")
	}
	if _, err := fixed.Rotate(); err == nil {
		t.Error("fixed token must not rotate")
	}
}
