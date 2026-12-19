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
	// Plan 82: territory models, types and territories match by DeveloperName.
	naturalKeyObjects = []string{"RecordType", "Profile", "UserRole", "Group", "Pricebook2", "LeadStatus", "OpportunityStage", "Territory2Model", "Territory2Type", "Territory2"}
	// Never a Records step: users load in their own phase, ContentDocument is
	// created by ContentVersion, Organization only supplies the source org.
	// RecentlyViewed and the flow views are read-only views, not data.
	// Assignment rules move as metadata (Plan 76), and so do territory
	// assignment rules, their items and their territory links (Plan 82).
	skipObjects = []string{"Organization", "User", "ContentDocument", "RecentlyViewed", "FlowDefinitionView", "FlowVersionView", "AssignmentRule",
		"ObjectTerritory2AssignmentRule", "ObjectTerritory2AssignmentRuleItem", "RuleTerritory2Association"}
	setupFirst = []string{"CampaignMemberStatus"}
	priority   = []string{"Account", "Contact", "Lead", "Campaign", "Product2", "Pricebook2", "Opportunity"}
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
	// dropped[n][field] marks a nillable lookup left null in pass 1. Edges
	// are dropped only when the load would otherwise stall on a cycle, so a
	// nillable field is deferred only if its target loads later (or is the
	// same object). A polymorphic field is deferred as a whole, once; the
	// ordering edges to its other targets are kept.
	dropped := map[string]map[string]bool{}
	for n := range nodes {
		dropped[n] = map[string]bool{}
	}
	for n, es := range out {
		for _, e := range es {
			if e.to == n && e.nillable {
				dropped[n][e.field] = true
			}
		}
	}
	extraDeps := func(n string) []string {
		var r []string
		for _, x := range extraEdges {
			if x[1] == n && nodes[x[0]] {
				r = append(r, x[0])
			}
		}
		return r
	}
	live := func(n string, done map[string]bool) []edge {
		var r []edge
		for _, e := range out[n] {
			if !dropped[n][e.field] && !done[e.to] {
				r = append(r, e)
			}
		}
		for _, d := range extraDeps(n) {
			if !done[d] {
				r = append(r, edge{to: d})
			}
		}
		return r
	}
	reaches := func(from, to string, done map[string]bool) bool {
		seen := map[string]bool{from: true}
		stack := []string{from}
		for len(stack) > 0 {
			u := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			for _, e := range live(u, done) {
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
	less := func(a, b string) bool {
		if ra, rb := rank(a), rank(b); ra != rb {
			return ra < rb
		}
		return a < b
	}
	done := map[string]bool{}
	for len(done) < len(nodes) {
		var ready, pending []string
		for n := range nodes {
			if done[n] {
				continue
			}
			pending = append(pending, n)
			if len(live(n, done)) == 0 {
				ready = append(ready, n)
			}
		}
		sort.Slice(pending, func(i, j int) bool { return less(pending[i], pending[j]) })
		if len(ready) == 0 {
			broke := false
			for _, n := range pending {
				var fields []string
				for _, e := range live(n, done) {
					if e.nillable && reaches(e.to, n, done) {
						fields = append(fields, e.field)
					}
				}
				if len(fields) > 0 {
					sort.Strings(fields)
					dropped[n][fields[0]] = true
					broke = true
					break
				}
			}
			if !broke {
				var stuck []string
				for _, n := range pending {
					if reaches(n, n, done) {
						stuck = append(stuck, n)
					}
				}
				sort.Strings(stuck)
				return Plan{}, fmt.Errorf("%w: %s", ErrCycleUnbreakable, strings.Join(stuck, ", "))
			}
			continue
		}
		sort.Slice(ready, func(i, j int) bool { return less(ready[i], ready[j]) })
		n := ready[0]
		done[n] = true
		var d []string
		for f := range dropped[n] {
			d = append(d, f)
		}
		sort.Strings(d)
		plan.Records = append(plan.Records, Step{Object: n, Deferred: d})
	}
	return plan, nil
}
