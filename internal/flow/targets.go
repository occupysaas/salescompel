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
	Problem                                     string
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
	load := storedCandidates(ctx, tx)
	targets, err := NewTargetResolver(snap, load, trusted).GraphTargets(g, self)
	if err != nil {
		return nil, err
	}
	return TargetReasons(g, self, targets, trusted), nil
}

func storedCandidates(ctx context.Context, tx pgx.Tx) TargetLoader {
	return func(name string) ([]TargetVersion, error) {
		v, active, err := Active(ctx, tx, name)
		if err != nil {
			return nil, err
		}
		if !active {
			var found bool
			v, found, err = Latest(ctx, tx, name)
			if err != nil || !found {
				return nil, err
			}
		}
		return []TargetVersion{{Content: v.Content, Active: active}}, nil
	}
}

// StoredTargets reads active (else latest) versions, checking active launch
// targets against the tenant catalog, including their own calls.
func StoredTargets(ctx context.Context, tx pgx.Tx, names []string) (map[string]Target, error) {
	// The dry run requests every flow. Fetch those contents in one query.
	rows, err := tx.Query(ctx, `SELECT DISTINCT ON (d.id) lower(d.api_name COLLATE "C"), v.content, d.active_version IS NOT NULL
 FROM sc_catalog.flow_definitions d JOIN sc_catalog.flow_versions v ON (v.tenant_id,v.definition_id)=(d.tenant_id,d.id)
 WHERE d.tenant_id=`+tenant+` AND ($1::text[] IS NULL OR lower(d.api_name COLLATE "C")=ANY($1))
 AND (d.active_version IS NULL OR d.active_version=v.version_number)
 ORDER BY d.id,v.version_number DESC`, names)
	if err != nil {
		return nil, err
	}
	versions := map[string][]TargetVersion{}
	var key string
	var v TargetVersion
	_, err = pgx.ForEachRow(rows, []any{&key, &v.Content, &v.Active}, func() error {
		versions[key] = []TargetVersion{v}
		return nil
	})
	if err != nil || len(versions) == 0 {
		return map[string]Target{}, err
	}
	snap, err := targetCatalog(ctx, tx)
	if err != nil {
		return nil, err
	}
	load := func(key string) ([]TargetVersion, error) {
		if vs, ok := versions[key]; ok || names == nil {
			return vs, nil
		}
		return storedCandidates(ctx, tx)(key)
	}
	return NewTargetResolver(snap, load, nil).Targets(slices.Sorted(maps.Keys(versions)))
}

// TargetReasons says which subflows of flow self can't call their target.
// The keys of targets, and of trusted, whose flows aren't checked, are
// lower-case names.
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
			if r := launchReason(n, self, t, found, trusted[strings.ToLower(target)]); r.Code != "" {
				reasons = append(reasons, r)
			}
			continue
		}
		r := Reason{Element: n.Kind, Name: name}
		switch {
		case strings.EqualFold(target, self):
			r.Code, r.Message = CodeInvalidReference, "The flow has a subflow which refers to a parent flow. Cycles of subflows are not allowed."
		case trusted[strings.ToLower(target)]:
			continue
		case !found:
			r.Code, r.Message = CodeInvalidReference, fmt.Sprintf("%s (Subflow) - The flow %s doesn't exist.", name, target)
		case !t.callable():
			r.Code, r.Message = CodeUnsupportedOption, fmt.Sprintf("A Subflow element can’t reference a schedule-triggered flow or a record-triggered flow that runs before the record is saved. Remove the “%s” Subflow element or change its referenced flow.", target)
		default:
			continue
		}
		reasons = append(reasons, r)
	}
	return reasons
}
