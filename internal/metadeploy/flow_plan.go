package metadeploy

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"salescompel/internal/flow"
	"salescompel/internal/mdapi"
	"salescompel/internal/metadata"
)

// Both projection and validation use the same numbering and replacement rules.
func (st *flowState) versionNumber(base string, n int, content []byte) (int, bool, error) {
	latest := st.latest()
	if n == 0 {
		if latest > 0 && bytes.Equal(st.versions[latest], content) {
			return latest, false, nil
		}
		return latest + 1, true, nil
	}
	if n == latest+1 {
		return n, true, nil
	}
	if !st.has(n) {
		return 0, false, fmt.Errorf("Version %d of flow %s can't be deployed: the next version number is %d.", n, base, latest+1)
	}
	if bytes.Equal(st.versions[n], content) {
		return n, false, nil
	}
	if st.active == n {
		return 0, false, fmt.Errorf("Version %d of flow %s is active and can't be replaced.", n, base)
	}
	if count := st.waiting[n]; count > 0 {
		return 0, false, errors.New(waitingProblem(base, n, count, "replaced"))
	}
	return n, true, nil
}

// Project version writes before validation mutates the snapshot. A refused
// activation leaves the preceding active version available to its callers.
func (s *Snapshot) planFlows(ctx context.Context, cs []mdapi.Component) error {
	var err error
	s.targetPlan, err = projectFlowFiles(cs, s.Files, s.flowDefinitions, func(base string) (*flowState, error) { return s.flowState(ctx, base) })
	return err
}

func projectFlowFiles(cs []mdapi.Component, files map[string][]byte, definitions map[string]bool, initial func(string) (*flowState, error)) (map[string][]flow.TargetVersion, error) {
	plan := map[string][]flow.TargetVersion{}
	type projection struct {
		flowState
		candidates []flow.TargetVersion
	}
	states := map[string]*projection{}
	for _, c := range cs {
		if c.Type != "Flow" && c.Type != "FlowDefinition" {
			continue
		}
		base, n := c.FullName, 0
		if c.Type == "Flow" {
			base, n = FlowName(base)
		}
		key := strings.ToLower(base)
		st := states[key]
		if st == nil {
			stored, err := initial(base)
			if err != nil {
				return nil, err
			}
			st = &projection{flowState: *stored}
			st.versions = maps.Clone(stored.versions)
			if st.active != 0 {
				st.candidates = append(st.candidates, flow.TargetVersion{Content: st.versions[st.active], Active: true})
			}
			states[key] = st
		}
		content := files[c.FileName]
		if c.Type == "Flow" {
			n, _, err := st.versionNumber(base, n, content)
			if err != nil {
				continue
			}
			st.versions[n] = content
			if p, err := flow.Parse(content); !definitions[key] && err == nil && p.Status == "Active" {
				st.candidates = append(st.candidates, flow.TargetVersion{Content: content, Activate: true})
			}
		} else {
			d, err := flow.ParseDefinition(content)
			if err != nil {
				continue
			}
			switch {
			case d.ActiveVersionNumber == nil || *d.ActiveVersionNumber == 0:
				st.candidates = nil
			case st.has(*d.ActiveVersionNumber):
				st.candidates = append(st.candidates, flow.TargetVersion{Content: st.versions[*d.ActiveVersionNumber], Activate: true})
			}
		}
	}
	for key, st := range states {
		slices.Reverse(st.candidates)
		if len(st.candidates) == 0 && st.latest() != 0 {
			st.candidates = []flow.TargetVersion{{Content: st.versions[st.latest()]}}
		}
		plan[key] = st.candidates
	}
	return plan, nil
}

func (s *Snapshot) plannedTargets(ctx context.Context, names []string) (map[string]flow.Target, error) {
	return s.targetResolver(ctx).Targets(names)
}

func (s *Snapshot) targetResolver(ctx context.Context) *flow.TargetResolver {
	load := func(key string) ([]flow.TargetVersion, error) {
		if vs, ok := s.targetPlan[key]; ok {
			return vs, nil
		}
		st, err := s.flowState(ctx, key)
		if err != nil || len(st.versions) == 0 {
			return nil, err
		}
		n := st.active
		if n == 0 {
			n = st.latest()
		}
		return []flow.TargetVersion{{Content: st.versions[n], Active: st.active != 0}}, nil
	}
	return flow.NewTargetResolver(&s.Snapshot, load, nil)
}

