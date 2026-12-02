// Package diff turns Nomad plan diffs into a flat list of readable changes
// and applies ignore rules to them.
package diff

import (
	"fmt"
	"regexp"
	"sort"
	"strings"

	"github.com/hashicorp/nomad/api"
)

// ChangeType mirrors Nomad's diff types.
type ChangeType string

// Change types.
const (
	Added   ChangeType = "Added"
	Deleted ChangeType = "Deleted"
	Edited  ChangeType = "Edited"
)

// Change is one leaf of a plan diff.
type Change struct {
	// Path locates the change, for example
	// "TaskGroups[web].Tasks[api].Config.image".
	Path        string     `json:"path"`
	Type        ChangeType `json:"type"`
	Old         string     `json:"old,omitempty"`
	New         string     `json:"new,omitempty"`
	Annotations []string   `json:"annotations,omitempty"`
}

// Flatten returns the leaf changes of a job diff, ignoring unchanged fields.
func Flatten(d *api.JobDiff) []Change {
	if d == nil || d.Type == "None" {
		return nil
	}
	var out []Change
	walkFields(&out, "", d.Fields)
	walkObjects(&out, "", d.Objects)
	for _, tg := range d.TaskGroups {
		p := fmt.Sprintf("TaskGroups[%s]", tg.Name)
		n := len(out)
		walkFields(&out, p, tg.Fields)
		walkObjects(&out, p, tg.Objects)
		for _, t := range tg.Tasks {
			tp := fmt.Sprintf("%s.Tasks[%s]", p, t.Name)
			tn := len(out)
			walkFields(&out, tp, t.Fields)
			walkObjects(&out, tp, t.Objects)
			if len(out) == tn && isStructural(t.Type) {
				out = append(out, Change{Path: tp, Type: ChangeType(t.Type), Annotations: t.Annotations})
			}
		}
		if len(out) == n && isStructural(tg.Type) {
			out = append(out, Change{Path: p, Type: ChangeType(tg.Type)})
		}
	}
	return out
}

func isStructural(t string) bool { return t == "Added" || t == "Deleted" || t == "Edited" }

func walkFields(out *[]Change, prefix string, fields []*api.FieldDiff) {
	for _, f := range fields {
		if f.Type == "None" {
			continue
		}
		*out = append(*out, Change{
			Path:        join(prefix, f.Name),
			Type:        ChangeType(f.Type),
			Old:         f.Old,
			New:         f.New,
			Annotations: f.Annotations,
		})
	}
}

func walkObjects(out *[]Change, prefix string, objects []*api.ObjectDiff) {
	for _, o := range objects {
		if o.Type == "None" {
			continue
		}
		p := join(prefix, o.Name)
		n := len(*out)
		walkFields(out, p, o.Fields)
		walkObjects(out, p, o.Objects)
		if len(*out) == n {
			*out = append(*out, Change{Path: p, Type: ChangeType(o.Type)})
		}
	}
}

func join(prefix, name string) string {
	if prefix == "" {
		return name
	}
	return prefix + "." + name
}

// Matcher filters changes with ignore patterns. A pattern is a change path
// where "*" matches any single name, for example "TaskGroups[*].Count".
type Matcher struct {
	res []*regexp.Regexp
}

// NewMatcher compiles ignore patterns.
func NewMatcher(patterns []string) *Matcher {
	m := &Matcher{}
	for _, p := range patterns {
		quoted := regexp.QuoteMeta(p)
		quoted = strings.ReplaceAll(quoted, `\*`, `[^.\[\]]*`)
		// A pattern also matches everything below it.
		m.res = append(m.res, regexp.MustCompile(`^`+quoted+`(\..*|\[.*)?$`))
	}
	return m
}

// Ignored reports whether a change path matches an ignore pattern.
func (m *Matcher) Ignored(path string) bool {
	if m == nil {
		return false
	}
	for _, re := range m.res {
		if re.MatchString(path) {
			return true
		}
	}
	return false
}

// Filter returns the changes that are not ignored.
func (m *Matcher) Filter(changes []Change) []Change {
	if m == nil || len(m.res) == 0 {
		return changes
	}
	var out []Change
	for _, c := range changes {
		if !m.Ignored(c.Path) {
			out = append(out, c)
		}
	}
	return out
}

// IgnoresCount reports whether task group counts are ignored, in which case
// registrations must preserve the counts currently set in Nomad.
func (m *Matcher) IgnoresCount() bool {
	return m.Ignored("TaskGroups[x].Count")
}

// Impact summarizes what Nomad will do to allocations, as computed by the
// plan, in plain words.
func Impact(ann *api.PlanAnnotations) []string {
	if ann == nil {
		return nil
	}
	groups := make([]string, 0, len(ann.DesiredTGUpdates))
	for g := range ann.DesiredTGUpdates {
		groups = append(groups, g)
	}
	sort.Strings(groups)
	var out []string
	for _, g := range groups {
		u := ann.DesiredTGUpdates[g]
		if u == nil {
			continue
		}
		var parts []string
		add := func(n uint64, singular, plural string) {
			switch {
			case n == 1:
				parts = append(parts, "1 "+singular)
			case n > 1:
				parts = append(parts, fmt.Sprintf("%d %s", n, plural))
			}
		}
		add(u.Place, "allocation to start", "allocations to start")
		add(u.DestructiveUpdate, "allocation to replace", "allocations to replace")
		add(u.InPlaceUpdate, "allocation updated in place", "allocations updated in place")
		add(u.Canary, "canary to start", "canaries to start")
		add(u.Stop, "allocation to stop", "allocations to stop")
		add(u.Migrate, "allocation to migrate", "allocations to migrate")
		if len(parts) > 0 {
			out = append(out, fmt.Sprintf("%s: %s", g, strings.Join(parts, ", ")))
		}
	}
	return out
}

// PlacementFailures explains why some allocations cannot be placed.
func PlacementFailures(failed map[string]*api.AllocationMetric) []string {
	groups := make([]string, 0, len(failed))
	for g := range failed {
		groups = append(groups, g)
	}
	sort.Strings(groups)
	var out []string
	for _, g := range groups {
		m := failed[g]
		if m == nil {
			continue
		}
		var reasons []string
		for c, n := range m.ConstraintFiltered {
			reasons = append(reasons, fmt.Sprintf("constraint %s filtered %d node(s)", c, n))
		}
		for d, n := range m.DimensionExhausted {
			reasons = append(reasons, fmt.Sprintf("not enough %s on %d node(s)", d, n))
		}
		for c, n := range m.ClassFiltered {
			reasons = append(reasons, fmt.Sprintf("node class %s filtered %d node(s)", c, n))
		}
		sort.Strings(reasons)
		msg := fmt.Sprintf("%s: cannot place %d allocation(s)", g, m.CoalescedFailures+1)
		if m.NodesEvaluated == 0 {
			msg += " — no eligible node in the target datacenters/node pool"
		} else if len(reasons) > 0 {
			msg += " — " + strings.Join(reasons, "; ")
		}
		out = append(out, msg)
	}
	return out
}
