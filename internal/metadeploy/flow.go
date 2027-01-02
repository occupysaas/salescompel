package metadeploy

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/flow"
	"salescompel/internal/mdapi"
)

// flowState is what validate knows of one flow: the stored state, updated by
// the earlier operations of this deploy. Validate decides every refusal and
// every activation from it; apply only writes.
type flowState struct {
	name     string // As stored; for a new flow, as its component names it. Never empty.
	exists   bool
	versions map[int][]byte
	active   int // 0: none
	file     []byte
	// waiting counts, by version, the scheduled actions of a process that
	// haven't run. Such a version can't be deleted or replaced.
	waiting map[int]int
	// runs counts, by version, the screen flow runs that haven't finished. Such
	// a version can't be deleted or replaced either.
	runs map[int]int
}

func (st *flowState) has(n int) bool {
	_, ok := st.versions[n]
	return ok
}

// settle marks a flow left with no versions and no file as gone, as
// flow.dropIfEmpty deletes its row.
func (st *flowState) settle() { st.exists = len(st.versions) > 0 || st.file != nil }

func (st *flowState) latest() int {
	n := 0
	for k := range st.versions {
		n = max(n, k)
	}
	return n
}

func (s *Snapshot) flowState(ctx context.Context, name string) (*flowState, error) {
	key := strings.ToLower(name)
	if st := s.flows[key]; st != nil {
		return st, nil
	}
	d, vs, found, err := flow.Get(ctx, s.Tx, name)
	if err != nil {
		return nil, err
	}
	st := &flowState{name: cmp.Or(d.APIName, name), exists: found, versions: map[int][]byte{}, file: d.DefinitionFile}
	if d.ActiveVersion != nil {
		st.active = *d.ActiveVersion
	}
	process, screens := false, false
	for _, v := range vs {
		st.versions[v.Number] = v.Content
		process = process || v.ProcessType == "Workflow"
		screens = screens || v.ProcessType == "Flow"
	}
	if process {
		if st.waiting, err = flow.WaitingVersions(ctx, s.Tx, name); err != nil {
			return nil, err
		}
	}
	if screens {
		if st.runs, err = flow.SavedRunVersions(ctx, s.Tx, name); err != nil {
			return nil, err
		}
	}
	if s.flows == nil {
		s.flows = map[string]*flowState{}
	}
	s.flows[key] = st
	return st, nil
}

// The pattern of migration 0033: no leading zero, at most nine digits.
var versioned = regexp.MustCompile(`^(.+)-([1-9][0-9]{0,8})$`)

// flowName splits X-n (pre-44.0 naming: version n of X) from a bare X (n 0).
func flowName(fullName string) (string, int, error) {
	m := versioned.FindStringSubmatch(fullName)
	if m == nil {
		return fullName, 0, nil
	}
	n, err := strconv.Atoi(m[2])
	if err != nil || n < 1 {
		return "", 0, fmt.Errorf("%s: invalid flow version number", fullName)
	}
	return m[1], n, nil
}

// FlowName is the flow a Flow component names and its version number, 0 for a
// bare name.
func FlowName(fullName string) (string, int) {
	base, n, err := flowName(fullName)
	if err != nil {
		return fullName, 0
	}
	return base, n
}

// flowLess orders Flow components by base name, then X-n by n, then the
// bare X, so a pre-44.0 package numbers its versions in order.
func flowLess(a, b mdapi.Component) bool {
	key := func(c mdapi.Component) (string, int) {
		base, n, err := flowName(c.FullName)
		if err != nil {
			base, n = c.FullName, 0
		}
		if n == 0 {
			n = int(^uint(0) >> 1)
		}
		return strings.ToLower(base), n
	}
	ba, na := key(a)
	bb, nb := key(b)
	if ba != bb {
		return ba < bb
	}
	return na < nb
}

func warning(c mdapi.Component, text string) mdapi.DeployMessage {
	m := message(c)
	m.ProblemType = "Warning"
	m.Problem = text
	return m
}

// activation decides a request to activate version n. A refusal is a Warning:
// the component is still stored and the deploy succeeds (Q66-03).
func (s *Snapshot) activation(ctx context.Context, c mdapi.Component, name string, st *flowState, n int) ([]mdapi.DeployMessage, bool, error) {
	if st.active == n {
		return nil, false, nil
	}
	if !st.has(n) {
		return []mdapi.DeployMessage{warning(c, fmt.Sprintf("Flow %s: no such version %d; the active version is unchanged.", name, n))}, false, nil
	}
	t, decided, err := s.plans.decision(c, name)
	if err != nil {
		return nil, false, err
	}
	if !decided {
		return nil, false, fmt.Errorf("flow %s: the activation of version %d wasn't planned", name, n)
	}
	if t.Problem != "" {
		return []mdapi.DeployMessage{warning(c, fmt.Sprintf("Version %d of flow %s stays inactive. %s", n, name, summary(t.Reasons)))}, false, nil
	}
	if t.Graph.IsProcess() {
		if deps := t.Graph.TargetNames(); len(deps) > 0 {
			if s.launchDeps == nil {
				s.launchDeps = map[string][]string{}
			}
			key := strings.ToLower(name)
			s.launchDeps[key] = append(s.launchDeps[key], deps...)
		}
	}
	st.active = n
	return nil, true, nil
}

