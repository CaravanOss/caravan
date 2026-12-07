package reconcile

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/hashicorp/nomad/api"

	"github.com/CaravanOss/caravan/internal/config"
	"github.com/CaravanOss/caravan/internal/diff"
	"github.com/CaravanOss/caravan/internal/gitsrc"
	"github.com/CaravanOss/caravan/internal/health"
	"github.com/CaravanOss/caravan/internal/metrics"
	"github.com/CaravanOss/caravan/internal/nomadx"
	"github.com/CaravanOss/caravan/internal/ownership"
	"github.com/CaravanOss/caravan/internal/render"
)

// healthInterval is how often the live state of resources is checked between
// full refreshes. A change of a job outside Caravan triggers a full refresh.
const healthInterval = 10 * time.Second

// selfHealDelay is the minimum delay between two self-heal syncs.
const selfHealDelay = 10 * time.Second

type syncJob struct {
	id  string
	req SyncRequest
}

// item is a resource as compared during a refresh.
type item struct {
	res    *render.Resource // nil for orphans
	owned  bool
	prune  bool
	live   *api.Job
	plan   *api.JobPlanResponse
	status Resource
}

func (it *item) key() string { return it.status.Namespace + "/" + it.status.Name }

// needsApply reports whether a sync would register this resource.
func (it *item) needsApply() bool {
	return it.res != nil && it.res.Hook == render.HookNone && it.status.Sync == OutOfSync
}

// state is the outcome of a full refresh.
type state struct {
	commit gitsrc.Commit
	// latest is the newest commit of the application's revision; it differs
	// from commit when the application is pinned or a rollback is running.
	latest gitsrc.Commit
	// explicit is true when the commit was chosen by the sync request
	// rather than by the application settings and its pin.
	explicit    bool
	pinned      bool
	resources   []render.Resource
	record      *ownership.Record
	items       []*item
	nsExists    bool
	modifyIndex map[string]uint64 // live JobModifyIndex per job key
}

func (s *state) hooks(h render.Hook) []render.Resource {
	var out []render.Resource
	for _, r := range s.resources {
		if r.Hook == h {
			out = append(out, r)
		}
	}
	return out
}

func (s *state) orphans() []*item {
	var out []*item
	for _, it := range s.items {
		if it.status.Orphan {
			out = append(out, it)
		}
	}
	return out
}

type runner struct {
	c         *Controller
	app       config.Application // owned by the runner goroutine
	ignore    map[string]*diff.Matcher
	refreshCh chan struct{}
	syncCh    chan syncJob
	stop      chan struct{}
	cfgCh     chan struct{}

	cfgMu  sync.Mutex
	cfgApp config.Application // latest configuration, applied between cycles

	mu     sync.RWMutex
	status Application
	specs  map[string]JobSpec // by namespace/job, from the last comparison

	// Owned by the runner goroutine.
	last          *state
	attemptRev    string
	attemptOK     bool
	attempts      int
	nextAttempt   time.Time
	lastAttemptAt time.Time
	seenHealth    health.Status
	seenSync      SyncStatus
	seenTarget    string
}

func newRunner(c *Controller, app config.Application) *runner {
	r := &runner{
		c:         c,
		refreshCh: make(chan struct{}, 1),
		syncCh:    make(chan syncJob, 1),
		stop:      make(chan struct{}),
		cfgCh:     make(chan struct{}, 1),
		cfgApp:    app,
	}
	r.status = Application{
		Sync:       SyncInfo{Status: Unknown},
		Health:     health.Report{Status: health.Unknown, Message: "Waiting for the first refresh."},
		Conditions: []Condition{},
		Resources:  []Resource{},
	}
	r.setApp(app)
	if c.opts.History != nil {
		r.status.Operation = c.opts.History.Last(app.Name)
	}
	return r
}

