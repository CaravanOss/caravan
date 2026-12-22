// Package agent runs Caravan: the reconciliation controller, the notifier and
// the configuration they share.
//
// The configuration comes either from a file (read-only while the agent
// runs) or from the web interface, in which case it is kept in the data
// directory and every change applies at once.
package agent

import (
	"context"
	"crypto/subtle"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/CaravanOss/caravan/internal/config"
	"github.com/CaravanOss/caravan/internal/gitsrc"
	"github.com/CaravanOss/caravan/internal/metrics"
	"github.com/CaravanOss/caravan/internal/nomadx"
	"github.com/CaravanOss/caravan/internal/notify"
	"github.com/CaravanOss/caravan/internal/reconcile"
	"github.com/CaravanOss/caravan/internal/store"
)

// Configuration modes.
const (
	ModeFile = "file"
	ModeUI   = "ui"
)

// Errors returned when the configuration cannot change.
var (
	ErrReadOnly = errors.New("read-only configuration")
	ErrBusy     = errors.New("an operation is running")
	ErrNotFound = errors.New("not found")
	ErrExists   = errors.New("already exists")
)

// ValidationError is an invalid configuration change.
type ValidationError struct{ Err error }

func (e *ValidationError) Error() string { return e.Err.Error() }
func (e *ValidationError) Unwrap() error { return e.Err }

// Agent is a running Caravan agent.
type Agent struct {
	log      *slog.Logger
	mode     string
	path     string // configuration file, in file mode
	proc     config.Process
	store    *store.Store  // UI mode
	tokens   *store.Tokens // UI mode
	git      *gitsrc.Client
	history  *reconcile.HistoryStore
	notifier *notify.Notifier

	applyMu sync.Mutex // serializes configuration changes

	mu     sync.RWMutex
	cfg    *config.Config
	remote *remoteConfig // set when a control plane manages the applications
	ctrl   *reconcile.Controller
	ctx    context.Context
	cancel context.CancelFunc
	done   chan struct{}
}

// Options configures an agent.
type Options struct {
	// ConfigFile, when set, selects file mode.
	ConfigFile string
	// Listen and DataDir override the file settings when set; in UI mode
	// they are the only source.
	Listen  string
	DataDir string
	// APIToken (CARAVAN_API_TOKEN) fixes the API token in UI mode.
	APIToken string
	// SecretKey (CARAVAN_SECRET_KEY) encrypts secrets in UI mode.
	SecretKey string
	Logger    *slog.Logger
}

// New loads the configuration and prepares the agent.
func New(opts Options) (*Agent, error) {
	a := &Agent{log: opts.Logger, notifier: notify.New(opts.Logger)}
	if opts.ConfigFile != "" {
		cfg, err := config.LoadFile(opts.ConfigFile)
		if err != nil {
			return nil, err
		}
		if opts.Listen != "" {
			cfg.Agent.Listen = opts.Listen
		}
		if opts.DataDir != "" {
			cfg.Agent.DataDir = opts.DataDir
		}
		a.mode, a.path, a.cfg = ModeFile, opts.ConfigFile, cfg
	} else {
		a.mode = ModeUI
		a.proc = config.Process{Listen: opts.Listen, DataDir: opts.DataDir}
		if a.proc.Listen == "" {
			a.proc.Listen = config.DefaultListen
		}
		if a.proc.DataDir == "" {
			a.proc.DataDir = config.DefaultDataDir
		}
		st, err := store.Open(a.proc.DataDir, opts.SecretKey)
		if err != nil {
			return nil, err
		}
		tokens, err := store.OpenTokens(a.proc.DataDir, opts.APIToken)
		if err != nil {
			return nil, err
		}
		a.store, a.tokens = st, tokens
		doc := st.Document()
		cfg, err := config.FromDocument(&doc, a.proc, a.secretsDir())
		if err != nil {
			return nil, fmt.Errorf("the saved configuration is invalid: %w", err)
		}
		a.cfg = cfg
	}

	dataDir := a.cfg.Agent.DataDir
	var err error
	if a.git, err = gitsrc.New(filepath.Join(dataDir, "repos")); err != nil {
		return nil, err
	}
	if a.history, err = reconcile.NewHistoryStore(filepath.Join(dataDir, "history")); err != nil {
		return nil, err
	}
	a.notifier.Configure(a.cfg)
	return a, nil
}

