// Package gitsrc fetches Git repositories and reads files at a given commit.
//
// It drives the git command line rather than a Go implementation of Git:
// the CLI supports every transport, authentication method and repository
// layout users rely on. Repositories are kept as bare mirrors in the data
// directory; files are read straight from the object store, so no working
// tree is ever checked out.
package gitsrc

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Auth holds the credentials used to reach a repository.
type Auth struct {
	Username   string
	Password   string
	SSHKeyFile string
}

// Repo identifies a remote repository.
type Repo struct {
	URL  string
	Auth Auth
}

// Commit describes a resolved revision.
type Commit struct {
	SHA     string    `json:"sha"`
	Author  string    `json:"author"`
	Message string    `json:"message"`
	Time    time.Time `json:"time"`
}

// Client manages local mirrors of remote repositories.
type Client struct {
	dir string

	mu    sync.Mutex
	locks map[string]*sync.Mutex
}

// New returns a client storing its mirrors under dir.
func New(dir string) (*Client, error) {
	if _, err := exec.LookPath("git"); err != nil {
		return nil, errors.New("the git command was not found in PATH")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("creating Git cache directory: %w", err)
	}
	return &Client{dir: dir, locks: map[string]*sync.Mutex{}}, nil
}

func (c *Client) mirrorDir(url string) string {
	sum := sha256.Sum256([]byte(url))
	return filepath.Join(c.dir, hex.EncodeToString(sum[:8])+".git")
}

func (c *Client) lock(url string) func() {
	c.mu.Lock()
	l, ok := c.locks[url]
	if !ok {
		l = &sync.Mutex{}
		c.locks[url] = l
	}
	c.mu.Unlock()
	l.Lock()
	return l.Unlock
}

// Resolve fetches the repository and resolves revision (a branch, a tag, a
// commit SHA or HEAD) to a commit.
func (c *Client) Resolve(ctx context.Context, repo Repo, revision string) (Commit, error) {
	unlock := c.lock(repo.URL)
	defer unlock()

	dir := c.mirrorDir(repo.URL)
	if _, err := os.Stat(dir); errors.Is(err, os.ErrNotExist) {
		if _, err := c.git(ctx, repo, "", "init", "--bare", "--quiet", dir); err != nil {
			return Commit{}, err
		}
		if _, err := c.git(ctx, repo, dir, "remote", "add", "origin", "--", repo.URL); err != nil {
			_ = os.RemoveAll(dir)
			return Commit{}, err
		}
	}
	if _, err := c.git(ctx, repo, dir, "fetch", "--prune", "--force", "--quiet", "origin",
		"+HEAD:refs/remotes/origin/HEAD",
		"+refs/heads/*:refs/heads/*",
		"+refs/tags/*:refs/tags/*"); err != nil {
		return Commit{}, fmt.Errorf("fetching %s: %w", repo.URL, err)
	}

	ref := revision
	if ref == "" || ref == "HEAD" {
		ref = "refs/remotes/origin/HEAD"
	}
	out, err := c.git(ctx, repo, dir, "rev-parse", "--verify", "--quiet", "--end-of-options", ref+"^{commit}")
	if err != nil {
		return Commit{}, fmt.Errorf("revision %q was not found in %s", revision, repo.URL)
	}
	sha := strings.TrimSpace(out)

	out, err = c.git(ctx, repo, dir, "log", "-1", "--format=%an%x00%cI%x00%s", sha)
	if err != nil {
		return Commit{}, err
	}
	parts := strings.SplitN(strings.TrimRight(out, "\n"), "\x00", 3)
	commit := Commit{SHA: sha}
	if len(parts) == 3 {
		commit.Author = parts[0]
		commit.Time, _ = time.Parse(time.RFC3339, parts[1])
		commit.Message = parts[2]
	}
	return commit, nil
}

// Snapshot gives read access to the files of one commit.
type Snapshot struct {
	client *Client
	repo   Repo
	sha    string
}

// At returns a snapshot of a commit previously returned by Resolve.
func (c *Client) At(repo Repo, sha string) *Snapshot {
	return &Snapshot{client: c, repo: repo, sha: sha}
}

// ListFiles returns the paths of the regular files directly inside dir
// (non-recursive). Use "." for the repository root.
func (s *Snapshot) ListFiles(ctx context.Context, dir string) ([]string, error) {
	args := []string{"ls-tree", "-z", "--full-name", s.sha}
	if dir != "." && dir != "" {
		args = append(args, "--", dir+"/")
	}
	out, err := s.client.git(ctx, s.repo, s.client.mirrorDir(s.repo.URL), args...)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, entry := range strings.Split(out, "\x00") {
		if entry == "" {
			continue
		}
		// Format: "<mode> SP <type> SP <object> TAB <path>"
		meta, name, ok := strings.Cut(entry, "\t")
		if !ok {
			continue
		}
		if f := strings.Fields(meta); len(f) == 3 && f[1] == "blob" {
			files = append(files, name)
		}
	}
	return files, nil
}

// ReadFile returns the content of a file at the snapshot's commit.
func (s *Snapshot) ReadFile(ctx context.Context, p string) ([]byte, error) {
	p = path.Clean(p)
	out, err := s.client.git(ctx, s.repo, s.client.mirrorDir(s.repo.URL), "cat-file", "blob", s.sha+":"+p)
	if err != nil {
		return nil, fmt.Errorf("file %s does not exist at commit %s", p, short(s.sha))
	}
	return []byte(out), nil
}

// git runs a git command. Credentials are passed through the environment so
// they never appear in the process list.
func (c *Client) git(ctx context.Context, repo Repo, dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Minute)
	defer cancel()

	if dir != "" {
		args = append([]string{"-C", dir}, args...)
	}
	cmd := exec.CommandContext(ctx, "git", args...)
	env := append(os.Environ(),
		"GIT_TERMINAL_PROMPT=0",
		"GIT_ASKPASS=",
		"SSH_ASKPASS=",
		"GIT_CONFIG_NOSYSTEM=1",
		"LC_ALL=C",
	)
	sshCmd := "ssh -o BatchMode=yes -o StrictHostKeyChecking=accept-new"
	if repo.Auth.SSHKeyFile != "" {
		sshCmd += " -o IdentitiesOnly=yes -i " + shellQuote(repo.Auth.SSHKeyFile)
	}
	env = append(env, "GIT_SSH_COMMAND="+sshCmd)
	if repo.Auth.Password != "" {
		user := repo.Auth.Username
		if user == "" {
			user = "git"
		}
		basic := base64.StdEncoding.EncodeToString([]byte(user + ":" + repo.Auth.Password))
		env = append(env,
			"GIT_CONFIG_COUNT=1",
			"GIT_CONFIG_KEY_0=http.extraHeader",
			"GIT_CONFIG_VALUE_0=Authorization: Basic "+basic,
		)
	}
	cmd.Env = env

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = err.Error()
		}
		return "", fmt.Errorf("git %s: %s", args[firstCmdArg(args)], msg)
	}
	return stdout.String(), nil
}

func firstCmdArg(args []string) int {
	if len(args) > 2 && args[0] == "-C" {
		return 2
	}
	return 0
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func short(sha string) string {
	if len(sha) > 8 {
		return sha[:8]
	}
	return sha
}