// setApp applies application settings. It runs on the runner goroutine (or
// before it starts).
func (r *runner) setApp(app config.Application) {
	r.app = app
	r.ignore = map[string]*diff.Matcher{}
	var global []string
	for _, ig := range app.IgnoreDifferences {
		if ig.Job == "" {
			global = append(global, ig.Paths...)
		}
	}
	r.ignore[""] = diff.NewMatcher(global)
	for _, ig := range app.IgnoreDifferences {
		if ig.Job != "" {
			r.ignore[ig.Job] = diff.NewMatcher(append(append([]string{}, global...), ig.Paths...))
		}
	}
	auto := app.SyncPolicy.Automated
	r.update(func(a *Application) {
		a.Name = app.Name
		a.Project = app.Project
		a.Source = Source{
			Repo:     app.Source.Repo,
			Revision: app.Source.Revision,
			Path:     app.Source.Path,
			VarFiles: app.Source.VarFiles,
		}
		a.Destination = Destination{Cluster: app.Destination.Cluster, Namespace: app.Destination.Namespace}
		a.Policy = Policy{
			AutoSync: auto != nil,
			Prune:    auto != nil && auto.Prune,
			SelfHeal: auto != nil && auto.SelfHeal,
		}
	})
}

// configured returns the latest settings given to the runner.
func (r *runner) configured() config.Application {
	r.cfgMu.Lock()
	defer r.cfgMu.Unlock()
	return r.cfgApp
}

// reconfigure gives new settings to the runner; they apply before its next
// refresh, never in the middle of a sync.
func (r *runner) reconfigure(app config.Application) {
	r.cfgMu.Lock()
	r.cfgApp = app
	r.cfgMu.Unlock()
	select {
	case r.cfgCh <- struct{}{}:
	default:
	}
}

func (r *runner) matcher(job string) *diff.Matcher {
	if m, ok := r.ignore[job]; ok {
		return m
	}
	return r.ignore[""]
}

func (r *runner) snapshot() Application {
	r.mu.RLock()
	defer r.mu.RUnlock()
	a := r.status
	a.Conditions = append([]Condition{}, r.status.Conditions...)
	a.Resources = append([]Resource{}, r.status.Resources...)
	if r.status.Operation != nil {
		op := *r.status.Operation
		op.Steps = append([]Step{}, op.Steps...)
		a.Operation = &op
	}
	return a
}

func (r *runner) update(fn func(a *Application)) {
	r.mu.Lock()
	defer r.mu.Unlock()
	fn(&r.status)
}

func (r *runner) run(ctx context.Context, delay time.Duration) {
	full := time.NewTimer(delay)
	defer full.Stop()
	light := time.NewTicker(healthInterval)
	defer light.Stop()

	for {
		// A removed application stops between operations.
		select {
		case <-r.stop:
			return
		default:
		}
		select {
		case <-ctx.Done():
			return
		case <-r.stop:
			return
		case <-full.C:
			r.cycle(ctx, nil)
		case <-r.refreshCh:
			r.cycle(ctx, nil)
		case <-r.cfgCh:
			r.setApp(r.configured())
			r.cycle(ctx, nil)
		case j := <-r.syncCh:
			r.cycle(ctx, &j)
		case <-light.C:
			if r.checkLive(ctx) {
				r.cycle(ctx, nil)
			}
		}
		// Schedule the next full refresh, sooner when a retry is due.
		next := r.c.pollInterval()
		if !r.nextAttempt.IsZero() {
			if d := time.Until(r.nextAttempt); d < next {
				next = max(d, time.Second)
			}
		}
		if !full.Stop() {
			select {
			case <-full.C:
			default:
			}
		}
		full.Reset(next)
	}
}