func (a *Agent) secretsDir() string { return filepath.Join(a.proc.DataDir, "secrets") }

// Mode returns ModeFile or ModeUI.
func (a *Agent) Mode() string { return a.mode }

// ConfigFile returns the configuration file in file mode.
func (a *Agent) ConfigFile() string { return a.path }

// Config returns the current configuration.
func (a *Agent) Config() *config.Config {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.cfg
}

// Controller returns the current controller.
func (a *Agent) Controller() *reconcile.Controller {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return a.ctrl
}

// FirstToken creates the API token on the first start in UI mode. It returns
// an empty string when a token already exists.
func (a *Agent) FirstToken() (string, error) {
	if a.tokens == nil || !a.tokens.Empty() {
		return "", nil
	}
	return a.tokens.Rotate()
}

// Run starts reconciling and blocks until ctx is cancelled.
func (a *Agent) Run(ctx context.Context) {
	a.mu.Lock()
	a.ctx = ctx
	err := a.startLocked(a.cfg)
	a.mu.Unlock()
	if err != nil {
		a.log.Error("cannot start", "error", err)
	}
	go a.notifier.Run(ctx)
	<-ctx.Done()
	a.mu.RLock()
	done := a.done
	a.mu.RUnlock()
	if done != nil {
		<-done
	}
}

// Configured reports whether Caravan knows which Nomad cluster to manage. A new
// agent configured in the web interface waits for an address instead of
// trying the default one.
func (a *Agent) Configured() bool {
	return a.mode == ModeFile || a.Config().Cluster.Address != "" || os.Getenv("NOMAD_ADDR") != ""
}

func (a *Agent) startLocked(cfg *config.Config) error {
	if a.mode == ModeUI && cfg.Cluster.Address == "" && os.Getenv("NOMAD_ADDR") == "" {
		a.log.Info("waiting for the Nomad address: set it in the web interface")
		return nil
	}
	cluster, err := nomadx.New(cfg.Cluster)
	if err != nil {
		return err
	}
	ctrl := reconcile.New(reconcile.Options{
		Config:  cfg,
		Git:     reconcile.FromGit(a.git),
		Cluster: cluster,
		History: a.history,
		Logger:  a.log,
		Events:  a.notifier.Handle,
	})
	cctx, cancel := context.WithCancel(a.ctx)
	done := make(chan struct{})
	go func() {
		ctrl.Run(cctx)
		close(done)
	}()
	a.ctrl, a.cancel, a.done = ctrl, cancel, done
	return nil
}

