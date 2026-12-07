package reconcile

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/hashicorp/nomad/api"

	"github.com/CaravanOss/caravan/internal/health"
	"github.com/CaravanOss/caravan/internal/nomadx"
	"github.com/CaravanOss/caravan/internal/ownership"
	"github.com/CaravanOss/caravan/internal/render"
)

// sync applies the desired state computed by the last refresh.
func (r *runner) sync(ctx context.Context, st *state, req SyncRequest, op *Operation) (err error) {
	policy := r.app.SyncPolicy

	// Checks that must pass before anything changes.
	if err := r.preflight(ctx, st, req); err != nil {
		return err
	}

	var prune, skippedPrune []*item
	for _, it := range st.orphans() {
		if req.Prune && it.prune {
			prune = append(prune, it)
		} else {
			skippedPrune = append(skippedPrune, it)
		}
	}
	if len(prune) > 0 && !req.ConfirmPrune {
		if len(st.resources) == 0 {
			return fmt.Errorf("Git contains no job for this application, so the sync would delete all %d of its jobs. "+
				"If this is intended, run the sync again and confirm the deletion", len(prune))
		}
		if policy.MaxPrune > 0 && len(prune) > policy.MaxPrune {
			return fmt.Errorf("the sync would delete %d jobs, more than the limit of %d set by max_prune. "+
				"Run the sync again and confirm the deletion", len(prune), policy.MaxPrune)
		}
	}

	if req.DryRun {
		r.planSteps(st, prune, skippedPrune, op)
		return nil
	}

	defer func() {
		if err != nil {
			for _, h := range st.hooks(render.HookSyncFail) {
				if herr := r.runHook(ctx, st, h, op); herr != nil {
					r.c.log.Warn("SyncFail hook failed", "app", r.app.Name, "job", h.ID(), "error", herr)
				}
			}
		}
	}()

	if !st.nsExists {
		created, err := r.c.opts.Cluster.EnsureNamespace(ctx, r.app.Destination.Namespace)
		if err != nil {
			r.step(op, "namespace/"+r.app.Destination.Namespace, "create", Failed, err.Error())
			return fmt.Errorf("creating namespace %q: %w", r.app.Destination.Namespace, err)
		}
		if created {
			r.step(op, "namespace/"+r.app.Destination.Namespace, "create", Succeeded, "Namespace created.")
		}
	}

	for _, h := range st.hooks(render.HookPreSync) {
		if err := r.runHook(ctx, st, h, op); err != nil {
			return fmt.Errorf("PreSync hook %q failed: %w", h.ID(), err)
		}
	}

	waves := map[int][]*item{}
	for _, it := range st.items {
		if it.needsApply() {
			waves[it.res.Wave] = append(waves[it.res.Wave], it)
		}
	}
	order := make([]int, 0, len(waves))
	for w := range waves {
		order = append(order, w)
	}
	sort.Ints(order)
	postHooks := st.hooks(render.HookPostSync)

	for i, w := range order {
		for _, it := range waves[w] {
			if err := r.apply(ctx, st, it, op); err != nil {
				return err
			}
		}
		// Later waves and PostSync hooks start only once this wave is healthy.
		if i < len(order)-1 || len(postHooks) > 0 {
			if err := r.waitHealthy(ctx, waves[w], op); err != nil {
				return fmt.Errorf("wave %d did not become healthy: %w", w, err)
			}
		}
	}

	for _, it := range prune {
		if err := r.c.opts.Cluster.Deregister(ctx, it.status.Namespace, it.status.Name, r.app.SyncPolicy.PrunePurge); err != nil {
			r.step(op, it.key(), "delete", Failed, err.Error())
			return fmt.Errorf("deleting job %q: %w", it.status.Name, err)
		}
		st.record.Remove(it.status.Namespace, it.status.Name)
		r.step(op, it.key(), "delete", Succeeded, "Job stopped because it was removed from Git.")
	}
	for _, it := range skippedPrune {
		r.step(op, it.key(), "delete", Succeeded, "Skipped: the job was removed from Git but pruning is disabled for this sync.")
	}

	for _, h := range postHooks {
		if err := r.runHook(ctx, st, h, op); err != nil {
			return fmt.Errorf("PostSync hook %q failed: %w", h.ID(), err)
		}
	}

	c := st.commit
	st.record.Revision = &ownership.Revision{SHA: c.SHA, Author: c.Author, Message: c.Message, Time: c.Time}
	// A sync of an older commit pins it; a sync of the latest one ends the
	// pin. Automatic syncs keep the pin as it is.
	if st.explicit {
		st.record.Pin = nil
		if c.SHA != st.latest.SHA {
			st.record.Pin = st.record.Revision
		}
	}
	if err := r.c.owners.Save(ctx, st.record); err != nil {
		return err
	}
	if len(op.Steps) == 0 {
		r.step(op, "", "none", Succeeded, "Everything is already in sync.")
	}
	return nil
}