// cycle refreshes the application and syncs it when requested or when the
// automated policy says so.
func (r *runner) cycle(ctx context.Context, job *syncJob) {
	// A manual sync targets the commit it names, or the latest commit: it
	// ends a rollback. Automatic syncs keep the pinned commit, if any.
	target := ""
	if job != nil {
		target = job.req.Revision
		if target == "" {
			target = r.app.Source.Revision
		}
	}
	st := r.refresh(ctx, target)

	var req *SyncRequest
	id := ""
	if job != nil {
		req, id = &job.req, job.id
	} else if st != nil {
		req = r.autoSyncRequest(st)
		id = newID()
	}
	if req == nil {
		return
	}

	op := &Operation{
		ID:          id,
		Kind:        "sync",
		Phase:       Running,
		Message:     "Sync started.",
		InitiatedBy: req.InitiatedBy,
		StartedAt:   time.Now().UTC(),
		DryRun:      req.DryRun,
		Steps:       []Step{},
	}
	if st != nil {
		c := st.commit
		op.Revision = &c
		if st.explicit && st.commit.SHA != st.latest.SHA {
			op.Kind = "rollback"
			op.Message = "Rollback started."
		}
	}
	r.setOperation(op)
	if !req.DryRun {
		r.event(config.EventSyncStarted, op.Message, op)
	}

	var err error
	if st == nil {
		err = errors.New("the application could not be refreshed; see the conditions for details")
	} else {
		err = r.sync(ctx, st, *req, op)
	}
	r.finish(op, err)

	if !req.DryRun {
		metrics.SyncFinished(r.app.Name, err == nil, op.FinishedAt.Sub(op.StartedAt))
		if err != nil {
			r.event(config.EventSyncFailed, op.Message, op)
		} else {
			r.event(config.EventSyncSucceeded, op.Message, op)
		}
	}
	if job == nil && st != nil && !req.DryRun {
		r.recordAttempt(st.commit.SHA, err == nil)
	}
	if !req.DryRun || target != "" {
		r.refresh(ctx, "")
	}
}

// event sends an event about this application.
func (r *runner) event(typ, msg string, op *Operation) {
	a := r.snapshot()
	e := Event{
		Type: typ, App: a.Name, Project: a.Project, Namespace: a.Destination.Namespace,
		Repo: a.Source.Repo, Message: msg, Health: a.Health, Commit: a.Sync.Target,
	}
	if op != nil {
		cp := *op
		cp.Steps = append([]Step{}, op.Steps...)
		e.Operation = &cp
		if op.Revision != nil {
			e.Commit = op.Revision
		}
	}
	r.c.emit(e)
}

// observe sends the events derived from a change of status: drift and
// health changes. Startup states never produce events.
func (r *runner) observe() {
	a := r.snapshot()
	running := a.Operation != nil && a.Operation.Phase == Running
	target := ""
	if a.Sync.Target != nil {
		target = a.Sync.Target.SHA
	}
	if !running && r.seenSync == Synced && a.Sync.Status == OutOfSync && target == r.seenTarget {
		r.event(config.EventDriftDetected, "A job was changed in Nomad and no longer matches Git.", nil)
	}
	if a.Sync.Status != Unknown {
		r.seenSync, r.seenTarget = a.Sync.Status, target
	}

	h := a.Health.Status
	switch {
	case h == health.Degraded && r.seenHealth != "" && r.seenHealth != health.Unknown && r.seenHealth != health.Degraded:
		r.event(config.EventHealthDegraded, a.Health.Message, nil)
	case h == health.Healthy && r.seenHealth == health.Degraded:
		r.event(config.EventHealthRecovered, "All jobs are healthy again.", nil)
	}
	if h != health.Unknown {
		r.seenHealth = h
	}
}

func (r *runner) autoSyncRequest(st *state) *SyncRequest {
	auto := r.app.SyncPolicy.Automated
	if auto == nil {
		return nil
	}
	actionable := 0
	for _, it := range st.items {
		if it.needsApply() && (it.owned || r.app.SyncPolicy.AdoptExisting || it.live == nil) && it.status.OwnedBy == "" {
			actionable++
		}
		if it.status.Orphan && auto.Prune && it.prune {
			actionable++
		}
	}
	if actionable == 0 {
		return nil
	}
	now := time.Now()
	req := &SyncRequest{Prune: auto.Prune, InitiatedBy: "automated"}
	switch {
	case st.commit.SHA != r.attemptRev:
		// New revision: always try.
		r.attempts = 0
		return req
	case r.attemptOK:
		// Same revision already synced: Nomad drifted.
		if !auto.SelfHeal || now.Sub(r.lastAttemptAt) < selfHealDelay {
			return nil
		}
		req.InitiatedBy = "self-heal"
		return req
	default:
		// Same revision failed before: retry with backoff.
		if r.attempts >= r.app.SyncPolicy.Retry.Limit || now.Before(r.nextAttempt) {
			return nil
		}
		req.InitiatedBy = "automated (retry)"
		return req
	}
}