func (s *Snapshot) trustedFlows() map[string]bool {
	names := maps.Clone(s.deployingFlows)
	maps.Copy(names, s.flowDefinitions)
	return names
}

func (s *Snapshot) checkFlowTargets(ctx context.Context, c *Checked) error {
	cp := c.Component
	content := s.Files[cp.FileName]
	if cp.Type == "FlowDefinition" {
		d, err := flow.ParseDefinition(content)
		if err != nil || d.ActiveVersionNumber == nil || *d.ActiveVersionNumber == 0 {
			return nil
		}
		st, err := s.flowState(ctx, cp.FullName)
		if err != nil {
			return err
		}
		content = st.versions[*d.ActiveVersionNumber]
	} else if cp.Node == nil || cp.Node.Value("status") != "Active" {
		return nil
	}
	c.FlowContent = content
	c.Catalog = &s.Snapshot
	g, r := flow.Compile(&s.Snapshot, content)
	if !r.Supported {
		return nil
	}
	var err error
	self := cp.FullName
	if cp.Type == "Flow" {
		self, _ = FlowName(self)
	}
	c.FlowTargets, err = s.targetsForGraph(ctx, g, self)
	return err
}

// A process version that would replace an active version must take its
// own place in the graph while its launch targets are checked.
func (s *Snapshot) targetsForGraph(ctx context.Context, g *flow.Graph, self string) (map[string]flow.Target, error) {
	if g.IsProcess() {
		return s.targetResolver(ctx).GraphTargets(g, self)
	}
	return s.plannedTargets(ctx, g.TargetNames())
}

// Keep each flow's version writes and definition together, moving launch
// targets ahead of the processes that need them in the apply transaction.
func orderLaunches(ops []operation, depends map[string][]string) {
	if len(depends) == 0 {
		return
	}
	byName := map[string][]operation{}
	var slots []int
	var names []string
	for i, op := range ops {
		if op.deletion || op.c.Type != "Flow" && op.c.Type != "FlowDefinition" {
			continue
		}
		name := op.c.FullName
		if op.c.Type == "Flow" {
			name, _ = FlowName(name)
		}
		key := strings.ToLower(name)
		if len(byName[key]) == 0 {
			names = append(names, key)
		}
		byName[key] = append(byName[key], op)
		slots = append(slots, i)
	}
	seen := map[string]bool{}
	var order func(string)
	order = func(key string) {
		if seen[key] {
			return
		}
		seen[key] = true
		for _, child := range depends[key] {
			order(child)
		}
		for _, op := range byName[key] {
			ops[slots[0]] = op
			slots = slots[1:]
		}
	}
	for _, key := range names {
		order(key)
	}
}

// ImportFlowTargets projects an archive-only CheckResult, for callers without
// a deploy transaction. Engine.Check also supplies each graph's exact targets
// when the archive refers to numbered versions of already stored flows.
func (r CheckResult) ImportFlowTargets(snap *metadata.Snapshot) (map[string]flow.Target, map[string]bool) {
	var cs []mdapi.Component
	files := maps.Clone(r.Files)
	if files == nil {
		files = map[string][]byte{}
	}
	defined := map[string]bool{}
	unread := map[string]bool{}
	for _, c := range r.Components {
		cp := c.Component
		switch cp.Type {
		case "FlowDefinition":
			defined[strings.ToLower(cp.FullName)] = true
			if files[cp.FileName] == nil && cp.Node != nil {
				files[cp.FileName] = cp.Node.Marshal()
			}
		case "Flow":
			if _, err := flow.Parse(files[cp.FileName]); err != nil {
				base, _ := FlowName(cp.FullName)
				unread[strings.ToLower(base)] = true
			}
		default:
			continue
		}
		cs = append(cs, cp)
	}
	// Everything needed for the projection is already in memory.
	plan, _ := projectFlowFiles(cs, files, defined, func(string) (*flowState, error) { return &flowState{versions: map[int][]byte{}}, nil })
	resolver := flow.NewTargetResolver(snap, func(key string) ([]flow.TargetVersion, error) { return plan[key], nil }, nil)
	names := slices.Sorted(maps.Keys(plan))
	for key, t := range r.StoredFlows {
		if vs := plan[key]; len(vs) == 0 || (!vs[0].Active && !vs[0].Activate && t.Active && !defined[key]) {
			resolver.SetKnown(key, t)
			names = append(names, key)
		}
	}
	targets, _ := resolver.Targets(names)
	return targets, unread
}
