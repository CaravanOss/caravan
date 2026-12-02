// Package reconcile keeps Nomad in sync with Git.
//
// Each application is handled by its own goroutine, which serializes
// refreshes and syncs: two operations never run concurrently on the same
// application.
package reconcile

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"sync"
	"time"

	"github.com/Ward-Oss/ward/internal/config"
	"github.com/Ward-Oss/ward/internal/gitsrc"
	"github.com/Ward-Oss/ward/internal/health"
	"github.com/Ward-Oss/ward/internal/nomadx"
	"github.com/Ward-Oss/ward/internal/ownership"
	"github.com/Ward-Oss/ward/internal/render"
)

// Errors returned by the controller.
var (
	ErrNotFound     = errors.New("application not found")
	ErrBusy         = errors.New("an operation is already running for this application")
	ErrNoDeployment = errors.New("there is no deployment waiting for promotion")
)

// SourceFetcher resolves revisions and gives access to the files of a
// commit.
type SourceFetcher interface {
	Resolve(ctx context.Context, repo gitsrc.Repo, revision string) (gitsrc.Commit, error)
	Source(repo gitsrc.Repo, sha string) render.Source
}

type gitFetcher struct{ c *gitsrc.Client }

func (g gitFetcher) Resolve(ctx context.Context, repo gitsrc.Repo, rev string) (gitsrc.Commit, error) {
	return g.c.Resolve(ctx, repo, rev)
}

func (g gitFetcher) Source(repo gitsrc.Repo, sha string) render.Source { return g.c.At(repo, sha) }

// FromGit adapts a Git client to a SourceFetcher.
func FromGit(c *gitsrc.Client) SourceFetcher { return gitFetcher{c} }

// Options configures a Controller.
type Options struct {
	Config  *config.Config
	Git     SourceFetcher
	Cluster nomadx.Cluster
	History *HistoryStore
	Logger  *slog.Logger
	// PollInterval overrides the configured poll interval (tests).
	PollInterval time.Duration
	// WaitInterval is how often a sync checks health while waiting (tests).
	WaitInterval time.Duration
}

// Controller reconciles every application of the configuration.
type Controller struct {
	opts    Options
	owners  *ownership.Store
	log     *slog.Logger
	runners map[string]*runner
	order   []string

	ownersMu sync.Mutex
	owners_  map[string]string // resource key -> application
}

// setOwned records the resources owned by an application in the in-memory
// index used to detect conflicts between applications of this agent.
func (c *Controller) setOwned(app string, rec *ownership.Record) {
	c.ownersMu.Lock()
	defer c.ownersMu.Unlock()
	for k, owner := range c.owners_ {
		if owner == app {
			delete(c.owners_, k)
		}
	}
	for _, r := range rec.Resources {
		if _, taken := c.owners_[r.Key()]; !taken {
			c.owners_[r.Key()] = app
		}
	}
}

// ownerOf returns the application owning a resource, if it is not self.
func (c *Controller) ownerOf(key, self string) string {
	c.ownersMu.Lock()
	defer c.ownersMu.Unlock()
	if owner := c.owners_[key]; owner != self {
		return owner
	}
	return ""
}

// New creates a controller.
func New(opts Options) *Controller {
	if opts.Logger == nil {
		opts.Logger = slog.Default()
	}
	if opts.PollInterval == 0 {
		opts.PollInterval = opts.Config.Agent.PollInterval
	}
	if opts.WaitInterval == 0 {
		opts.WaitInterval = 2 * time.Second
	}
	c := &Controller{
		opts:    opts,
		owners:  ownership.NewStore(opts.Cluster, opts.Config.Agent.StateNamespace),
		log:     opts.Logger,
		runners: map[string]*runner{},
		owners_: map[string]string{},
	}
	for _, app := range opts.Config.Applications {
		r := newRunner(c, app)
		c.runners[app.Name] = r
		c.order = append(c.order, app.Name)
	}
	sort.Strings(c.order)
	return c
}