// preflight rejects syncs that cannot succeed or would take over resources
// without consent.
func (r *runner) preflight(ctx context.Context, st *state, req SyncRequest) error {
	if !st.nsExists && !r.app.SyncPolicy.CreateNamespace {
		return fmt.Errorf("namespace %q does not exist; create it or set create_namespace = true", r.app.Destination.Namespace)
	}
	owners, err := r.c.owners.Owners(ctx)
	if err != nil {
		return err
	}
	for _, it := range st.items {
		if it.res == nil {
			continue
		}
		if owner, ok := owners[it.key()]; ok && owner != r.app.Name {
			return fmt.Errorf("job %q is managed by application %q", it.status.Name, owner)
		}
		if it.live != nil && deref(it.live.Type) != deref(it.res.Job.Type) && !(it.live.Stop != nil && *it.live.Stop) {
			return fmt.Errorf("job %q changed type from %s to %s; stop the job in Nomad first", it.status.Name, deref(it.live.Type), deref(it.res.Job.Type))
		}
		if it.needsApply() && it.plan == nil {
			if st.nsExists {
				return fmt.Errorf("job %q could not be planned; see the application conditions", it.status.Name)
			}
		}
		automated := req.InitiatedBy == "automated" || req.InitiatedBy == "self-heal" || req.InitiatedBy == "automated (retry)"
		if automated && it.live != nil && !it.owned && !r.app.SyncPolicy.AdoptExisting && it.res.Hook == render.HookNone {
			return fmt.Errorf("job %q already exists and is not managed by Caravan; sync manually to take it over", it.status.Name)
		}
	}
	return nil
}

func (r *runner) planSteps(st *state, prune, skipped []*item, op *Operation) {
	for _, h := range st.hooks(render.HookPreSync) {
		r.step(op, h.Namespace()+"/"+h.ID(), "run hook", Succeeded, "Would run the PreSync hook.")
	}
	for _, it := range st.items {
		if !it.needsApply() {
			continue
		}
		action := "update"
		if it.live == nil {
			action = "create"
		}
		msg := fmt.Sprintf("Would create the job (wave %d).", it.res.Wave)
		if action == "update" {
			msg = fmt.Sprintf("Would update the job (wave %d, %d change(s)).", it.res.Wave, len(it.status.Changes))
		}
		r.step(op, it.key(), action, Succeeded, msg)
	}
	for _, it := range prune {
		r.step(op, it.key(), "delete", Succeeded, "Would stop the job because it was removed from Git.")
	}
	for _, it := range skipped {
		r.step(op, it.key(), "delete", Succeeded, "Would keep the job: pruning is disabled.")
	}
	for _, h := range st.hooks(render.HookPostSync) {
		r.step(op, h.Namespace()+"/"+h.ID(), "run hook", Succeeded, "Would run the PostSync hook.")
	}
}

// apply registers one job, with a check-and-set on the version that was
// compared so a concurrent change in Nomad is never silently overwritten.
func (r *runner) apply(ctx context.Context, st *state, it *item, op *Operation) error {
	cluster := r.c.opts.Cluster
	res := it.res

	// Record ownership first: if Caravan stops right after registering, the job
	// is still known to belong to this application.
	st.record.Set(ownership.Resource{Namespace: res.Namespace(), ID: res.ID(), Prune: res.Prune})
	if err := r.c.owners.Save(ctx, st.record); err != nil {
		return err
	}
	it.owned = true

	action := "update"
	if it.live == nil {
		action = "create"
	}
	opts := nomadx.RegisterOptions{
		PreserveCounts: it.live != nil && r.matcher(res.ID()).IgnoresCount(),
		Submission:     submission(res),
	}
	if it.plan != nil {
		opts.ModifyIndex = it.plan.JobModifyIndex
	}

	err := cluster.Register(ctx, res.Job, opts)
	if errors.Is(err, nomadx.ErrConflict) {
		// The job changed between the plan and now: plan again once.
		plan, perr := cluster.Plan(ctx, res.Job)
		if perr != nil {
			err = perr
		} else {
			opts.ModifyIndex = plan.JobModifyIndex
			err = cluster.Register(ctx, res.Job, opts)
		}
	}
	if err != nil {
		r.step(op, it.key(), action, Failed, err.Error())
		return fmt.Errorf("registering job %q: %w", res.ID(), err)
	}
	r.step(op, it.key(), action, Succeeded, fmt.Sprintf("Job %sd.", action))
	return nil
}