func (r *runner) recordAttempt(rev string, ok bool) {
	if rev != r.attemptRev {
		r.attempts = 0
	}
	r.attemptRev, r.attemptOK, r.lastAttemptAt = rev, ok, time.Now()
	if ok {
		r.attempts, r.nextAttempt = 0, time.Time{}
		return
	}
	r.attempts++
	p := r.app.SyncPolicy.Retry
	if r.attempts >= p.Limit {
		r.nextAttempt = time.Time{}
		return
	}
	backoff := float64(p.Backoff) * math.Pow(p.Factor, float64(r.attempts-1))
	r.nextAttempt = time.Now().Add(min(time.Duration(backoff), p.Max))
}

func (r *runner) setOperation(op *Operation) {
	r.update(func(a *Application) {
		cp := *op
		cp.Steps = append([]Step{}, op.Steps...)
		a.Operation = &cp
	})
}

func (r *runner) step(op *Operation, resource, action string, phase Phase, msg string) {
	op.Steps = append(op.Steps, Step{
		Resource: resource,
		Action:   action,
		Phase:    phase,
		Message:  msg,
		Time:     time.Now().UTC(),
	})
	r.setOperation(op)
}

func (r *runner) finish(op *Operation, err error) {
	now := time.Now().UTC()
	op.FinishedAt = &now
	if err != nil {
		op.Phase = Failed
		op.Message = err.Error()
		r.c.log.Warn("sync failed", "app", r.app.Name, "operation", op.ID, "error", err)
	} else {
		op.Phase = Succeeded
		if op.DryRun {
			op.Message = "Dry run completed: no change was made."
		} else {
			op.Message = "Sync completed."
		}
		r.c.log.Info("sync succeeded", "app", r.app.Name, "operation", op.ID)
	}
	r.setOperation(op)
	if r.c.opts.History != nil {
		if err := r.c.opts.History.Add(r.app.Name, *op); err != nil {
			r.c.log.Warn("cannot save history", "app", r.app.Name, "error", err)
		}
	}
}

// refresh compares Git and Nomad and publishes the result. target, when
// set, is the revision to compare instead of the application's (pinned)
// commit. It returns nil when the desired state could not be computed.
func (r *runner) refresh(ctx context.Context, target string) *state {
	start := time.Now()
	st, conds := r.compare(ctx, target)
	metrics.RefreshFinished(r.app.Name, st != nil, time.Since(start))
	now := time.Now().UTC()

	r.update(func(a *Application) {
		a.RefreshedAt = &now
		a.Conditions = conds
		if st == nil {
			a.Sync.Status = Unknown
			a.Health = health.Report{Status: health.Unknown, Message: conds[0].Title}
			return
		}
		c := st.commit
		a.Sync.Target = &c
		a.Sync.Pinned = st.pinned
		a.Sync.Latest = nil
		if st.latest.SHA != st.commit.SHA {
			l := st.latest
			a.Sync.Latest = &l
		}
		if rev := st.record.Revision; rev != nil {
			a.Sync.Deployed = &gitsrc.Commit{SHA: rev.SHA, Author: rev.Author, Message: rev.Message, Time: rev.Time}
		}
		a.Resources = a.Resources[:0]
		changes := 0
		for _, it := range st.items {
			a.Resources = append(a.Resources, it.status)
			if it.status.Sync == OutOfSync {
				changes++
			}
		}
		a.Sync.Changes = changes
		a.Sync.Status = Synced
		if changes > 0 {
			a.Sync.Status = OutOfSync
		}
		a.Health = appHealth(a.Resources)
	})
	if st != nil {
		r.last = st
		r.keepSpecs(st)
	}
	r.observe()
	return st
}