// Run starts reconciling and blocks until ctx is cancelled.
func (c *Controller) Run(ctx context.Context) {
	var wg sync.WaitGroup
	for i, name := range c.order {
		r := c.runners[name]
		// Spread the first refreshes so a large configuration does not hit
		// Git and Nomad all at once.
		delay := time.Duration(i) * 200 * time.Millisecond
		wg.Add(1)
		go func() {
			defer wg.Done()
			r.run(ctx, delay)
		}()
	}
	wg.Wait()
}

// List returns the status of every application.
func (c *Controller) List() []Application {
	out := make([]Application, 0, len(c.order))
	for _, name := range c.order {
		out = append(out, c.runners[name].snapshot())
	}
	return out
}

// Get returns the status of an application.
func (c *Controller) Get(name string) (Application, error) {
	r, ok := c.runners[name]
	if !ok {
		return Application{}, ErrNotFound
	}
	return r.snapshot(), nil
}

// History returns the past operations of an application, newest first.
func (c *Controller) History(name string) ([]Operation, error) {
	if _, ok := c.runners[name]; !ok {
		return nil, ErrNotFound
	}
	if c.opts.History == nil {
		return nil, nil
	}
	return c.opts.History.List(name), nil
}

// Refresh asks for an immediate comparison of Git and Nomad.
func (c *Controller) Refresh(name string) error {
	r, ok := c.runners[name]
	if !ok {
		return ErrNotFound
	}
	select {
	case r.refreshCh <- struct{}{}:
	default: // A refresh is already queued.
	}
	return nil
}

// RefreshAll refreshes every application, for example after a webhook.
func (c *Controller) RefreshAll() {
	for _, name := range c.order {
		_ = c.Refresh(name)
	}
}

// Sync queues a sync and returns the ID of the operation.
func (c *Controller) Sync(name string, req SyncRequest) (string, error) {
	r, ok := c.runners[name]
	if !ok {
		return "", ErrNotFound
	}
	id := newID()
	select {
	case r.syncCh <- syncJob{id: id, req: req}:
		return id, nil
	default:
		return "", ErrBusy
	}
}

// Promote promotes the canaries of a job's running deployment.
func (c *Controller) Promote(ctx context.Context, name, job string) error {
	r, ok := c.runners[name]
	if !ok {
		return ErrNotFound
	}
	app := r.snapshot()
	for _, res := range app.Resources {
		if res.Name != job {
			continue
		}
		if res.Deployment == nil || !res.Deployment.CanPromote {
			return ErrNoDeployment
		}
		if err := c.opts.Cluster.PromoteDeployment(ctx, res.Namespace, res.Deployment.ID); err != nil {
			return err
		}
		_ = c.Refresh(name)
		return nil
	}
	return fmt.Errorf("job %q is not part of application %q", job, name)
}

// ClusterInfo returns information about the connected Nomad cluster.
func (c *Controller) ClusterInfo(ctx context.Context) (nomadx.Info, error) {
	return c.opts.Cluster.Info(ctx)
}

func newID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

func repoFor(cfg *config.Config, url string) gitsrc.Repo {
	repo := gitsrc.Repo{URL: url}
	if r, ok := cfg.RepositoryFor(url); ok {
		repo.Auth = gitsrc.Auth{Username: r.Username, Password: r.Password, SSHKeyFile: r.SSHKeyFile}
	}
	return repo
}

func appHealth(resources []Resource) health.Report {
	if len(resources) == 0 {
		return health.Report{Status: health.Healthy, Message: "No resources."}
	}
	statuses := make([]health.Status, 0, len(resources))
	for _, r := range resources {
		if r.Hook != "" || r.Orphan {
			continue
		}
		statuses = append(statuses, r.Health.Status)
	}
	worst := health.Worst(statuses...)
	for _, r := range resources {
		if r.Hook == "" && !r.Orphan && r.Health.Status == worst {
			if worst == health.Healthy {
				return health.Report{Status: worst, Message: "All resources are healthy."}
			}
			return health.Report{Status: worst, Message: r.Name + ": " + r.Health.Message}
		}
	}
	return health.Report{Status: worst}
}
