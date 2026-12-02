package health

import (
	"strings"
	"testing"

	"github.com/hashicorp/nomad/api"
)

func ptr[T any](v T) *T { return &v }

func job(typ string, count int) *api.Job {
	return &api.Job{
		ID:         ptr("web"),
		Type:       ptr(typ),
		Version:    ptr(uint64(1)),
		TaskGroups: []*api.TaskGroup{{Name: ptr("web"), Count: ptr(count)}},
	}
}

func alloc(status string) *api.AllocationListStub {
	return &api.AllocationListStub{JobVersion: 1, ClientStatus: status, DesiredStatus: "run"}
}

func TestForJob(t *testing.T) {
	failed := alloc("failed")
	failed.TaskStates = map[string]*api.TaskState{"app": {Events: []*api.TaskEvent{
		{Type: "Received", DisplayMessage: "Task received by client"},
		{Type: "Terminated", DisplayMessage: "Exit Code: 137, Exit Message: OOM Killed"},
		{Type: "Not Restarting", DisplayMessage: "Exceeded allowed attempts 2 in interval 30m0s"},
	}}}

	restarting := alloc("running")
	restarting.TaskStates = map[string]*api.TaskState{"server": {State: "pending", Restarts: 3, Events: []*api.TaskEvent{
		{Type: "Terminated", DisplayMessage: "Exit Code: 1"},
		{Type: "Restarting", DisplayMessage: "Task restarting in 16s"},
	}}}

	tests := []struct {
		name    string
		state   JobState
		want    Status
		message string
	}{
		{"missing", JobState{}, Missing, "does not exist"},
		{"stopped", JobState{Job: func() *api.Job { j := job("service", 1); j.Stop = ptr(true); return j }()}, Missing, "stopped"},
		{"running", JobState{Job: job("service", 2), Allocations: []*api.AllocationListStub{alloc("running"), alloc("running")}}, Healthy, "2/2"},
		{"starting", JobState{Job: job("service", 2), Allocations: []*api.AllocationListStub{alloc("running"), alloc("pending")}}, Progressing, "starting"},
		{"crashing", JobState{Job: job("service", 2), Allocations: []*api.AllocationListStub{alloc("running"), failed}}, Degraded, "OOM Killed"},
		{"deployment running", JobState{
			Job:        job("service", 2),
			Deployment: &api.Deployment{JobVersion: 1, Status: "running", TaskGroups: map[string]*api.DeploymentState{"web": {DesiredTotal: 2, HealthyAllocs: 1}}},
		}, Progressing, "1/2"},
		{"deployment with a restarting task", JobState{
			Job:         job("service", 1),
			Allocations: []*api.AllocationListStub{restarting},
			Deployment:  &api.Deployment{JobVersion: 1, Status: "running", TaskGroups: map[string]*api.DeploymentState{"web": {DesiredTotal: 1}}},
		}, Progressing, `Task "server" restarted 3 times. Last exit: Exit Code: 1.`},
		{"deployment with a failed allocation", JobState{
			Job:         job("service", 1),
			Allocations: []*api.AllocationListStub{failed},
			Deployment:  &api.Deployment{JobVersion: 1, Status: "running", TaskGroups: map[string]*api.DeploymentState{"web": {DesiredTotal: 1}}},
		}, Progressing, "OOM Killed"},
		{"canary waiting", JobState{
			Job: job("service", 2),
			Deployment: &api.Deployment{JobVersion: 1, Status: "running", TaskGroups: map[string]*api.DeploymentState{"web": {
				DesiredCanaries: 1, PlacedCanaries: []string{"a"}, HealthyAllocs: 1, DesiredTotal: 2,
			}}},
		}, Suspended, "promoted"},
		{"deployment failed", JobState{
			Job:        job("service", 2),
			Deployment: &api.Deployment{JobVersion: 1, Status: "failed", StatusDescription: "Failed due to progress deadline"},
		}, Degraded, "progress deadline"},
		{"old deployment ignored", JobState{
			Job:         job("service", 1),
			Allocations: []*api.AllocationListStub{alloc("running")},
			Deployment:  &api.Deployment{JobVersion: 0, Status: "failed"},
		}, Healthy, ""},
		{"batch complete", JobState{Job: job("batch", 1), Allocations: []*api.AllocationListStub{alloc("complete")}}, Healthy, "Completed"},
		{"batch failed", JobState{Job: job("batch", 1), Allocations: []*api.AllocationListStub{failed}}, Degraded, "failed"},
		{"periodic", JobState{Job: func() *api.Job {
			j := job("batch", 1)
			j.Periodic = &api.PeriodicConfig{Enabled: ptr(true), Spec: ptr("@daily")}
			return j
		}()}, Healthy, "Periodic"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ForJob(tt.state)
			if got.Status != tt.want {
				t.Errorf("status = %s (%s), want %s", got.Status, got.Message, tt.want)
			}
			if !strings.Contains(got.Message, tt.message) {
				t.Errorf("message %q does not contain %q", got.Message, tt.message)
			}
		})
	}
}

func TestWorst(t *testing.T) {
	if got := Worst(Healthy, Progressing, Degraded, Suspended); got != Degraded {
		t.Errorf("Worst = %s", got)
	}
	if got := Worst(); got != Healthy {
		t.Errorf("Worst() = %s", got)
	}
}
