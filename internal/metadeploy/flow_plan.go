package metadeploy

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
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

// flowPlans says what each flow of the package will be after the deploy. It is
// the only place that decides activations: validation reports its decisions.
type flowPlans struct {
	flows       map[string]*flowPlan // by lower-case name
	files       map[string][]byte
	definitions map[string]bool
	stored      flow.TargetLoader // flows outside the package
	resolver    *flow.TargetResolver
	// decisions holds, by component, the checks of requested activations.
	decisions map[string]flow.Target
}

// flowPlan starts as the stored flow. settle moves it to its final state.
type flowPlan struct {
	flowState
	components []mdapi.Component
}

// planFlows takes the flows as they are before validation changes the snapshot.
func (s *Snapshot) planFlows(ctx context.Context, cs []mdapi.Component) error {
	stored := func(key string, check flow.TargetCheck) (flow.Target, bool, error) {
		st, err := s.flowState(ctx, key)
		if err != nil || len(st.versions) == 0 {
			return flow.Target{}, false, err
		}
		t, err := st.target(check)
		return t, true, err
	}
	p, err := newFlowPlans(&s.Snapshot, cs, s.Files, s.deployingFlows, s.flowDefinitions, stored, func(base string) (*flowState, error) { return s.flowState(ctx, base) })
	s.plans = p
	return err
}

func newFlowPlans(snap *metadata.Snapshot, cs []mdapi.Component, files map[string][]byte, trusted, definitions map[string]bool, stored flow.TargetLoader, initial func(string) (*flowState, error)) (*flowPlans, error) {
	p := &flowPlans{flows: map[string]*flowPlan{}, files: files, definitions: definitions, stored: stored, decisions: map[string]flow.Target{}}
	p.resolver = flow.NewPlannedResolver(snap, p.load, trusted)
	for _, c := range cs {
		if c.Type != "Flow" && c.Type != "FlowDefinition" {
			continue
		}
		base := c.FullName
		if c.Type == "Flow" {
			base, _ = FlowName(base)
		}
		key := strings.ToLower(base)
		if p.flows[key] == nil {
			st, err := initial(base)
			if err != nil {
				return nil, err
			}
			f := &flowPlan{flowState: *st}
			f.versions = maps.Clone(st.versions)
			p.flows[key] = f
		}
		p.flows[key].components = append(p.flows[key].components, c)
	}
	return p, nil
}

func (p *flowPlans) load(key string, check flow.TargetCheck) (flow.Target, bool, error) {
	f := p.flows[key]
	if f == nil {
		return p.stored(key, check)
	}
	return p.settle(key, f, check)
}

// target checks the active version, or describes the latest one.
func (st *flowState) target(check flow.TargetCheck) (flow.Target, error) {
	if st.active == 0 {
		return flow.DescribeTarget(st.versions[st.latest()]), nil
	}
	t, err := check(st.versions[st.active])
	t.Active = true
	return t, err
}

// settle makes the writes and activations of one flow in the order validation
// makes them. A refused activation leaves the preceding version active.
func (p *flowPlans) settle(key string, f *flowPlan, check flow.TargetCheck) (flow.Target, bool, error) {
	var last *flow.Target // the last decision about a version that could be the final one
	request := func(c mdapi.Component, n int) error {
		if f.active == n {
			return nil
		}
		t, err := check(f.versions[n])
		if err != nil {
			return err
		}
		if t.Problem == "" {
			t.Active, f.active = true, n
			last = &t
		} else if f.active == 0 {
			last = &t
		}
		p.decisions[storedKey(c)] = t
		return nil
	}
	for _, c := range f.components {
		content := p.files[c.FileName]
		if c.Type == "Flow" {
			base, n := FlowName(c.FullName)
			n, _, err := f.versionNumber(base, n, content)
			if err != nil {
				continue
			}
			f.versions[n] = content
			if declared, err := flow.Parse(content); !p.definitions[key] && err == nil && declared.Status == "Active" {
				if err := request(c, n); err != nil {
					return flow.Target{}, false, err
				}
			}
			continue
		}
		d, err := flow.ParseDefinition(content)
		if err != nil {
			continue
		}
		switch n := d.ActiveVersionNumber; {
		case n == nil || *n == 0:
			f.active, last = 0, nil
		case f.has(*n):
			if err := request(c, *n); err != nil {
				return flow.Target{}, false, err
			}
		}
	}
	if last != nil {
		return *last, true, nil
	}
	if len(f.versions) == 0 {
		return flow.Target{}, false, nil
	}
	t, err := f.target(check)
	return t, true, err
}

