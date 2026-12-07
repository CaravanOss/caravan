// Package config loads and validates Caravan configuration files.
//
// A configuration file is written in HCL and declares the agent settings, the
// Nomad cluster to manage, Git repository credentials and the applications to
// keep in sync.
package config

import (
	"fmt"
	"os"
	"time"

	"github.com/zclconf/go-cty/cty"
)

// Config is the fully resolved and validated configuration.
type Config struct {
	Agent         Agent
	Cluster       Cluster
	Repositories  []Repository
	Applications  []Application
	Notifications []Notification
}

// Agent holds the settings of the Caravan process itself.
type Agent struct {
	// Listen is the address of the HTTP API and web UI.
	Listen string
	// DataDir stores Git mirrors and operation history.
	DataDir string
	// PollInterval is how often each application is refreshed when no
	// webhook or event triggers a refresh earlier.
	PollInterval time.Duration
	// APIToken, when set, is required for every API call.
	APIToken string
	// WebhookSecret, when set, is used to verify Git webhooks.
	WebhookSecret string
	// StateNamespace is the Nomad namespace where Caravan stores its ownership
	// records (as Nomad Variables).
	StateNamespace string
	// UI enables the embedded web interface.
	UI bool
	// ExternalURL is the address users open Caravan at, used for links in
	// notifications and commit statuses.
	ExternalURL string
	// MetricsToken, when set, is required to read /metrics.
	MetricsToken string
	// Console lets API token holders run commands in the tasks of the
	// applications' jobs from the web interface (nomad alloc exec).
	Console bool
}

// Cluster describes how to reach the Nomad cluster managed by this agent.
type Cluster struct {
	Name          string
	Address       string
	Token         string
	Region        string
	CACert        string
	TLSServerName string // name checked in Nomad's certificate instead of the address host
	TLSSkipVerify bool
}

// Repository holds the credentials used to access a Git repository.
type Repository struct {
	Name       string
	URL        string
	Username   string
	Password   string
	SSHKeyFile string
	// CommitStatus, when set, makes Caravan report each sync on the commit in
	// the Git hosting service.
	CommitStatus *CommitStatus
}

// Commit status providers.
const (
	ProviderGitHub = "github"
	ProviderGitLab = "gitlab"
	ProviderGitea  = "gitea"
)

// CommitStatus configures the statuses Caravan posts on synced commits.
type CommitStatus struct {
	// Provider is github, gitlab or gitea (also used for Forgejo).
	Provider string
	Token    string
	// APIURL is the base URL of the provider's API.
	APIURL string
	// Repository is the repository path on the provider, such as
	// "acme/deploy".
	Repository string
}

// Notification types.
const (
	NotifySlack   = "slack"
	NotifyDiscord = "discord"
	NotifyWebhook = "webhook"
)

// Notification events.
const (
	EventSyncStarted     = "sync.started"
	EventSyncSucceeded   = "sync.succeeded"
	EventSyncFailed      = "sync.failed"
	EventHealthDegraded  = "health.degraded"
	EventHealthRecovered = "health.recovered"
	EventDriftDetected   = "drift.detected"
)

// Events lists every notification event.
var Events = []string{EventSyncStarted, EventSyncSucceeded, EventSyncFailed, EventHealthDegraded, EventHealthRecovered, EventDriftDetected}

// DefaultEvents are the events sent when a notification does not list its
// own.
var DefaultEvents = []string{EventSyncSucceeded, EventSyncFailed, EventHealthDegraded, EventHealthRecovered}

// Notification sends events to a chat or an HTTP endpoint.
type Notification struct {
	Name string
	// Type is slack, discord or webhook.
	Type string
	URL  string
	// Secret signs the body of generic webhooks (X-Caravan-Signature).
	Secret string
	Events []string
	// Applications restricts the notification to some applications. Empty
	// means every application.
	Applications []string
}

// Wants reports whether the notification subscribes to an event of an
// application.
func (n Notification) Wants(event, app string) bool {
	if !contains(n.Events, event) {
		return false
	}
	return len(n.Applications) == 0 || contains(n.Applications, app)
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// Application is a set of Nomad resources rendered from a path of a Git
// repository and kept in sync with a Nomad namespace.
type Application struct {
	Name              string
	Project           string
	Source            Source
	Destination       Destination
	SyncPolicy        SyncPolicy
	IgnoreDifferences []IgnoreDifferences
}

// Source tells Caravan where the desired state of an application lives.
type Source struct {
	Repo     string
	Revision string
	Path     string
	Include  []string
	VarFiles []string
	// Vars are HCL variable values passed to every job file. They override
	// values coming from VarFiles.
	Vars map[string]cty.Value
}

// Destination is where the application is deployed.
type Destination struct {
	Cluster   string
	Namespace string
	Region    string
}

// SyncPolicy controls when and how Caravan applies changes.
type SyncPolicy struct {
	Automated       *Automated
	Retry           Retry
	CreateNamespace bool
	PrunePurge      bool
	AdoptExisting   bool
	// MaxPrune is the maximum number of resources a single sync may prune
	// without an explicit confirmation. Zero means unlimited.
	MaxPrune int
	// HealthTimeout bounds how long a sync waits for a wave or a hook to
	// become healthy before failing.
	HealthTimeout time.Duration
}

// Automated enables automatic syncs.
type Automated struct {
	Prune    bool
	SelfHeal bool
}

// Retry configures automatic retries of failed syncs.
type Retry struct {
	Limit   int
	Backoff time.Duration
	Factor  float64
	Max     time.Duration
}

// IgnoreDifferences lists diff paths that must not make an application
// OutOfSync.
type IgnoreDifferences struct {
	// Job restricts the rule to one job. Empty means every job.
	Job   string
	Paths []string
}

// Defaults used when a value is not set in the configuration file.
const (
	DefaultListen         = "127.0.0.1:9090"
	DefaultDataDir        = ".caravan"
	DefaultPollInterval   = 3 * time.Minute
	DefaultStateNamespace = "default"
	DefaultRevision       = "HEAD"
	DefaultClusterName    = "default"
	DefaultHealthTimeout  = 10 * time.Minute
)

// DefaultInclude is the set of file patterns rendered when an application
// does not declare its own.
var DefaultInclude = []string{"*.nomad.hcl", "*.nomad", "*.nomad.json"}

// RepositoryFor returns the credentials configured for a repository URL.
func (c *Config) RepositoryFor(url string) (Repository, bool) {
	for _, r := range c.Repositories {
		if r.URL == url {
			return r, true
		}
	}
	return Repository{}, false
}

// Application returns the application with the given name.
func (c *Config) Application(name string) (Application, bool) {
	for _, a := range c.Applications {
		if a.Name == name {
			return a, true
		}
	}
	return Application{}, false
}

// LoadFile reads and validates a configuration file.
func LoadFile(path string) (*Config, error) {
	src, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("reading configuration: %w", err)
	}
	return Parse(path, src)
}
