package flow

import (
	"maps"
	"slices"
	"strings"

	"salescompel/internal/metadata"
)

// TargetVersion is an activation candidate. A refused replacement can leave
// an earlier active version callable.
type TargetVersion struct {
	Content  []byte
	Active   bool // Already active in storage.
	Activate bool // Requested by the deploy.
}

// TargetLoader supplies candidates in descending activation priority.
type TargetLoader func(name string) ([]TargetVersion, error)

// TargetResolver checks active versions and their callees against one catalog.
type TargetResolver struct {
	catalog *metadata.Snapshot
	load    TargetLoader
	trusted map[string]bool
	cache   map[string]Target
	missing map[string]bool
	stack   []*targetFrame
}

// A frame checks one version. Mark every launch in a cycle before trying
// fallback versions: an old active version mustn't mask a cyclic replacement.
type targetFrame struct {
	name   string
	target Target
	launch string
	cycles map[string]bool
}

func NewTargetResolver(catalog *metadata.Snapshot, load TargetLoader, trusted map[string]bool) *TargetResolver {
	return &TargetResolver{catalog: catalog, load: load, trusted: trusted, cache: map[string]Target{}, missing: map[string]bool{}}
}

// SetKnown supplies a target already checked against the catalog.
func (r *TargetResolver) SetKnown(name string, t Target) { r.cache[name] = t }

func (r *TargetResolver) Targets(names []string) (map[string]Target, error) {
	out := map[string]Target{}
	for _, name := range names {
		key := strings.ToLower(name)
		t, ok, err := r.resolve(key)
		if err != nil {
			return nil, err
		}
		if ok {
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
		if r.trusted[key] {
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
	versions, err := r.load(key)
	if err != nil {
		return Target{}, false, err
	}
	if len(versions) == 0 {
		r.missing[key] = true
		return Target{}, false, nil
	}
	var selected Target
	for i, v := range versions {
		p, err := Parse(v.Content)
		t := Target{ProcessType: p.ProcessType, TriggerType: p.TriggerType, RecordTriggerType: p.RecordTriggerType, Active: v.Active}
		if err != nil {
			t.Problem = err.Error()
		} else if v.Active || v.Activate {
			g, report := Compile(r.catalog, v.Content)
			if report.Supported {
				deps, err := r.GraphTargets(g, key)
				if err != nil {
					return Target{}, false, err
				}
				report.Reasons = TargetReasons(g, key, deps, r.trusted)
			}
			if len(report.Reasons) > 0 {
				t.Problem = report.Reasons[0].Message
			} else {
				t.Active = true
			}
		}
		if i == 0 || t.Active && t.Problem == "" {
			selected = t
		}
		if t.Problem == "" {
			break
		}
	}
	r.cache[key] = selected
	return selected, true, nil
}
