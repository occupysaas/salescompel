package flow

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
)

// Target describes the version a subflow or process launch would call.
type Target struct {
	ProcessType, TriggerType, RecordTriggerType string
	Active                                      bool
	Problem                                     string // why it can't be activated
	Broken                                      string // why a launch fails although it is active
	// Set for a version that was checked: every reason behind Problem, its
	// graph, and the flows it calls by lower-case name.
	Reasons []Reason
	Graph   *Graph
	Calls   map[string]Target
}

func (t Target) callable() bool {
	return t.ProcessType == "AutoLaunchedFlow" && t.TriggerType == "" && t.RecordTriggerType == ""
}

// CheckTargets validates named subflows against their active or latest version.
// The package owns the eventual contents of targets deployed alongside self.
func CheckTargets(ctx context.Context, tx pgx.Tx, g *Graph, self string, deploying map[string]bool) ([]Reason, error) {
	names := g.TargetNames()
	if len(names) == 0 {
		return nil, nil
	}
	snap, err := targetCatalog(ctx, tx)
	if err != nil {
		return nil, err
	}
	return checkStoredTargets(ctx, tx, snap, g, self, deploying)
}

// TargetNames returns the distinct lower-case flow names this graph calls.
func (g *Graph) TargetNames() []string {
	names := map[string]bool{}
	for _, n := range g.Nodes {
		if n.Subflow != nil {
			names[strings.ToLower(n.Subflow.Flow)] = true
		}
	}
	return slices.Sorted(maps.Keys(names))
}

func targetCatalog(ctx context.Context, tx pgx.Tx) (*metadata.Snapshot, error) {
	var tenantID string
	if err := tx.QueryRow(ctx, "SELECT "+tenant).Scan(&tenantID); err != nil {
		return nil, err
	}
	snap, err := metadata.Load(ctx, tx, tenantID)
	if errors.Is(err, pgx.ErrNoRows) {
		return &snap, nil
	} // A tenant may not have a catalog yet.
	return &snap, err
}

func checkStoredTargets(ctx context.Context, tx pgx.Tx, snap *metadata.Snapshot, g *Graph, self string, trusted map[string]bool) ([]Reason, error) {
	names := g.TargetNames()
	if len(names) == 0 {
		return nil, nil
	}
	targets, err := NewTargetResolver(snap, storedTarget(ctx, tx), trusted).GraphTargets(g, self)
	if err != nil {
		return nil, err
	}
	return TargetReasons(g, self, targets, trusted), nil
}

// storedTarget picks the active version, else the latest one.
func storedTarget(ctx context.Context, tx pgx.Tx) TargetLoader {
	return func(name string, check TargetCheck) (Target, bool, error) {
		v, active, err := Active(ctx, tx, name)
		if err != nil {
			return Target{}, false, err
		}
		if active {
			t, err := check(v.Content)
			t.Active = true
			return t, true, err
		}
		v, found, err := Latest(ctx, tx, name)
		if err != nil || !found {
			return Target{}, false, err
		}
		return DescribeTarget(v.Content), true, nil
	}
}

// CheckActiveLaunches checks the launches of the named processes against the
// stored active versions. It returns the first one that can't run, with why.
func CheckActiveLaunches(ctx context.Context, tx pgx.Tx, names []string) (string, []Reason, error) {
	if len(names) == 0 {
		return "", nil, nil
	}
	snap, err := targetCatalog(ctx, tx)
	if err != nil {
		return "", nil, err
	}
	for _, name := range names {
		v, active, err := Active(ctx, tx, name)
		if err != nil {
			return "", nil, err
		}
		if !active {
			continue
		}
		report, err := checkVersion(ctx, tx, snap, name, v.Content)
		if err != nil || !report.Supported {
			return name, report.Reasons, err
		}
	}
	return "", nil, nil
}

func checkVersion(ctx context.Context, tx pgx.Tx, snap *metadata.Snapshot, name string, content []byte) (Report, error) {
	g, report := Compile(snap, content)
	if !report.Supported {
		return report, nil
	}
	reasons, err := checkStoredTargets(ctx, tx, snap, g, name, nil)
	return Report{Supported: len(reasons) == 0, Reasons: reasons}, err
}

// VersionReports says what each version of a flow can't run. A process is
// checked as activation would check it, against the catalog and the flows it
// launches; another flow only by its file.
func VersionReports(ctx context.Context, tx pgx.Tx, name string, versions []Version) ([]Report, error) {
	reports := make([]Report, len(versions))
	var snap *metadata.Snapshot
	for i, v := range versions {
		reports[i] = Check(v.Content)
		if !reports[i].Supported || v.ProcessType != "Workflow" && v.ProcessType != "InvocableProcess" {
			continue
		}
		var err error
		if snap == nil {
			if snap, err = targetCatalog(ctx, tx); err != nil {
				return nil, err
			}
		}
		if reports[i], err = checkVersion(ctx, tx, snap, name, v.Content); err != nil {
			return nil, err
		}
	}
	return reports, nil
}

// TargetReasons says which subflows of flow self can't call their target.
// The keys of targets and of trusted are lower-case names. A subflow may call
// any trusted flow but an invocable process; a launch is always checked.
func TargetReasons(g *Graph, self string, targets map[string]Target, trusted map[string]bool) []Reason {
	var reasons []Reason
	for _, name := range slices.Sorted(maps.Keys(g.Nodes)) {
		n := g.Nodes[name]
		if n.Subflow == nil {
			continue
		}
		target := n.Subflow.Flow
		t, found := targets[strings.ToLower(target)]
		if n.Subflow.Launch {
			if r := launchReason(n, self, t, found); r.Code != "" {
				reasons = append(reasons, r)
			}
			continue
		}
		r := Reason{Element: n.Kind, Name: name}
		switch {
		case strings.EqualFold(target, self):
			r.Code, r.Message = CodeInvalidReference, "The flow has a subflow which refers to a parent flow. Cycles of subflows are not allowed."
		case trusted[strings.ToLower(target)] && t.ProcessType != "InvocableProcess":
			continue
		case !found:
			r.Code, r.Message = CodeInvalidReference, fmt.Sprintf("%s (Subflow) - The flow %s doesn't exist.", name, target)
		case t.ProcessType == "InvocableProcess":
			r.Code, r.Message = CodeUnsupportedOption, fmt.Sprintf("A Subflow element can’t reference an invocable process. Only a process launch action can run “%s”.", target)
		case !t.callable():
			r.Code, r.Message = CodeUnsupportedOption, fmt.Sprintf("A Subflow element can’t reference a schedule-triggered flow or a record-triggered flow that runs before the record is saved. Remove the “%s” Subflow element or change its referenced flow.", target)
		default:
			continue
		}
		reasons = append(reasons, r)
	}
	return reasons
}
