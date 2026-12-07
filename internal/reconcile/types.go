package reconcile

import (
	"time"

	"github.com/CaravanOss/caravan/internal/diff"
	"github.com/CaravanOss/caravan/internal/gitsrc"
	"github.com/CaravanOss/caravan/internal/health"
)

// SyncStatus tells whether Nomad matches Git.
type SyncStatus string

// Sync statuses.
const (
	Synced    SyncStatus = "Synced"
	OutOfSync SyncStatus = "OutOfSync"
	Unknown   SyncStatus = "Unknown"
)

// Phase is the state of an operation.
type Phase string

// Operation phases.
const (
	Running   Phase = "Running"
	Succeeded Phase = "Succeeded"
	Failed    Phase = "Failed"
)

// Application is the status of an application as shown in the API and UI.
type Application struct {
	Name        string        `json:"name"`
	Project     string        `json:"project"`
	Source      Source        `json:"source"`
	Destination Destination   `json:"destination"`
	Policy      Policy        `json:"policy"`
	Sync        SyncInfo      `json:"sync"`
	Health      health.Report `json:"health"`
	Operation   *Operation    `json:"operation,omitempty"`
	Conditions  []Condition   `json:"conditions"`
	Resources   []Resource    `json:"resources"`
	RefreshedAt *time.Time    `json:"refreshedAt,omitempty"`
}

// Source is where the desired state comes from.
type Source struct {
	Repo     string   `json:"repo"`
	Revision string   `json:"revision"`
	Path     string   `json:"path"`
	VarFiles []string `json:"varFiles,omitempty"`
}

// Destination is where the application is deployed.
type Destination struct {
	Cluster   string `json:"cluster"`
	Namespace string `json:"namespace"`
}

// Policy summarizes the sync policy.
type Policy struct {
	AutoSync bool `json:"autoSync"`
	Prune    bool `json:"prune"`
	SelfHeal bool `json:"selfHeal"`
}

// SyncInfo compares Git with Nomad.
type SyncInfo struct {
	Status SyncStatus `json:"status"`
	// Target is the commit the source revision currently points to.
	Target *gitsrc.Commit `json:"target,omitempty"`
	// Deployed is the last commit successfully synced.
	Deployed *gitsrc.Commit `json:"deployed,omitempty"`
	// Pinned is true when the application was rolled back: Target is then
	// the pinned commit, and Latest the newest commit of the revision.
	Pinned bool           `json:"pinned,omitempty"`
	Latest *gitsrc.Commit `json:"latest,omitempty"`
	// Changes is the number of resources that differ from Git.
	Changes int `json:"changes"`
}

// ConditionType is the severity of a condition.
type ConditionType string

// Condition types.
const (
	ConditionError   ConditionType = "Error"
	ConditionWarning ConditionType = "Warning"
)

// Condition is a problem preventing Caravan from working normally, explained in
// plain words.
type Condition struct {
	Type    ConditionType `json:"type"`
	Title   string        `json:"title"`
	Message string        `json:"message"`
}

// ResourceKind is the kind of a Nomad resource.
type ResourceKind string

// Resource kinds.
const (
	KindJob ResourceKind = "Job"
)

// Resource is the status of one Nomad resource of an application.
type Resource struct {
	Kind      ResourceKind `json:"kind"`
	Namespace string       `json:"namespace"`
	Name      string       `json:"name"`
	// File is the Git file the resource comes from (empty for orphans).
	File string `json:"file,omitempty"`
	// Type is the Nomad job type (service, batch, system, sysbatch).
	Type string `json:"type,omitempty"`
	Wave int    `json:"wave"`
	Hook string `json:"hook,omitempty"`

	Sync   SyncStatus    `json:"sync"`
	Health health.Report `json:"health"`

	// Managed is false when the job exists in Nomad but is not owned by this
	// application yet.
	Managed bool `json:"managed"`
	// Orphan is true when the resource is owned by the application but no
	// longer present in Git; it will be deleted by a sync with pruning.
	Orphan bool `json:"orphan,omitempty"`
	// OwnedBy is set when another application owns the job.
	OwnedBy string `json:"ownedBy,omitempty"`
	// Exists tells whether the job exists in Nomad.
	Exists  bool   `json:"exists"`
	Version uint64 `json:"version"`

	Changes           []diff.Change      `json:"changes,omitempty"`
	Impact            []string           `json:"impact,omitempty"`
	PlacementFailures []string           `json:"placementFailures,omitempty"`
	Warnings          string             `json:"warnings,omitempty"`
	Allocations       health.Allocations `json:"allocations"`
	Deployment        *health.Deployment `json:"deployment,omitempty"`
}

// Operation is a sync and its outcome.
type Operation struct {
	ID          string         `json:"id"`
	Kind        string         `json:"kind"`
	Phase       Phase          `json:"phase"`
	Message     string         `json:"message"`
	Revision    *gitsrc.Commit `json:"revision,omitempty"`
	InitiatedBy string         `json:"initiatedBy"`
	StartedAt   time.Time      `json:"startedAt"`
	FinishedAt  *time.Time     `json:"finishedAt,omitempty"`
	Steps       []Step         `json:"steps"`
	DryRun      bool           `json:"dryRun,omitempty"`
}

// Step is one action of an operation.
type Step struct {
	Resource string    `json:"resource"`
	Action   string    `json:"action"`
	Phase    Phase     `json:"phase"`
	Message  string    `json:"message,omitempty"`
	Time     time.Time `json:"time"`
}

// SyncRequest asks for a sync.
type SyncRequest struct {
	// Prune deletes resources that are no longer in Git.
	Prune bool `json:"prune"`
	// DryRun computes what would be done without changing anything.
	DryRun bool `json:"dryRun"`
	// ConfirmPrune allows pruning more resources than the policy limit.
	ConfirmPrune bool `json:"confirmPrune"`
	// Revision, when set, syncs this commit (or branch or tag) instead of
	// the latest commit of the application's revision. Syncing an older
	// commit is a rollback: the application stays on it until the latest
	// commit is synced again.
	Revision string `json:"revision,omitempty"`
	// InitiatedBy describes who asked for the sync.
	InitiatedBy string `json:"-"`
}

// Event is something worth telling users about, such as the end of a sync.
type Event struct {
	// Type is one of the config.Event* names.
	Type      string         `json:"type"`
	App       string         `json:"application"`
	Project   string         `json:"project"`
	Namespace string         `json:"namespace"`
	Repo      string         `json:"repository"`
	Message   string         `json:"message"`
	Commit    *gitsrc.Commit `json:"commit,omitempty"`
	Operation *Operation     `json:"operation,omitempty"`
	Health    health.Report  `json:"health"`
	Time      time.Time      `json:"time"`
}
