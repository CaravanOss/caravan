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
	"reflect"
	"sort"
	"sync"
	"time"

	"github.com/CaravanOss/caravan/internal/config"
	"github.com/CaravanOss/caravan/internal/gitsrc"
	"github.com/CaravanOss/caravan/internal/health"
	"github.com/CaravanOss/caravan/internal/nomadx"
	"github.com/CaravanOss/caravan/internal/ownership"
	"github.com/CaravanOss/caravan/internal/render"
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
	// Events receives notable events (end of a sync, health changes). It
	// must not block.
	Events func(Event)
	// PollInterval overrides the configured poll interval (tests).
	PollInterval time.Duration
	// WaitInterval is how often a sync checks health while waiting (tests).
	WaitInterval time.Duration
}

// Controller reconciles every application of the configuration.
//
// Applications can be added, changed and removed while it runs (Update).
// Changing the cluster requires a new controller.
type Controller struct {
	opts   Options
	owners *ownership.Store
	log    *slog.Logger

	mu      sync.RWMutex
	cfg     *config.Config
	runners map[string]*runner
	order   []string
	ctx     context.Context // set by Run
	wg      sync.WaitGroup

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
	if opts.WaitInterval == 0 {
		opts.WaitInterval = 2 * time.Second
	}
	c := &Controller{
		opts:    opts,
		cfg:     opts.Config,
		owners:  ownership.NewStore(opts.Cluster, opts.Config.Agent.StateNamespace),
		log:     opts.Logger,
		runners: map[string]*runner{},
		owners_: map[string]string{},
	}
	for _, app := range opts.Config.Applications {
		c.runners[app.Name] = newRunner(c, app)
	}
	c.sortLocked()
	return c
}

func (c *Controller) sortLocked() {
	c.order = c.order[:0]
	for name := range c.runners {
		c.order = append(c.order, name)
	}
	sort.Strings(c.order)
}

// config returns the current configuration.
func (c *Controller) config() *config.Config {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.cfg
}

func (c *Controller) pollInterval() time.Duration {
	if c.opts.PollInterval > 0 {
		return c.opts.PollInterval
	}
	return c.config().Agent.PollInterval
}

func (c *Controller) emit(e Event) {
	if c.opts.Events != nil {
		e.Time = time.Now().UTC()
		c.opts.Events(e)
	}
}

// Run starts reconciling and blocks until ctx is cancelled.
func (c *Controller) Run(ctx context.Context) {
	c.mu.Lock()
	c.ctx = ctx
	for i, name := range c.order {
		// Spread the first refreshes so a large configuration does not hit
		// Git and Nomad all at once.
		c.startLocked(c.runners[name], time.Duration(i)*200*time.Millisecond)
	}
	c.mu.Unlock()
	<-ctx.Done()
	c.wg.Wait()
}

func (c *Controller) startLocked(r *runner, delay time.Duration) {
	c.wg.Add(1)
	go func() {
		defer c.wg.Done()
		r.run(c.ctx, delay)
	}()
}

// Update applies a new configuration for the same cluster: new applications
// start, removed ones stop after their current operation, and changed ones
// are refreshed with their new settings.
func (c *Controller) Update(cfg *config.Config) {
	c.mu.Lock()
	defer c.mu.Unlock()
	prev := c.cfg
	c.cfg = cfg

	want := map[string]config.Application{}
	for _, a := range cfg.Applications {
		want[a.Name] = a
	}
	for name, r := range c.runners {
		if _, ok := want[name]; !ok {
			close(r.stop)
			delete(c.runners, name)
			c.ownersMu.Lock()
			for k, owner := range c.owners_ {
				if owner == name {
					delete(c.owners_, k)
				}
			}
			c.ownersMu.Unlock()
		}
	}
	for _, a := range cfg.Applications {
		r, ok := c.runners[a.Name]
		if !ok {
			r = newRunner(c, a)
			c.runners[a.Name] = r
			if c.ctx != nil {
				c.startLocked(r, 0)
			}
			continue
		}
		oldRepo, _ := prev.RepositoryFor(a.Source.Repo)
		newRepo, _ := cfg.RepositoryFor(a.Source.Repo)
		if !reflect.DeepEqual(r.configured(), a) || !reflect.DeepEqual(oldRepo, newRepo) {
			r.reconfigure(a)
		}
	}
	c.sortLocked()
}

func (c *Controller) runner(name string) (*runner, bool) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	r, ok := c.runners[name]
	return r, ok
}

// List returns the status of every application.
func (c *Controller) List() []Application {
	c.mu.RLock()
	runners := make([]*runner, 0, len(c.order))
	for _, name := range c.order {
		runners = append(runners, c.runners[name])
	}
	c.mu.RUnlock()
	out := make([]Application, 0, len(runners))
	for _, r := range runners {
		out = append(out, r.snapshot())
	}
	return out
}

// Running returns the applications with an operation in progress.
func (c *Controller) Running() []string {
	var out []string
	for _, a := range c.List() {
		if a.Operation != nil && a.Operation.Phase == Running {
			out = append(out, a.Name)
		}
	}
	return out
}

// Get returns the status of an application.
func (c *Controller) Get(name string) (Application, error) {
	r, ok := c.runner(name)
	if !ok {
		return Application{}, ErrNotFound
	}
	return r.snapshot(), nil
}

// History returns the past operations of an application, newest first.
func (c *Controller) History(name string) ([]Operation, error) {
	if _, ok := c.runner(name); !ok {
		return nil, ErrNotFound
	}
	if c.opts.History == nil {
		return nil, nil
	}
	return c.opts.History.List(name), nil
}

// Refresh asks for an immediate comparison of Git and Nomad.
func (c *Controller) Refresh(name string) error {
	r, ok := c.runner(name)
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
	c.mu.RLock()
	names := append([]string{}, c.order...)
	c.mu.RUnlock()
	for _, name := range names {
		_ = c.Refresh(name)
	}
}

// Sync queues a sync and returns the ID of the operation.
func (c *Controller) Sync(name string, req SyncRequest) (string, error) {
	r, ok := c.runner(name)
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
	r, ok := c.runner(name)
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

// Release forgets the jobs of an application that is being deleted, so
// another application can manage them. With stopJobs, the jobs are stopped
// in Nomad first.
func (c *Controller) Release(ctx context.Context, name string, stopJobs bool) error {
	rec, err := c.owners.Load(ctx, name)
	if err != nil {
		return err
	}
	if stopJobs {
		for _, res := range rec.Resources {
			if err := c.opts.Cluster.Deregister(ctx, res.Namespace, res.ID, false); err != nil && !errors.Is(err, nomadx.ErrNotFound) {
				return fmt.Errorf("stopping job %q: %w", res.ID, err)
			}
		}
	}
	return c.owners.Delete(ctx, name)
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
	if cfg == nil {
		return gitsrc.Repo{URL: url}
	}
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
