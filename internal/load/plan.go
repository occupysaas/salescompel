// Package load plans and runs a data load into a tenant.
package load

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"salescompel/internal/metadata"
)

// ErrCycleUnbreakable means required references close a cycle.
var ErrCycleUnbreakable = errors.New("load: cycle with no nillable lookup")

// Step loads one object's records. Deferred fields are left null in pass 1
// and set in the references phase.
type Step struct {
	Object   string
	Deferred []string
}

// Plan is the load order. Records load in order; Files and NaturalKey objects
// have their own phases and never appear in Records.
type Plan struct {
	Records    []Step
	Files      []string
	NaturalKey []string
}

var (
	fileObjects = []string{"Attachment", "ContentVersion", "ContentDocumentLink"}
	// Pricebook2 is here for the standard price book mapping; its other rows
	// still load as records.
	naturalKeyObjects = []string{"RecordType", "Profile", "UserRole", "Group", "Pricebook2", "LeadStatus", "OpportunityStage"}
	// Never a Records step: users load in their own phase, ContentDocument is
	// created by ContentVersion, Organization only supplies the source org.
	skipObjects = []string{"Organization", "User", "ContentDocument"}
	setupFirst  = []string{"CampaignMemberStatus"}
	priority    = []string{"Account", "Contact", "Lead", "Campaign", "Product2", "Pricebook2", "Opportunity"}
	// extraEdges are ordering rules no lookup expresses: {before, after}.
	// Members reference campaign statuses by label.
	extraEdges  = [][2]string{{"CampaignMemberStatus", "CampaignMember"}}
	auditFields = map[string]bool{"OwnerId": true, "CreatedById": true, "LastModifiedById": true}
	userTargets = map[string]bool{"User": true, "Group": true}
)

func in(list []string, name string) bool {
	for _, s := range list {
		if s == name {
			return true
		}
	}
	return false
}

func rank(name string) int {
	for i, s := range setupFirst {
		if s == name {
			return i
		}
	}
	for i, s := range priority {
		if s == name {
			return len(setupFirst) + i
		}
	}
	return len(setupFirst) + len(priority)
}

type edge struct {
	to       string
	field    string
	nillable bool
}

// BuildPlan orders the input's objects for loading. Objects missing from the
// catalog are left out.
func BuildPlan(cat metadata.Snapshot, objects []string) (Plan, error) {
	present := map[string]metadata.Object{}
	for _, n := range objects {
		if o, err := cat.Object(n); err == nil {
			present[o.Name] = o
		}
	}
	var plan Plan
	for _, n := range fileObjects {
		if _, ok := present[n]; ok {
			plan.Files = append(plan.Files, n)
		}
	}
	for _, n := range naturalKeyObjects {
		if _, ok := present[n]; ok {
			plan.NaturalKey = append(plan.NaturalKey, n)
		}
	}
	nodes := map[string]bool{}
	for n := range present {
		if in(fileObjects, n) || in(skipObjects, n) || (in(naturalKeyObjects, n) && n != "Pricebook2") {
			continue
		}
		nodes[n] = true
	}
	out := map[string][]edge{}
	for n := range nodes {
		for _, f := range present[n].Fields {
			if auditFields[f.Name] {
				continue
			}
			for _, t := range f.ReferenceTo {
				if userTargets[t] {
					continue
				}
				if c, err := cat.Object(t); err == nil && nodes[c.Name] {
					out[n] = append(out[n], edge{c.Name, f.Name, f.Nillable})
				}
			}
		}
	}
	reach := func(from, to string) bool {
		seen := map[string]bool{from: true}
		stack := []string{from}
		for len(stack) > 0 {
			u := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			for _, e := range out[u] {
				if e.to == to {
					return true
				}
				if !seen[e.to] {
					seen[e.to] = true
					stack = append(stack, e.to)
				}
			}
		}
		return false
	}
	deferred := map[string][]string{}
	deps := map[string]map[string]bool{}
	for n := range nodes {
		deps[n] = map[string]bool{}
	}
	for n, es := range out {
		for _, e := range es {
			if e.nillable && reach(e.to, n) {
				deferred[n] = append(deferred[n], e.field)
				continue
			}
			deps[n][e.to] = true
		}
	}
	for _, x := range extraEdges {
		if nodes[x[0]] && nodes[x[1]] {
			deps[x[1]][x[0]] = true
		}
	}
	done := map[string]bool{}
	for len(done) < len(nodes) {
		var ready []string
		for n := range nodes {
			if done[n] {
				continue
			}
			ok := true
			for d := range deps[n] {
				if !done[d] {
					ok = false
					break
				}
			}
			if ok {
				ready = append(ready, n)
			}
		}
		if len(ready) == 0 {
			var stuck []string
			for n := range nodes {
				if !done[n] && reach2(deps, n) {
					stuck = append(stuck, n)
				}
			}
			sort.Strings(stuck)
			return Plan{}, fmt.Errorf("%w: %s", ErrCycleUnbreakable, strings.Join(stuck, ", "))
		}
		sort.Slice(ready, func(i, j int) bool {
			ri, rj := rank(ready[i]), rank(ready[j])
			if ri != rj {
				return ri < rj
			}
			return ready[i] < ready[j]
		})
		n := ready[0]
		done[n] = true
		d := deferred[n]
		sort.Strings(d)
		plan.Records = append(plan.Records, Step{Object: n, Deferred: d})
	}
	return plan, nil
}

// reach2 reports whether n lies on a cycle of deps.
func reach2(deps map[string]map[string]bool, n string) bool {
	seen := map[string]bool{}
	stack := []string{n}
	for len(stack) > 0 {
		u := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for d := range deps[u] {
			if d == n {
				return true
			}
			if !seen[d] {
				seen[d] = true
				stack = append(stack, d)
			}
		}
	}
	return false
}