// summary lists the check's reasons, grouped by their message in order.
func summary(reasons []flow.Reason) string {
	var order []string
	parts := map[string][]string{}
	for _, x := range reasons {
		if _, ok := parts[x.Message]; !ok {
			order = append(order, x.Message)
			parts[x.Message] = []string{}
		}
		if x.Element != "" {
			parts[x.Message] = append(parts[x.Message], strings.TrimSpace(x.Element+" "+x.Name))
		}
	}
	var out []string
	for _, m := range order {
		if len(parts[m]) == 0 {
			out = append(out, m+".")
		} else {
			out = append(out, m+": "+strings.Join(parts[m], ", ")+".")
		}
	}
	return strings.Join(out, " ")
}

// flowVersion validates a .flow file. A bare X adds version latest + 1 unless
// the bytes equal the latest version's; X-n creates n = latest + 1, changes
// nothing when its bytes equal version n's (also an active n) or replaces an
// inactive n. <status>Active</status> asks for activation, unless the same
// deploy carries the flow's definition, which wins (D2).
func flowVersion(ctx context.Context, s *Snapshot, c mdapi.Component) ([]mdapi.DeployMessage, *Step) {
	base, n, err := flowName(c.FullName)
	if err != nil {
		return failure(c, err.Error())
	}
	st, err := s.flowState(ctx, base)
	if err != nil {
		return failure(c, err.Error())
	}
	content := s.Files[c.FileName]
	created := !st.exists
	if created {
		st.name = base
	}
	var write func(context.Context, pgx.Tx) error
	bare := n == 0
	n, replace, err := st.versionNumber(base, n, content)
	if err != nil {
		return failure(c, err.Error())
	}
	if replace {
		if bare {
			want := n
			write = func(ctx context.Context, tx pgx.Tx) error {
				got, _, err := flow.AddVersion(ctx, tx, base, content, s.User)
				if err == nil && got != want {
					err = fmt.Errorf("flow %s: stored version %d, validated %d", base, got, want)
				}
				return err
			}
		} else {
			version := n
			write = func(ctx context.Context, tx pgx.Tx) error {
				return usedRefusal(ctx, tx, base, version, "replaced", flow.PutVersion(ctx, tx, base, version, content, s.User))
			}
		}
	}
	if write != nil {
		st.versions[n] = content
		st.exists = true
	}
	ms := info(c)
	activate := false
	if !s.flowDefinitions[strings.ToLower(base)] {
		if p, err := flow.Parse(content); err == nil && p.Status == "Active" {
			var w []mdapi.DeployMessage
			w, activate, err = s.activation(ctx, c, base, st, n)
			if err != nil {
				return failure(c, err.Error())
			}
			ms = append(ms, w...)
		}
	}
	version := n
	return ms, &Step{func(ctx context.Context, tx pgx.Tx) (bool, bool, error) {
		changed, err := applyFlow(ctx, tx, base, write, activate, version, s.trustedFlows())
		return changed, created && changed, err
	}}
}

func applyFlow(ctx context.Context, tx pgx.Tx, name string, write func(context.Context, pgx.Tx) error, activate bool, n int, deploying map[string]bool) (bool, error) {
	changed := false
	if write != nil {
		if err := write(ctx, tx); err != nil {
			return false, err
		}
		changed = true
	}
	if activate {
		r, err := flow.Activate(ctx, tx, name, n, slices.Collect(maps.Keys(deploying))...)
		if err != nil {
			return false, err
		}
		if !r.Supported {
			return false, fmt.Errorf("version %d of flow %s can no longer be activated. %s", n, name, summary(r.Reasons))
		}
		changed = true
	}
	return changed, nil
}

// flowDefinition validates a .flowDefinition file. It is stored as deployed;
// its activeVersionNumber asks for activation of that version, or for
// deactivation when it is 0 or absent.
func flowDefinition(ctx context.Context, s *Snapshot, c mdapi.Component) ([]mdapi.DeployMessage, *Step) {
	content := s.Files[c.FileName]
	d, err := flow.ParseDefinition(content)
	if err != nil {
		return failure(c, "Invalid FlowDefinition: "+err.Error())
	}
	st, err := s.flowState(ctx, c.FullName)
	if err != nil {
		return failure(c, err.Error())
	}
	created, store := st.file == nil, !bytes.Equal(st.file, content)
	st.file, st.exists = content, true
	ms := info(c)
	deactivate, activate, n := false, false, 0
	if d.ActiveVersionNumber == nil || *d.ActiveVersionNumber == 0 {
		deactivate, st.active = st.active != 0, 0
	} else {
		var w []mdapi.DeployMessage
		n = *d.ActiveVersionNumber
		w, activate, err = s.activation(ctx, c, c.FullName, st, n)
		if err != nil {
			return failure(c, err.Error())
		}
		ms = append(ms, w...)
	}
	return ms, &Step{func(ctx context.Context, tx pgx.Tx) (bool, bool, error) {
		changed := false
		if store {
			if err := flow.PutDefinitionFile(ctx, tx, c.FullName, content); err != nil {
				return false, false, err
			}
			changed = true
		}
		if deactivate {
			if err := flow.Deactivate(ctx, tx, c.FullName); err != nil {
				return false, false, err
			}
			changed = true
		}
		ch, err := applyFlow(ctx, tx, c.FullName, nil, activate, n, s.trustedFlows())
		return changed || ch, created, err
	}}
}
