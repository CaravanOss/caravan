package diff

import (
	"strings"
	"testing"

	"github.com/hashicorp/nomad/api"
)

func sampleDiff() *api.JobDiff {
	return &api.JobDiff{
		Type: "Edited",
		Fields: []*api.FieldDiff{
			{Type: "None", Name: "Priority", Old: "50", New: "50"},
			{Type: "Edited", Name: "Datacenters", Old: "dc1", New: "dc2"},
		},
		TaskGroups: []*api.TaskGroupDiff{
			{
				Type:   "Edited",
				Name:   "web",
				Fields: []*api.FieldDiff{{Type: "Edited", Name: "Count", Old: "3", New: "2"}},
				Tasks: []*api.TaskDiff{{
					Type: "Edited",
					Name: "nginx",
					Objects: []*api.ObjectDiff{{
						Type:   "Edited",
						Name:   "Config",
						Fields: []*api.FieldDiff{{Type: "Edited", Name: "image", Old: "nginx:1.25", New: "nginx:1.27"}},
					}},
				}},
			},
			{Type: "Added", Name: "cache"},
		},
	}
}

func TestFlatten(t *testing.T) {
	changes := Flatten(sampleDiff())
	var paths []string
	for _, c := range changes {
		paths = append(paths, c.Path)
	}
	want := "Datacenters,TaskGroups[web].Count,TaskGroups[web].Tasks[nginx].Config.image,TaskGroups[cache]"
	if got := strings.Join(paths, ","); got != want {
		t.Errorf("paths = %s\nwant    %s", got, want)
	}
	if Flatten(&api.JobDiff{Type: "None"}) != nil {
		t.Error("an unchanged job has no change")
	}
}

func TestMatcher(t *testing.T) {
	m := NewMatcher([]string{"TaskGroups[*].Count", "TaskGroups[web].Tasks[*].Config"})
	changes := m.Filter(Flatten(sampleDiff()))
	var paths []string
	for _, c := range changes {
		paths = append(paths, c.Path)
	}
	if got := strings.Join(paths, ","); got != "Datacenters,TaskGroups[cache]" {
		t.Errorf("remaining changes = %s", got)
	}
	if !m.IgnoresCount() {
		t.Error("IgnoresCount must be true")
	}
	if NewMatcher(nil).IgnoresCount() {
		t.Error("IgnoresCount must be false without rules")
	}
	// Patterns are anchored at the root of the job.
	if NewMatcher([]string{"Tasks[*].Config"}).Ignored("TaskGroups[web].Tasks[x].Config") {
		t.Error("patterns must match from the root of the job")
	}
	// "*" never crosses a path separator.
	if NewMatcher([]string{"TaskGroups[*].Count"}).Ignored("TaskGroups[web].Tasks[x].Count") {
		t.Error("* must only match one path segment")
	}
}

func TestImpact(t *testing.T) {
	got := Impact(&api.PlanAnnotations{DesiredTGUpdates: map[string]*api.DesiredUpdates{
		"web":   {DestructiveUpdate: 3, Canary: 1},
		"cache": {Ignore: 2},
	}})
	if len(got) != 1 || got[0] != "web: 3 allocations to replace, 1 canary to start" {
		t.Errorf("Impact = %q", got)
	}
}