// apply validates a new configuration and puts it to work. The applications
// and repositories of a control plane replace the local ones.
func (a *Agent) apply(cfg *config.Config) error {
	if r := a.remoteConfig(); r != nil {
		var err error
		if cfg, err = a.withRemote(cfg, r); err != nil {
			return err
		}
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	old := a.cfg
	restart := !reflect.DeepEqual(old.Cluster, cfg.Cluster) || old.Agent.StateNamespace != cfg.Agent.StateNamespace
	if restart && a.ctrl != nil {
		if running := a.ctrl.Running(); len(running) > 0 {
			return fmt.Errorf("%w: wait for the sync of %s to finish before changing the cluster", ErrBusy, strings.Join(running, ", "))
		}
	}
	a.cfg = cfg
	a.notifier.Configure(cfg)
	if a.ctx == nil {
		return nil // Not running yet.
	}
	if a.ctrl == nil {
		return a.startLocked(cfg)
	}
	if !restart {
		a.ctrl.Update(cfg)
		return nil
	}
	a.cancel()
	<-a.done
	a.ctrl, a.cancel, a.done = nil, nil, nil
	a.log.Info("Nomad connection changed; restarting the controller", "address", cfg.Cluster.Address)
	return a.startLocked(cfg)
}

// update changes the configuration in UI mode: fn edits a copy of the
// document; the result is validated, saved and applied.
func (a *Agent) update(fn func(doc *config.Document) error) error {
	if a.mode != ModeUI {
		return ErrReadOnly
	}
	a.applyMu.Lock()
	defer a.applyMu.Unlock()
	var next *config.Config
	err := a.store.Update(fn, func(doc *config.Document) error {
		cfg, err := config.FromDocument(doc, a.proc, a.secretsDir())
		if err != nil {
			return &ValidationError{err}
		}
		next = cfg
		// Refuse a cluster change during a sync before anything is saved.
		a.mu.RLock()
		defer a.mu.RUnlock()
		if a.ctrl != nil && !reflect.DeepEqual(a.cfg.Cluster, cfg.Cluster) {
			if running := a.ctrl.Running(); len(running) > 0 {
				return fmt.Errorf("%w: wait for the sync of %s to finish before changing the cluster", ErrBusy, strings.Join(running, ", "))
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	return a.apply(next)
}

// View is the configuration as shown in the web interface.
type View struct {
	Mode string `json:"mode"`
	// Managed is true when the applications and repositories come from a
	// control plane, and cannot change here.
	Managed    bool             `json:"managed"`
	File       string           `json:"file,omitempty"`
	TokenFixed bool             `json:"tokenFixed"`
	Events     []string         `json:"events"`
	Document   *config.Document `json:"document"`
}

// View returns the configuration without its secrets.
func (a *Agent) View() View {
	v := View{Mode: a.mode, Managed: a.Managed(), File: a.path, Events: config.Events}
	if a.mode == ModeUI {
		doc := a.store.Document()
		if v.Managed {
			// The store only holds the local settings.
			remote := config.ToDocument(a.Config())
			doc.Repositories, doc.Applications = remote.Repositories, remote.Applications
		}
		doc.Redact()
		v.Document = &doc
		v.TokenFixed = a.tokens.Fixed()
	} else {
		v.Document = config.ToDocument(a.Config())
	}
	normalize(v.Document)
	return v
}

// normalize replaces nil slices by empty ones for JSON clients.
func normalize(d *config.Document) {
	if d.Repositories == nil {
		d.Repositories = []config.RepositoryDoc{}
	}
	if d.Applications == nil {
		d.Applications = []config.ApplicationDoc{}
	}
	if d.Notifications == nil {
		d.Notifications = []config.NotificationDoc{}
	}
	for i := range d.Applications {
		ap := &d.Applications[i]
		if ap.Include == nil {
			ap.Include = []string{}
		}
		if ap.VarFiles == nil {
			ap.VarFiles = []string{}
		}
		if ap.Vars == nil {
			ap.Vars = map[string]string{}
		}
		if ap.IgnoreDifferences == nil {
			ap.IgnoreDifferences = []config.IgnoreDoc{}
		}
	}
	for i := range d.Notifications {
		if d.Notifications[i].Applications == nil {
			d.Notifications[i].Applications = []string{}
		}
		if d.Notifications[i].Events == nil {
			d.Notifications[i].Events = []string{}
		}
	}
}

// keep restores a secret sent back as the placeholder.
func keep(next *string, prev string) {
	if *next == config.SecretPlaceholder {
		*next = prev
	}
}

// SetCluster changes the Nomad connection.
func (a *Agent) SetCluster(c config.ClusterDoc) error {
	return a.update(func(doc *config.Document) error {
		keep(&c.Token, doc.Cluster.Token)
		doc.Cluster = c
		return nil
	})
}

// SetSettings changes the agent settings.
func (a *Agent) SetSettings(s config.SettingsDoc) error {
	return a.update(func(doc *config.Document) error {
		keep(&s.WebhookSecret, doc.Settings.WebhookSecret)
		keep(&s.MetricsToken, doc.Settings.MetricsToken)
		doc.Settings = s
		return nil
	})
}

// PutRepository creates (name == "") or replaces the repository called name.
func (a *Agent) PutRepository(name string, r config.RepositoryDoc) error {
	if err := a.unmanaged(); err != nil {
		return err
	}
	return a.update(func(doc *config.Document) error {
		i := indexOf(len(doc.Repositories), func(i int) bool { return doc.Repositories[i].Name == name })
		if name != "" && i < 0 {
			return ErrNotFound
		}
		if j := indexOf(len(doc.Repositories), func(j int) bool { return doc.Repositories[j].Name == r.Name }); j >= 0 && j != i {
			return fmt.Errorf("%w: a repository is already called %q", ErrExists, r.Name)
		}
		if i < 0 {
			doc.Repositories = append(doc.Repositories, r)
			return nil
		}
		prev := doc.Repositories[i]
		keep(&r.Password, prev.Password)
		keep(&r.SSHKey, prev.SSHKey)
		if r.CommitStatus != nil {
			prevTok := ""
			if prev.CommitStatus != nil {
				prevTok = prev.CommitStatus.Token
			}
			keep(&r.CommitStatus.Token, prevTok)
		}
		doc.Repositories[i] = r
		return nil
	})
}

// DeleteRepository removes a repository's credentials.
func (a *Agent) DeleteRepository(name string) error {
	if err := a.unmanaged(); err != nil {
		return err
	}
	return a.update(func(doc *config.Document) error {
		i := indexOf(len(doc.Repositories), func(i int) bool { return doc.Repositories[i].Name == name })
		if i < 0 {
			return ErrNotFound
		}
		doc.Repositories = append(doc.Repositories[:i], doc.Repositories[i+1:]...)
		return nil
	})
}

// PutApplication creates (name == "") or replaces an application. An
// application cannot be renamed: its name identifies the jobs it owns.
func (a *Agent) PutApplication(name string, app config.ApplicationDoc) error {
	if err := a.unmanaged(); err != nil {
		return err
	}
	return a.update(func(doc *config.Document) error {
		if name != "" && app.Name != name {
			return &ValidationError{errors.New("an application cannot be renamed; create a new one instead")}
		}
		if app.Name == "new" {
			return &ValidationError{errors.New(`"new" is reserved; choose another name`)}
		}
		i := indexOf(len(doc.Applications), func(i int) bool { return doc.Applications[i].Name == app.Name })
		switch {
		case name == "" && i >= 0:
			return fmt.Errorf("%w: an application is already called %q", ErrExists, app.Name)
		case name != "" && i < 0:
			return ErrNotFound
		case i < 0:
			doc.Applications = append(doc.Applications, app)
		default:
			doc.Applications[i] = app
		}
		sort.Slice(doc.Applications, func(i, j int) bool { return doc.Applications[i].Name < doc.Applications[j].Name })
		return nil
	})
}

// DeleteApplication removes an application. Its jobs keep running unless
// stopJobs is set; either way, they are no longer owned by Caravan.
func (a *Agent) DeleteApplication(ctx context.Context, name string, stopJobs bool) error {
	if err := a.unmanaged(); err != nil {
		return err
	}
	ctrl := a.Controller()
	if ctrl != nil {
		app, err := ctrl.Get(name)
		if err == nil && app.Operation != nil && app.Operation.Phase == reconcile.Running {
			return fmt.Errorf("%w: wait for the sync of %s to finish", ErrBusy, name)
		}
	}
	err := a.update(func(doc *config.Document) error {
		i := indexOf(len(doc.Applications), func(i int) bool { return doc.Applications[i].Name == name })
		if i < 0 {
			return ErrNotFound
		}
		doc.Applications = append(doc.Applications[:i], doc.Applications[i+1:]...)
		return nil
	})
	if err != nil || ctrl == nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	if err := ctrl.Release(ctx, name, stopJobs); err != nil {
		return fmt.Errorf("the application was deleted, but Caravan could not release its jobs: %w", err)
	}
	return nil
}

// PutNotification creates (name == "") or replaces a notification.
func (a *Agent) PutNotification(name string, n config.NotificationDoc) error {
	return a.update(func(doc *config.Document) error {
		i := indexOf(len(doc.Notifications), func(i int) bool { return doc.Notifications[i].Name == name })
		if name != "" && i < 0 {
			return ErrNotFound
		}
		if j := indexOf(len(doc.Notifications), func(j int) bool { return doc.Notifications[j].Name == n.Name }); j >= 0 && j != i {
			return fmt.Errorf("%w: a notification is already called %q", ErrExists, n.Name)
		}
		if i < 0 {
			doc.Notifications = append(doc.Notifications, n)
			return nil
		}
		keep(&n.URL, doc.Notifications[i].URL)
		keep(&n.Secret, doc.Notifications[i].Secret)
		doc.Notifications[i] = n
		return nil
	})
}

// DeleteNotification removes a notification.
func (a *Agent) DeleteNotification(name string) error {
	return a.update(func(doc *config.Document) error {
		i := indexOf(len(doc.Notifications), func(i int) bool { return doc.Notifications[i].Name == name })
		if i < 0 {
			return ErrNotFound
		}
		doc.Notifications = append(doc.Notifications[:i], doc.Notifications[i+1:]...)
		return nil
	})
}

// RotateToken replaces the API token and returns the new one.
func (a *Agent) RotateToken() (string, error) {
	if a.mode != ModeUI {
		return "", ErrReadOnly
	}
	return a.tokens.Rotate()
}

// TestCluster checks a Nomad connection before it is saved: the address,
// the token, and the access to Nomad Variables Caravan needs.
func (a *Agent) TestCluster(ctx context.Context, c config.ClusterDoc, stateNamespace string) (nomadx.Info, error) {
	cur := a.currentDoc()
	keep(&c.Token, cur.Cluster.Token)
	cc := config.Cluster{Address: c.Address, Token: c.Token, Region: c.Region, TLSServerName: c.TLSServerName, TLSSkipVerify: c.TLSSkipVerify}
	if c.CACert != "" {
		f, err := a.tempSecret("test-ca.pem", c.CACert)
		if err != nil {
			return nomadx.Info{}, err
		}
		defer os.Remove(f)
		cc.CACert = f
	}
	cluster, err := nomadx.New(cc)
	if err != nil {
		return nomadx.Info{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	info, err := cluster.Info(ctx)
	if err != nil {
		return info, err
	}
	if stateNamespace == "" {
		stateNamespace = a.Config().Agent.StateNamespace
	}
	reached := "Caravan reached Nomad"
	if info.Version != "" {
		reached += " " + info.Version
	}
	// Nomad filters a list the token may not read instead of refusing it:
	// reading a path that does not exist tells 404 (allowed) from 403.
	if _, err := cluster.ReadVariable(ctx, stateNamespace, "caravan/apps/caravan-access-check"); err != nil && !errors.Is(err, nomadx.ErrNotFound) {
		return info, fmt.Errorf("%s, but the token cannot read the Nomad Variables under caravan/ in namespace %q, where Caravan records which jobs it manages (%v). Give the token the ACL policy of deploy/nomad/caravan.policy.hcl",
			reached, stateNamespace, err)
	}
	if _, err := cluster.ListVariables(ctx, stateNamespace, "caravan/"); err != nil {
		return info, fmt.Errorf("%s, but cannot list Nomad Variables in namespace %q, where it records which jobs it manages: %w",
			reached, stateNamespace, err)
	}
	return info, nil
}

// TestRepository fetches a repository with the given credentials.
func (a *Agent) TestRepository(ctx context.Context, r config.RepositoryDoc, revision string) (gitsrc.Commit, error) {
	cur := a.currentDoc()
	for _, prev := range cur.Repositories {
		if prev.Name == r.Name {
			keep(&r.Password, prev.Password)
			keep(&r.SSHKey, prev.SSHKey)
		}
	}
	repo := gitsrc.Repo{URL: r.URL, Auth: gitsrc.Auth{Username: r.Username, Password: r.Password}}
	if r.SSHKey != "" && r.SSHKey != config.SecretPlaceholder {
		key := r.SSHKey
		if !strings.HasSuffix(key, "\n") {
			key += "\n"
		}
		f, err := a.tempSecret("test-ssh.key", key)
		if err != nil {
			return gitsrc.Commit{}, err
		}
		defer os.Remove(f)
		repo.Auth.SSHKeyFile = f
	} else if r.SSHKey == config.SecretPlaceholder {
		if cfgRepo, ok := a.Config().RepositoryFor(r.URL); ok {
			repo.Auth.SSHKeyFile = cfgRepo.SSHKeyFile
		}
	}
	if err := validateURL(r.URL); err != nil {
		return gitsrc.Commit{}, err
	}
	if revision == "" {
		revision = "HEAD"
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	return a.git.Resolve(ctx, repo, revision)
}

// TestNotification sends a test message.
func (a *Agent) TestNotification(ctx context.Context, n config.NotificationDoc) error {
	cur := a.currentDoc()
	for _, prev := range cur.Notifications {
		if prev.Name == n.Name {
			keep(&n.URL, prev.URL)
			keep(&n.Secret, prev.Secret)
		}
	}
	if n.URL == config.SecretPlaceholder {
		return &ValidationError{errors.New("enter the webhook URL")}
	}
	nc := config.Notification{Name: n.Name, Type: n.Type, URL: n.URL, Secret: n.Secret}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	return a.notifier.Test(ctx, nc, a.Config().Agent.ExternalURL)
}

func (a *Agent) currentDoc() config.Document {
	if a.mode == ModeUI {
		return a.store.Document()
	}
	return config.Document{}
}

func (a *Agent) tempSecret(name, content string) (string, error) {
	dir := a.secretsDir()
	if a.mode != ModeUI {
		dir = filepath.Join(a.cfg.Agent.DataDir, "secrets")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	f := filepath.Join(dir, name)
	return f, os.WriteFile(f, []byte(content), 0o600)
}

func validateURL(u string) error {
	if u == "" || strings.HasPrefix(u, "-") || strings.ContainsAny(u, " \t\n") {
		return &ValidationError{errors.New("the repository URL is not valid")}
	}
	return nil
}

// AppStates implements metrics.Source.
func (a *Agent) AppStates() []metrics.AppState {
	ctrl := a.Controller()
	if ctrl == nil {
		return nil
	}
	var out []metrics.AppState
	for _, app := range ctrl.List() {
		out = append(out, metrics.AppState{
			Name: app.Name, Project: app.Project, Namespace: app.Destination.Namespace,
			Sync: string(app.Sync.Status), Health: string(app.Health.Status), OutOfSync: app.Sync.Changes,
		})
	}
	return out
}

// NomadUp implements metrics.Source.
func (a *Agent) NomadUp() bool {
	ctrl := a.Controller()
	if ctrl == nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_, err := ctrl.ClusterInfo(ctx)
	return err == nil
}

// CheckToken reports whether token grants access to the API.
func (a *Agent) CheckToken(token string) bool {
	if a.mode == ModeUI {
		return a.tokens.Check(token)
	}
	want := a.Config().Agent.APIToken
	return want == "" || constantTimeEqual(token, want)
}

// AuthRequired reports whether the API needs a token.
func (a *Agent) AuthRequired() bool {
	return a.mode == ModeUI || a.Config().Agent.APIToken != ""
}

func indexOf(n int, match func(int) bool) int {
	for i := 0; i < n; i++ {
		if match(i) {
			return i
		}
	}
	return -1
}

func constantTimeEqual(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}
