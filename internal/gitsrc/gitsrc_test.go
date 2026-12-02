package gitsrc

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func run(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(),
		"GIT_AUTHOR_NAME=Test", "GIT_AUTHOR_EMAIL=test@example.com",
		"GIT_COMMITTER_NAME=Test", "GIT_COMMITTER_EMAIL=test@example.com",
		"GIT_CONFIG_GLOBAL=/dev/null",
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestResolveAndRead(t *testing.T) {
	remote := t.TempDir()
	run(t, remote, "init", "-q", "-b", "main")
	if err := os.MkdirAll(filepath.Join(remote, "apps", "web", "envs"), 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(p, content string) {
		if err := os.WriteFile(filepath.Join(remote, p), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("apps/web/web.nomad.hcl", `job "web" {}`)
	write("apps/web/envs/prod.vars.hcl", "count = 3")
	run(t, remote, "add", "-A")
	run(t, remote, "commit", "-qm", "First commit")
	run(t, remote, "tag", "v1.0.0")
	first := run(t, remote, "rev-parse", "HEAD")

	write("apps/web/web.nomad.hcl", `job "web" { type = "service" }`)
	run(t, remote, "commit", "-qam", "Second commit")
	second := run(t, remote, "rev-parse", "HEAD")

	c, err := New(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	repo := Repo{URL: "file://" + remote}

	for rev, want := range map[string]string{"main": second, "HEAD": second, "v1.0.0": first, first: first} {
		commit, err := c.Resolve(ctx, repo, rev)
		if err != nil {
			t.Fatalf("Resolve(%s): %v", rev, err)
		}
		if commit.SHA != want {
			t.Errorf("Resolve(%s) = %s, want %s", rev, commit.SHA, want)
		}
	}
	commit, _ := c.Resolve(ctx, repo, "main")
	if commit.Message != "Second commit" || commit.Author != "Test" {
		t.Errorf("commit = %+v", commit)
	}

	snap := c.At(repo, first)
	files, err := snap.ListFiles(ctx, "apps/web")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 || files[0] != "apps/web/web.nomad.hcl" {
		t.Errorf("ListFiles = %v (subdirectories must not be listed)", files)
	}
	content, err := snap.ReadFile(ctx, "apps/web/web.nomad.hcl")
	if err != nil || string(content) != `job "web" {}` {
		t.Errorf("ReadFile = %q, %v", content, err)
	}
	if _, err := c.Resolve(ctx, repo, "does-not-exist"); err == nil {
		t.Error("an unknown revision must fail")
	}
}