func submission(res *render.Resource) *api.JobSubmission {
	if res.Format == "json" {
		return &api.JobSubmission{Source: res.Source, Format: "json"}
	}
	return &api.JobSubmission{Source: res.Source, Format: "hcl2", Variables: res.Variables}
}

// runHook runs a hook job to completion.
func (r *runner) runHook(ctx context.Context, st *state, h render.Resource, op *Operation) error {
	cluster := r.c.opts.Cluster
	key := h.Namespace() + "/" + h.ID()

	// Purge the previous run, otherwise registering an identical batch job
	// would not run it again.
	if err := cluster.Deregister(ctx, h.Namespace(), h.ID(), true); err != nil {
		r.step(op, key, "run hook", Failed, err.Error())
		return err
	}
	st.record.Set(ownership.Resource{Namespace: h.Namespace(), ID: h.ID(), Prune: true})
	if err := r.c.owners.Save(ctx, st.record); err != nil {
		return err
	}

	var err error
	for attempt := 0; attempt < 5; attempt++ {
		err = cluster.Register(ctx, h.Job, nomadx.RegisterOptions{Submission: submission(&h)})
		if !errors.Is(err, nomadx.ErrConflict) {
			break
		}
		// The purge is not visible yet.
		if werr := sleep(ctx, time.Second); werr != nil {
			return werr
		}
	}
	if err != nil {
		r.step(op, key, "run hook", Failed, err.Error())
		return err
	}
	r.step(op, key, "run hook", Running, fmt.Sprintf("%s hook started.", h.Hook))

	it := &item{res: &h, status: Resource{Namespace: h.Namespace(), Name: h.ID(), Type: deref(h.Job.Type)}}
	if err := r.waitHealthy(ctx, []*item{it}, op); err != nil {
		r.step(op, key, "run hook", Failed, err.Error())
		return err
	}
	r.step(op, key, "run hook", Succeeded, fmt.Sprintf("%s hook completed.", h.Hook))

	if h.HookDeletePolicy == render.HookSucceeded {
		if err := cluster.Deregister(ctx, h.Namespace(), h.ID(), true); err != nil {
			r.c.log.Warn("cannot purge hook", "app", r.app.Name, "job", h.ID(), "error", err)
		}
	}
	return nil
}

// waitHealthy waits until every item is healthy. Service jobs are healthy
// once the deployment of their new version succeeds.
func (r *runner) waitHealthy(ctx context.Context, items []*item, op *Operation) error {
	cluster := r.c.opts.Cluster
	deadline := time.Now().Add(r.app.SyncPolicy.HealthTimeout)
	started := time.Now()

	pending := map[string]*item{}
	for _, it := range items {
		pending[it.key()] = it
	}
	for len(pending) > 0 {
		for key, it := range pending {
			live, err := cluster.GetJob(ctx, it.status.Namespace, it.status.Name)
			if err != nil {
				if errors.Is(err, nomadx.ErrNotFound) {
					continue
				}
				return err
			}
			sum := r.jobHealth(ctx, it.status.Namespace, it.status.Name, live)
			if expectsDeployment(live) && sum.Deployment == nil && time.Since(started) < 15*time.Second {
				// The deployment of the new version may not exist yet.
				continue
			}
			switch sum.Status {
			case health.Healthy:
				delete(pending, key)
			case health.Degraded:
				return fmt.Errorf("job %q is degraded: %s", it.status.Name, sum.Message)
			case health.Suspended:
				if sum.Deployment != nil && sum.Deployment.CanPromote {
					return fmt.Errorf("job %q has canaries waiting to be promoted; promote them, then sync again to continue", it.status.Name)
				}
			}
		}
		if len(pending) == 0 {
			break
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("timed out after %s waiting for jobs to become healthy", r.app.SyncPolicy.HealthTimeout)
		}
		if err := sleep(ctx, r.c.opts.WaitInterval); err != nil {
			return err
		}
	}
	return nil
}

func sleep(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-t.C:
		return nil
	}
}

// expectsDeployment reports whether Nomad creates a deployment when the job
// changes (service jobs with an update strategy).
func expectsDeployment(job *api.Job) bool {
	if deref(job.Type) != "service" {
		return false
	}
	if u := job.Update; u != nil && u.MaxParallel != nil && *u.MaxParallel > 0 {
		return true
	}
	for _, tg := range job.TaskGroups {
		if u := tg.Update; u != nil && u.MaxParallel != nil && *u.MaxParallel > 0 {
			return true
		}
	}
	return false
}