// decision is the check of the activation that component c of flow name asks for.
func (p *flowPlans) decision(c mdapi.Component, name string) (flow.Target, bool, error) {
	_, err := p.resolver.Targets([]string{name})
	t, ok := p.decisions[storedKey(c)]
	return t, ok, err
}

// calls checks a version that the package doesn't ask to activate, such as one
// that is active already. A process takes its own place in the cycle check, so
// it can't use what the plan's resolver found with another version there.
func (p *flowPlans) calls(snap *metadata.Snapshot, g *flow.Graph, self string) (map[string]flow.Target, error) {
	if !g.IsProcess() {
		return p.resolver.Targets(g.TargetNames())
	}
	final := func(key string, check flow.TargetCheck) (flow.Target, bool, error) {
		f := p.flows[key]
		if f == nil {
			return p.stored(key, check)
		}
		settled, err := p.resolver.Targets([]string{key})
		if t, ok := settled[key]; err != nil || !ok || !t.Active {
			return t, ok, err
		}
		t, err := f.target(check)
		return t, true, err
	}
	return flow.NewPlannedResolver(snap, final, nil).GraphTargets(g, self)
}

func (s *Snapshot) trustedFlows() map[string]bool {
	names := maps.Clone(s.deployingFlows)
	maps.Copy(names, s.flowDefinitions)
	return names
}

// checkFlowTargets describes for the dry run the version that c asks to activate.
func (s *Snapshot) checkFlowTargets(ctx context.Context, c *Checked) error {
	cp := c.Component
	content := s.Files[cp.FileName]
	self := cp.FullName
	if cp.Type == "FlowDefinition" {
		d, err := flow.ParseDefinition(content)
		if err != nil || d.ActiveVersionNumber == nil || *d.ActiveVersionNumber == 0 {
			return nil
		}
		st, err := s.flowState(ctx, cp.FullName)
		if err != nil {
			return err
		}
		if !st.has(*d.ActiveVersionNumber) {
			c.MissingVersion = *d.ActiveVersionNumber
			return nil
		}
		content = st.versions[*d.ActiveVersionNumber]
	} else if cp.Node == nil || cp.Node.Value("status") != "Active" {
		return nil
	} else {
		self, _ = FlowName(self)
	}
	c.FlowContent = content
	c.Catalog = &s.Snapshot
	t, ok, err := s.plans.decision(cp, self)
	if err != nil {
		return err
	}
	if ok {
		c.FlowTargets = t.Calls
		return nil
	}
	g, r := flow.Compile(&s.Snapshot, content)
	if !r.Supported {
		return nil
	}
	c.FlowTargets, err = s.plans.calls(&s.Snapshot, g, self)
	return err
}

// Keep each flow's version writes and definition together, moving launch
// targets ahead of the processes that need them in the apply transaction. It
// also marks those processes for recheckLaunches.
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
		if len(depends[key]) > 0 {
			op.launches = name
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

// recheckLaunches checks the processes this deploy activated against the active
// versions it leaves. Validation foresaw them, but a flow can be activated or
// deactivated between the two, and a later deletion can break a target.
func recheckLaunches(ctx context.Context, tx pgx.Tx, ops []operation) error {
	var names []string
	for _, op := range ops {
		if op.launches != "" && !slices.Contains(names, op.launches) {
			names = append(names, op.launches)
		}
	}
	name, reasons, err := flow.CheckActiveLaunches(ctx, tx, names)
	if err == nil && len(reasons) > 0 {
		err = fmt.Errorf("the process %s can't be activated by this deploy. %s", name, summary(reasons))
	}
	return err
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
	stored := func(key string, _ flow.TargetCheck) (flow.Target, bool, error) {
		t, ok := r.StoredFlows[key]
		return t, ok, nil
	}
	// Everything needed for the plans is already in memory.
	plans, _ := newFlowPlans(snap, cs, files, nil, defined, stored, func(string) (*flowState, error) { return &flowState{versions: map[int][]byte{}}, nil })
	targets, _ := plans.resolver.Targets(slices.Collect(maps.Keys(plans.flows)))
	for key, t := range r.StoredFlows {
		if planned, ok := targets[key]; !ok || t.Active && !planned.Active && planned.Reasons == nil && !defined[key] {
			targets[key] = t
		}
	}
	return targets, unread
}