// compare computes the desired state from Git and compares it with Nomad.
func (r *runner) compare(ctx context.Context, target string) (*state, []Condition) {
	cluster := r.c.opts.Cluster
	repo := repoFor(r.c.config(), r.app.Source.Repo)
	conds := []Condition{}

	record, err := r.c.owners.Load(ctx, r.app.Name)
	if err != nil {
		return nil, []Condition{{ConditionError, "Cannot reach Nomad", err.Error()}}
	}
	r.c.setOwned(r.app.Name, record)

	latest, err := r.c.opts.Git.Resolve(ctx, repo, r.app.Source.Revision)
	if err != nil {
		return nil, []Condition{{ConditionError, "Cannot fetch the Git repository", err.Error()}}
	}
	commit := latest
	pinned := false
	rev := target
	if rev == "" && record.Pin != nil {
		rev, pinned = record.Pin.SHA, true
	}
	if rev != "" && rev != r.app.Source.Revision && rev != latest.SHA {
		if commit, err = r.c.opts.Git.Resolve(ctx, repo, rev); err != nil {
			return nil, []Condition{{ConditionError, "Cannot find the commit to deploy", err.Error()}}
		}
	}
	if pinned {
		conds = append(conds, Condition{ConditionWarning, "Rolled back to commit " + shortSHA(commit.SHA),
			fmt.Sprintf("Caravan keeps commit %s deployed and does not deploy newer commits. Sync the latest commit (%s) to resume.",
				shortSHA(commit.SHA), shortSHA(latest.SHA))})
	}

	resources, err := render.Render(ctx, r.c.opts.Git.Source(repo, commit.SHA), cluster, r.app)
	if err != nil {
		return nil, []Condition{{ConditionError, "Cannot render the jobs from Git", err.Error()}}
	}
	if len(resources) == 0 {
		conds = append(conds, Condition{ConditionWarning, "No job found in Git",
			fmt.Sprintf("No file matching %s was found in %q at commit %s.",
				strings.Join(r.app.Source.Include, ", "), r.app.Source.Path, shortSHA(commit.SHA))})
	}

	ns := r.app.Destination.Namespace
	nsExists, err := cluster.NamespaceExists(ctx, ns)
	if err != nil {
		return nil, []Condition{{ConditionError, "Cannot reach Nomad", err.Error()}}
	}
	if !nsExists && !r.app.SyncPolicy.CreateNamespace {
		conds = append(conds, Condition{ConditionError, "The namespace does not exist",
			fmt.Sprintf("Namespace %q does not exist in Nomad. Create it, or set create_namespace = true in the sync policy.", ns)})
	}

	st := &state{
		commit: commit, latest: latest, explicit: target != "", pinned: pinned,
		resources: resources, record: record, nsExists: nsExists, modifyIndex: map[string]uint64{},
	}
	desired := map[string]bool{}

	for i := range resources {
		res := &resources[i]
		desired[res.Namespace()+"/"+res.ID()] = true
		it, cond := r.compareResource(ctx, st, res)
		if cond != nil {
			conds = append(conds, *cond)
		}
		st.items = append(st.items, it)
	}

	// Orphans: owned resources that are no longer in Git.
	for _, owned := range record.Resources {
		if desired[owned.Key()] {
			continue
		}
		live, err := cluster.GetJob(ctx, owned.Namespace, owned.ID)
		if errors.Is(err, nomadx.ErrNotFound) || (err == nil && live.Stop != nil && *live.Stop) {
			continue // Already gone.
		}
		if err != nil {
			conds = append(conds, Condition{ConditionWarning, "Cannot read a job", err.Error()})
			continue
		}
		it := &item{owned: true, prune: owned.Prune, live: live}
		it.status = Resource{
			Kind: KindJob, Namespace: owned.Namespace, Name: owned.ID,
			Type: deref(live.Type), Managed: true, Orphan: true, Exists: true,
			Sync: OutOfSync, Version: derefU(live.Version),
		}
		r.fillHealth(ctx, it)
		if live.JobModifyIndex != nil {
			st.modifyIndex[it.key()] = *live.JobModifyIndex
		}
		st.items = append(st.items, it)
	}

	for _, it := range st.items {
		if it.status.OwnedBy != "" {
			conds = append(conds, Condition{ConditionError, "Job owned by another application",
				fmt.Sprintf("Job %q is already managed by application %q. A job can only belong to one application.", it.status.Name, it.status.OwnedBy)})
		} else if it.res != nil && it.live != nil && !it.owned && !r.app.SyncPolicy.AdoptExisting && it.res.Hook == render.HookNone {
			conds = append(conds, Condition{ConditionWarning, "Existing job not managed by Caravan",
				fmt.Sprintf("Job %q already exists in Nomad. Run a manual sync to let Caravan take it over, or set adopt_existing = true.", it.status.Name)})
		}
	}
	if r.app.SyncPolicy.Automated != nil && r.attemptRev == commit.SHA && !r.attemptOK && r.attempts >= r.app.SyncPolicy.Retry.Limit {
		conds = append(conds, Condition{ConditionWarning, "Automatic sync stopped",
			fmt.Sprintf("Syncing commit %s failed %d times. Fix the problem in Git or start a sync manually.", shortSHA(commit.SHA), r.attempts)})
	}
	return st, conds
}

