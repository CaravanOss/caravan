// Package health computes the health of Nomad jobs from their allocations
// and deployments.
package health

import (
	"fmt"
	"sort"
	"strings"

	"github.com/hashicorp/nomad/api"
)

// Status is the health of a resource or an application.
type Status string

// Health statuses, from best to worst (see Worst).
const (
	Healthy     Status = "Healthy"
	Progressing Status = "Progressing"
	Suspended   Status = "Suspended"
	Unknown     Status = "Unknown"
	Missing     Status = "Missing"
	Degraded    Status = "Degraded"
)

var rank = map[Status]int{Healthy: 0, Progressing: 1, Suspended: 2, Unknown: 3, Missing: 4, Degraded: 5}

// Worst returns the most severe of the given statuses (Healthy if none).
func Worst(statuses ...Status) Status {
	worst := Healthy
	for _, s := range statuses {
		if rank[s] > rank[worst] {
			worst = s
		}
	}
	return worst
}

// Report is a health status with a human readable explanation.
type Report struct {
	Status  Status `json:"status"`
	Message string `json:"message,omitempty"`
}

// Allocations counts allocations of the current job version by state.
type Allocations struct {
	Desired   int `json:"desired"`
	Running   int `json:"running"`
	Pending   int `json:"pending"`
	Failed    int `json:"failed"`
	Complete  int `json:"complete"`
	Lost      int `json:"lost"`
	Unhealthy int `json:"unhealthy"`
}

// Deployment summarizes a Nomad deployment.
type Deployment struct {
	ID          string `json:"id"`
	Status      string `json:"status"`
	Description string `json:"description,omitempty"`
	JobVersion  uint64 `json:"jobVersion"`
	// CanPromote is true when canaries are placed and waiting for a manual
	// promotion.
	CanPromote      bool `json:"canPromote"`
	DesiredCanaries int  `json:"desiredCanaries"`
	DesiredTotal    int  `json:"desiredTotal"`
	Placed          int  `json:"placed"`
	Healthy         int  `json:"healthy"`
	Unhealthy       int  `json:"unhealthy"`
}

// JobState is everything needed to assess the health of a job.
type JobState struct {
	Job         *api.Job
	Allocations []*api.AllocationListStub
	Deployment  *api.Deployment
}

// Summary is the result of a health assessment.
type Summary struct {
	Report
	Allocations Allocations `json:"allocations"`
	Deployment  *Deployment `json:"deployment,omitempty"`
}

// ForJob assesses the health of a job.
func ForJob(s JobState) Summary {
	job := s.Job
	if job == nil {
		return Summary{Report: Report{Missing, "The job does not exist in Nomad."}}
	}
	if job.Stop != nil && *job.Stop {
		return Summary{Report: Report{Missing, "The job is stopped."}}
	}

	version := uint64(0)
	if job.Version != nil {
		version = *job.Version
	}
	counts, failures, restarts := countAllocations(job, s.Allocations, version)
	sum := Summary{Allocations: counts}
	if d := s.Deployment; d != nil && d.JobVersion == version {
		sum.Deployment = summarizeDeployment(d)
	}

	if job.IsPeriodic() || job.IsParameterized() {
		kind := "Periodic"
		if job.IsParameterized() {
			kind = "Parameterized"
		}
		sum.Report = Report{Healthy, kind + " job registered; runs are launched by Nomad."}
		return sum
	}

	switch typ := strOr(job.Type, "service"); typ {
	case "batch", "sysbatch":
		sum.Report = batchHealth(counts, failures)
	default:
		sum.Report = serviceHealth(typ, counts, failures, sum.Deployment)
	}
	// A task that keeps restarting does not fail the deployment until its
	// deadline: say why it is not becoming healthy.
	if sum.Status == Progressing && len(restarts) > 0 {
		sum.Message += " " + restarts[0]
	}
	return sum
}

func batchHealth(c Allocations, failures []string) Report {
	switch {
	case c.Failed > 0 && c.Running == 0 && c.Pending == 0:
		return Report{Degraded, failureMessage(fmt.Sprintf("%d allocation(s) failed.", c.Failed), failures)}
	case c.Running > 0 || c.Pending > 0:
		return Report{Progressing, fmt.Sprintf("Running: %d running, %d pending.", c.Running, c.Pending)}
	case c.Complete > 0:
		return Report{Healthy, "Completed successfully."}
	default:
		return Report{Progressing, "Waiting for allocations to be placed."}
	}
}

func serviceHealth(typ string, c Allocations, failures []string, d *Deployment) Report {
	if d != nil {
		switch d.Status {
		case api.DeploymentStatusRunning, api.DeploymentStatusPending, api.DeploymentStatusUnblocking:
			if d.CanPromote {
				return Report{Suspended, "Canaries are healthy and waiting to be promoted."}
			}
			return Report{Progressing, failureMessage(fmt.Sprintf("Deployment in progress: %d/%d allocations healthy.", d.Healthy, d.DesiredTotal), failures)}
		case api.DeploymentStatusPaused, api.DeploymentStatusBlocked:
			return Report{Suspended, "The deployment is " + d.Status + "."}
		case api.DeploymentStatusFailed:
			msg := "The deployment failed"
			if d.Description != "" {
				msg += ": " + strings.TrimSuffix(d.Description, ".")
			}
			return Report{Degraded, failureMessage(msg+".", failures)}
		}
	}

	if c.Unhealthy > 0 {
		return Report{Degraded, failureMessage(fmt.Sprintf("%d allocation(s) are failing their health checks.", c.Unhealthy), failures)}
	}
	if typ == "system" || typ == "sysbatch" {
		if c.Running > 0 && c.Failed == 0 {
			return Report{Healthy, fmt.Sprintf("Running on %d node(s).", c.Running)}
		}
	} else if c.Running >= c.Desired {
		if c.Desired == 0 {
			return Report{Healthy, "Scaled to zero."}
		}
		return Report{Healthy, fmt.Sprintf("%d/%d allocations running.", c.Running, c.Desired)}
	}
	if c.Pending > 0 {
		return Report{Progressing, fmt.Sprintf("%d/%d allocations running, %d starting.", c.Running, c.Desired, c.Pending)}
	}
	if c.Failed > 0 || c.Lost > 0 {
		return Report{Degraded, failureMessage(fmt.Sprintf("%d/%d allocations running.", c.Running, c.Desired), failures)}
	}
	if c.Running == 0 && c.Desired > 0 {
		return Report{Degraded, "No allocation is running. Nomad may be unable to place the job; check the placement messages."}
	}
	return Report{Progressing, fmt.Sprintf("%d/%d allocations running.", c.Running, c.Desired)}
}

