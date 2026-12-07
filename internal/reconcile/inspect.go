package reconcile

import (
	"context"
	"errors"
	"fmt"
	"io"

	"github.com/hashicorp/nomad/api"

	"github.com/CaravanOss/caravan/internal/nomadx"
)

// ErrNotInspectable is returned when the cluster client cannot read
// allocations (only test fakes).
var ErrNotInspectable = errors.New("this cluster cannot be inspected")

// JobSpec is what Caravan knows about one job of an application: the file in
// Git, the job rendered from it, and the job registered in Nomad.
type JobSpec struct {
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
	File      string `json:"file,omitempty"`
	// Source is the content of the file at the compared commit.
	Source    string   `json:"source,omitempty"`
	Format    string   `json:"format,omitempty"`
	Variables string   `json:"variables,omitempty"`
	Desired   *api.Job `json:"desired,omitempty"`
	Live      *api.Job `json:"live,omitempty"`
}

// keepSpecs stores the jobs of a comparison for JobSpec.
func (r *runner) keepSpecs(st *state) {
	specs := make(map[string]JobSpec, len(st.items))
	for _, it := range st.items {
		sp := JobSpec{Namespace: it.status.Namespace, Name: it.status.Name, Live: it.live}
		if it.res != nil {
			sp.File, sp.Source, sp.Format, sp.Variables, sp.Desired = it.res.File, it.res.Source, it.res.Format, it.res.Variables, it.res.Job
		}
		specs[it.key()] = sp
	}
	r.mu.Lock()
	r.specs = specs
	r.mu.Unlock()
}

// JobSpec returns the Git and Nomad versions of a job of an application.
func (c *Controller) JobSpec(app, namespace, job string) (JobSpec, error) {
	r, ok := c.runner(app)
	if !ok {
		return JobSpec{}, ErrNotFound
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	sp, ok := r.specs[namespace+"/"+job]
	if !ok {
		return JobSpec{}, fmt.Errorf("%w: job %s/%s is not part of %s", ErrJobNotFound, namespace, job, app)
	}
	return sp, nil
}

// ErrJobNotFound is returned for a job or allocation that is not part of
// the application.
var ErrJobNotFound = errors.New("not found")

func (c *Controller) inspector() (nomadx.Inspector, error) {
	in, ok := c.opts.Cluster.(nomadx.Inspector)
	if !ok {
		return nil, ErrNotInspectable
	}
	return in, nil
}

// ownsJob reports whether the job is one of the application's jobs that
// Caravan manages or may manage: never a job owned by another application.
func (c *Controller) ownsJob(app, namespace, job string) bool {
	r, ok := c.runner(app)
	if !ok {
		return false
	}
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, res := range r.status.Resources {
		if res.Namespace == namespace && res.Name == job && res.OwnedBy == "" {
			return true
		}
	}
	return false
}

// JobAllocations returns the allocations of a job of the application.
func (c *Controller) JobAllocations(ctx context.Context, app, namespace, job string) ([]*api.Allocation, error) {
	if _, ok := c.runner(app); !ok {
		return nil, ErrNotFound
	}
	if !c.ownsJob(app, namespace, job) {
		return nil, fmt.Errorf("%w: job %s/%s is not part of %s", ErrJobNotFound, namespace, job, app)
	}
	in, err := c.inspector()
	if err != nil {
		return nil, err
	}
	return in.JobAllocations(ctx, namespace, job)
}

// Allocation returns an allocation of one of the application's jobs. Any
// other allocation is reported as not found, so the API cannot be used to
// reach jobs outside the application.
func (c *Controller) Allocation(ctx context.Context, app, namespace, id string) (*api.Allocation, error) {
	if _, ok := c.runner(app); !ok {
		return nil, ErrNotFound
	}
	in, err := c.inspector()
	if err != nil {
		return nil, err
	}
	a, err := in.Allocation(ctx, namespace, id)
	if errors.Is(err, nomadx.ErrNotFound) || (err == nil && (a.Namespace != namespace || !c.ownsJob(app, a.Namespace, a.JobID))) {
		return nil, fmt.Errorf("%w: allocation %s is not part of %s", ErrJobNotFound, id, app)
	}
	return a, err
}

// hasTask reports whether the allocation runs the task.
func hasTask(a *api.Allocation, task string) bool {
	if _, ok := a.TaskStates[task]; ok {
		return true
	}
	if a.Job != nil {
		for _, g := range a.Job.TaskGroups {
			if g.Name != nil && *g.Name == a.TaskGroup {
				for _, t := range g.Tasks {
					if t.Name == task {
						return true
					}
				}
			}
		}
	}
	return false
}

// Logs streams the logs of a task of an application's allocation.
func (c *Controller) Logs(ctx context.Context, app, namespace, allocID, task, logType string, follow bool, tail int64) (io.ReadCloser, error) {
	a, err := c.Allocation(ctx, app, namespace, allocID)
	if err != nil {
		return nil, err
	}
	if !hasTask(a, task) {
		return nil, fmt.Errorf("%w: allocation %s has no task %q", ErrJobNotFound, allocID, task)
	}
	in, _ := c.inspector()
	return in.Logs(ctx, a, task, logType, follow, tail)
}

// Stats returns the resource usage of an application's allocation.
func (c *Controller) Stats(ctx context.Context, app, namespace, allocID string) (*api.AllocResourceUsage, error) {
	a, err := c.Allocation(ctx, app, namespace, allocID)
	if err != nil {
		return nil, err
	}
	in, _ := c.inspector()
	return in.Stats(ctx, a)
}

// Exec runs a command in a task of an application's allocation.
func (c *Controller) Exec(ctx context.Context, app, namespace, allocID, task string, command []string,
	stdin io.Reader, stdout, stderr io.Writer, size <-chan api.TerminalSize) (int, error) {
	a, err := c.Allocation(ctx, app, namespace, allocID)
	if err != nil {
		return -1, err
	}
	if !hasTask(a, task) {
		return -1, fmt.Errorf("%w: allocation %s has no task %q", ErrJobNotFound, allocID, task)
	}
	in, _ := c.inspector()
	c.log.Info("console opened", "app", app, "allocation", a.ID[:8], "job", a.JobID, "task", task, "command", command)
	code, err := in.Exec(ctx, a, task, command, true, stdin, stdout, stderr, size)
	c.log.Info("console closed", "app", app, "allocation", a.ID[:8], "task", task, "exit_code", code)
	return code, err
}