func (r *runner) compareResource(ctx context.Context, st *state, res *render.Resource) (*item, *Condition) {
	cluster := r.c.opts.Cluster
	ownedRes, owned := st.record.Owns(res.Namespace(), res.ID())
	it := &item{res: res, owned: owned, prune: res.Prune}
	if owned {
		it.prune = ownedRes.Prune && res.Prune
	}
	it.status = Resource{
		Kind:      KindJob,
		Namespace: res.Namespace(),
		Name:      res.ID(),
		File:      res.File,
		Type:      deref(res.Job.Type),
		Wave:      res.Wave,
		Hook:      string(res.Hook),
		Managed:   owned,
		Sync:      Unknown,
	}
	if owner := r.c.ownerOf(it.key(), r.app.Name); owner != "" {
		it.status.OwnedBy = owner
	}

	if !st.nsExists {
		it.status.Sync = OutOfSync
		it.status.Health = health.Report{Status: health.Missing, Message: "The namespace does not exist yet."}
		if res.Hook != render.HookNone {
			it.status.Sync = Synced
			it.status.Health = health.Report{Status: health.Healthy, Message: "Runs during " + string(res.Hook) + "."}
		}
		return it, nil
	}

	live, err := cluster.GetJob(ctx, res.Namespace(), res.ID())
	if err != nil && !errors.Is(err, nomadx.ErrNotFound) {
		it.status.Health = health.Report{Status: health.Unknown, Message: err.Error()}
		return it, &Condition{ConditionWarning, "Cannot read a job", err.Error()}
	}
	it.live = live
	it.status.Exists = live != nil
	if live != nil {
		it.status.Version = derefU(live.Version)
		if live.JobModifyIndex != nil {
			st.modifyIndex[it.key()] = *live.JobModifyIndex
		}
	}

	// Hooks are run by syncs; they are never compared with Git.
	if res.Hook != render.HookNone {
		it.status.Sync = Synced
		r.fillHealth(ctx, it)
		if live == nil {
			it.status.Health = health.Report{Status: health.Healthy, Message: "Runs during " + string(res.Hook) + "."}
		}
		return it, nil
	}

	if live != nil && deref(live.Type) != deref(res.Job.Type) {
		it.status.Sync = OutOfSync
		it.status.Changes = []diff.Change{{Path: "Type", Type: diff.Edited, Old: deref(live.Type), New: deref(res.Job.Type)}}
		r.fillHealth(ctx, it)
		return it, &Condition{ConditionError, "Job type changed",
			fmt.Sprintf("Job %q changed type from %s to %s. Nomad cannot update a job's type: stop the job in Nomad first, then sync.", res.ID(), deref(live.Type), deref(res.Job.Type))}
	}

	plan, err := cluster.Plan(ctx, res.Job)
	if err != nil {
		it.status.Health = health.Report{Status: health.Unknown, Message: err.Error()}
		return it, &Condition{ConditionError, "Nomad rejected a job", fmt.Sprintf("%s (%s): %s", res.ID(), res.File, err)}
	}
	it.plan = plan
	it.status.Changes = r.matcher(res.ID()).Filter(diff.Flatten(plan.Diff))
	it.status.PlacementFailures = diff.PlacementFailures(plan.FailedTGAllocs)
	it.status.Warnings = strings.TrimSpace(plan.Warnings)

	switch {
	case live == nil:
		it.status.Sync = OutOfSync
		it.status.Impact = diff.Impact(plan.Annotations)
	case live.Stop != nil && *live.Stop:
		it.status.Sync = OutOfSync
		it.status.Impact = diff.Impact(plan.Annotations)
		if len(it.status.Changes) == 0 {
			it.status.Changes = []diff.Change{{Path: "Stop", Type: diff.Edited, Old: "true", New: "false"}}
		}
	case len(it.status.Changes) > 0:
		it.status.Sync = OutOfSync
		it.status.Impact = diff.Impact(plan.Annotations)
	default:
		it.status.Sync = Synced
	}
	r.fillHealth(ctx, it)
	return it, nil
}