func countAllocations(job *api.Job, allocs []*api.AllocationListStub, version uint64) (Allocations, []string, []string) {
	var c Allocations
	for _, tg := range job.TaskGroups {
		if tg.Count != nil {
			c.Desired += *tg.Count
		}
	}
	seen := map[string]bool{}
	var failures, restarts []string
	for _, a := range allocs {
		if a.JobVersion != version && a.ClientStatus != "running" {
			continue
		}
		// A failed allocation that was replaced no longer matters.
		replaced := a.NextAllocation != ""
		if (a.ClientStatus == "running" || a.ClientStatus == "pending") && a.DesiredStatus == "run" {
			restarts = appendRestarts(restarts, seen, a)
		}
		switch a.ClientStatus {
		case "running":
			if a.DesiredStatus == "run" {
				c.Running++
				if a.DeploymentStatus != nil && a.DeploymentStatus.Healthy != nil && !*a.DeploymentStatus.Healthy {
					c.Unhealthy++
					failures = appendFailure(failures, seen, a)
				}
			}
		case "pending":
			if a.DesiredStatus == "run" {
				c.Pending++
			}
		case "complete":
			c.Complete++
		case "failed":
			if !replaced {
				c.Failed++
				failures = appendFailure(failures, seen, a)
			}
		case "lost":
			if !replaced {
				c.Lost++
			}
		}
	}
	return c, failures, restarts
}

// appendRestarts describes the tasks of an allocation that Nomad is
// restarting, with the reason of the last exit, such as
// `Task "server" restarted 3 times. Last exit: Exit Code: 1.`
func appendRestarts(out []string, seen map[string]bool, a *api.AllocationListStub) []string {
	names := make([]string, 0, len(a.TaskStates))
	for n := range a.TaskStates {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		ts := a.TaskStates[n]
		if ts == nil || ts.Restarts == 0 {
			continue
		}
		times := "once"
		if ts.Restarts > 1 {
			times = fmt.Sprintf("%d times", ts.Restarts)
		}
		line := fmt.Sprintf("Task %q restarted %s.", n, times)
		for i := len(ts.Events) - 1; i >= 0; i-- {
			if e := ts.Events[i]; e.Type == api.TaskTerminated && e.DisplayMessage != "" {
				line = fmt.Sprintf("Task %q restarted %s. Last exit: %s.", n, times, strings.TrimSuffix(e.DisplayMessage, "."))
				break
			}
		}
		if !seen[line] {
			seen[line] = true
			out = append(out, line)
		}
	}
	return out
}

// appendFailure records the last meaningful task event of a failing
// allocation, such as "Exit Code: 137, Exit Message: OOM Killed".
func appendFailure(out []string, seen map[string]bool, a *api.AllocationListStub) []string {
	names := make([]string, 0, len(a.TaskStates))
	for n := range a.TaskStates {
		names = append(names, n)
	}
	sort.Strings(names)
	for _, n := range names {
		ts := a.TaskStates[n]
		if ts == nil || len(ts.Events) == 0 {
			continue
		}
		for i := len(ts.Events) - 1; i >= 0; i-- {
			e := ts.Events[i]
			msg := e.DisplayMessage
			// The exit reason says more than the restart decisions that follow it.
			if msg == "" || e.Type == "Received" || e.Type == "Task Setup" || e.Type == api.TaskNotRestarting || e.Type == api.TaskRestarting || e.Type == api.TaskKilling {
				continue
			}
			line := fmt.Sprintf("task %q: %s (%s)", n, msg, e.Type)
			if !seen[line] {
				seen[line] = true
				out = append(out, line)
			}
			break
		}
	}
	return out
}

func failureMessage(msg string, failures []string) string {
	if len(failures) == 0 {
		return msg
	}
	if len(failures) > 3 {
		failures = failures[:3]
	}
	return msg + " Last error: " + strings.Join(failures, "; ")
}

func summarizeDeployment(d *api.Deployment) *Deployment {
	out := &Deployment{
		ID:          d.ID,
		Status:      d.Status,
		Description: d.StatusDescription,
		JobVersion:  d.JobVersion,
	}
	waiting := false
	for _, s := range d.TaskGroups {
		out.DesiredCanaries += s.DesiredCanaries
		out.DesiredTotal += s.DesiredTotal
		out.Placed += s.PlacedAllocs
		out.Healthy += s.HealthyAllocs
		out.Unhealthy += s.UnhealthyAllocs
		if s.DesiredCanaries > 0 && !s.Promoted && len(s.PlacedCanaries) >= s.DesiredCanaries {
			waiting = true
		}
	}
	out.CanPromote = waiting && d.Status == api.DeploymentStatusRunning && out.Healthy >= out.DesiredCanaries
	return out
}

func strOr(p *string, def string) string {
	if p == nil || *p == "" {
		return def
	}
	return *p
}
