package flow

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"salescompel/internal/metadata"
)

// TargetCheck checks a version of the flow being loaded against the catalog
// and the flows it calls. Problem says why it can't be activated.
type TargetCheck func(content []byte) (Target, error)

// TargetLoader picks the version a call of the named flow would reach, and
// says whether it is active.
type TargetLoader func(name string, check TargetCheck) (Target, bool, error)

// TargetResolver checks active versions and their callees against one catalog.
type TargetResolver struct {
	catalog *metadata.Snapshot
	load    TargetLoader
	trusted map[string]bool
	planned bool
	cache   map[string]Target
	missing map[string]bool
	stack   []*targetFrame
}

// A frame checks one version. Mark every launch in a cycle before trying
// another version: an old active version mustn't mask a cyclic replacement.
type targetFrame struct {
	name   string
	target Target
	launch string
	cycles map[string]bool
}

// NewTargetResolver doesn't load the trusted flows: a deploy is still writing them.
func NewTargetResolver(catalog *metadata.Snapshot, load TargetLoader, trusted map[string]bool) *TargetResolver {
	return &TargetResolver{catalog: catalog, load: load, trusted: trusted, cache: map[string]Target{}, missing: map[string]bool{}}
}

// NewPlannedResolver is for a loader that knows the trusted flows as they will
// be after the deploy.
func NewPlannedResolver(catalog *metadata.Snapshot, load TargetLoader, trusted map[string]bool) *TargetResolver {
	r := NewTargetResolver(catalog, load, trusted)
	r.planned = true
	return r
}

func (r *TargetResolver) Targets(names []string) (map[string]Target, error) {
	out := map[string]Target{}
	for _, name := range names {
		key := strings.ToLower(name)
		t, ok, err := r.resolve(key)
		if err != nil {
			return nil, err
		}
		if ok {
			t.Broken = r.brokenCall(key, t, map[string]bool{})
			out[key] = t
		}
	}
	return out, nil
}

// GraphTargets includes the version being activated in the cycle check.
func (r *TargetResolver) GraphTargets(g *Graph, self string) (map[string]Target, error) {
	f := &targetFrame{name: strings.ToLower(self), target: Target{ProcessType: g.ProcessType, TriggerType: g.TriggerType, Active: true}, cycles: map[string]bool{}}
	r.stack = append(r.stack, f)
	defer func() { r.stack = r.stack[:len(r.stack)-1] }()
	targets := map[string]Target{}
	for _, name := range slices.Sorted(maps.Keys(g.Nodes)) {
		op := g.Nodes[name].Subflow
		if op == nil {
			continue
		}
		key := strings.ToLower(op.Flow)
		if r.trusted[key] && !r.planned {
			continue
		}
		f.launch = ""
		if op.Launch {
			f.launch = key
		}
		t, ok, err := r.resolve(key)
		if err != nil {
			return nil, err
		}
		if ok {
			if op.Launch {
				t.Broken = r.brokenCall(key, t, map[string]bool{})
			}
			targets[key] = t
		}
	}
	for key := range f.cycles {
		t := targets[key]
		t.Problem = "Process launch cycles are not allowed."
		targets[key] = t
	}
	return targets, nil
}

// brokenCall says which call, at any depth, makes an active flow fail when a
// process launches it. Activating that flow alone allows such calls (Plan 71),
// but the launch would fail the save. An inactive subflow counts: it runs only
// for administrators.
func (r *TargetResolver) brokenCall(key string, t Target, seen map[string]bool) string {
	if seen[key] || t.Graph == nil || !t.Active || t.Problem != "" {
		return ""
	}
	seen[key] = true
	trusted := r.trusted
	if r.planned {
		trusted = nil
	}
	calls := map[string]Target{}
	for _, name := range t.Graph.TargetNames() {
		if c, ok := r.known(name); ok {
			calls[name] = c
		}
	}
	if reasons := TargetReasons(t.Graph, key, calls, trusted); len(reasons) > 0 {
		return reasons[0].Message
	}
	for _, node := range slices.Sorted(maps.Keys(t.Graph.Nodes)) {
		op := t.Graph.Nodes[node].Subflow
		if op == nil {
			continue
		}
		name := strings.ToLower(op.Flow)
		c, ok := calls[name]
		switch {
		case !ok:
			continue
		case !c.Active && c.Problem == "":
			return fmt.Sprintf("%s (Subflow) - The flow %s isn't active.", node, op.Flow)
		case c.Problem != "":
			return fmt.Sprintf("%s (Subflow) - The flow %s can't run: %s", node, op.Flow, c.Problem)
		}
		if problem := r.brokenCall(name, c, seen); problem != "" {
			return problem
		}
	}
	return ""
}

func (r *TargetResolver) known(key string) (Target, bool) {
	for _, f := range r.stack {
		if f.name == key {
			return f.target, true
		}
	}
	t, ok := r.cache[key]
	return t, ok
}

func (r *TargetResolver) resolve(key string) (Target, bool, error) {
	for i, f := range r.stack {
		if f.name != key {
			continue
		}
		for _, participant := range r.stack[i:] {
			if participant.launch != "" {
				participant.cycles[participant.launch] = true
			}
		}
		return f.target, true, nil
	}
	if t, ok := r.cache[key]; ok || r.missing[key] {
		return t, ok, nil
	}
	t, found, err := r.load(key, func(content []byte) (Target, error) { return r.check(key, content) })
	if err != nil {
		return Target{}, false, err
	}
	if !found {
		r.missing[key] = true
		return Target{}, false, nil
	}
	r.cache[key] = t
	return t, true, nil
}

func (r *TargetResolver) check(key string, content []byte) (Target, error) {
	t := DescribeTarget(content)
	g, report := Compile(r.catalog, content)
	if report.Supported {
		var err error
		if t.Calls, err = r.GraphTargets(g, key); err != nil {
			return Target{}, err
		}
		t.Graph = g
		report.Reasons = TargetReasons(g, key, t.Calls, r.trusted)
	}
	t.Reasons = report.Reasons
	if len(t.Reasons) > 0 {
		t.Problem = t.Reasons[0].Message
	}
	return t, nil
}

// DescribeTarget reads the type of a version that isn't active.
func DescribeTarget(content []byte) Target {
	p, err := Parse(content)
	t := Target{ProcessType: p.ProcessType, TriggerType: p.TriggerType, RecordTriggerType: p.RecordTriggerType}
	if err != nil {
		t.Problem = err.Error()
	}
	return t
}