// fillHealth reads allocations and deployments and computes the health of
// an item.
func (r *runner) fillHealth(ctx context.Context, it *item) {
	sum := r.jobHealth(ctx, it.status.Namespace, it.status.Name, it.live)
	it.status.Health = sum.Report
	it.status.Allocations = sum.Allocations
	it.status.Deployment = sum.Deployment
}

func (r *runner) jobHealth(ctx context.Context, ns, id string, live *api.Job) health.Summary {
	if live == nil {
		return health.ForJob(health.JobState{})
	}
	cluster := r.c.opts.Cluster
	allocs, err := cluster.Allocations(ctx, ns, id)
	if err != nil {
		return health.Summary{Report: health.Report{Status: health.Unknown, Message: err.Error()}}
	}
	dep, err := cluster.LatestDeployment(ctx, ns, id)
	if err != nil {
		return health.Summary{Report: health.Report{Status: health.Unknown, Message: err.Error()}}
	}
	return health.ForJob(health.JobState{Job: live, Allocations: allocs, Deployment: dep})
}

// checkLive updates the health of resources and reports whether a job was
// changed outside Caravan since the last full refresh.
func (r *runner) checkLive(ctx context.Context) bool {
	st := r.last
	if st == nil {
		return false
	}
	changed := false
	updates := map[string]Resource{}
	for _, it := range st.items {
		live, err := r.c.opts.Cluster.GetJob(ctx, it.status.Namespace, it.status.Name)
		if err != nil && !errors.Is(err, nomadx.ErrNotFound) {
			continue
		}
		prev, had := st.modifyIndex[it.key()]
		switch {
		case live == nil && had, live != nil && !had && it.res != nil && it.res.Hook == render.HookNone:
			changed = true
		case live != nil && live.JobModifyIndex != nil && had && *live.JobModifyIndex != prev:
			if it.res == nil || it.res.Hook == render.HookNone {
				changed = true
			}
		}
		res := it.status
		sum := r.jobHealth(ctx, res.Namespace, res.Name, live)
		if res.Hook != "" && live == nil {
			continue
		}
		res.Health, res.Allocations, res.Deployment = sum.Report, sum.Allocations, sum.Deployment
		updates[it.key()] = res
	}
	if changed {
		return true
	}
	r.update(func(a *Application) {
		for i, res := range a.Resources {
			if u, ok := updates[res.Namespace+"/"+res.Name]; ok {
				a.Resources[i] = u
			}
		}
		a.Health = appHealth(a.Resources)
	})
	r.observe()
	return false
}

func deref(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func derefU(p *uint64) uint64 {
	if p == nil {
		return 0
	}
	return *p
}

func shortSHA(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}
