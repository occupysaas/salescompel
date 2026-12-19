package flow

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

// Target is what the subflow rules need to know of the flow a subflow names.
type Target struct{ ProcessType, TriggerType, RecordTriggerType string }

func (t Target) callable() bool {
	return t.ProcessType == "AutoLaunchedFlow" && t.TriggerType == "" && t.RecordTriggerType == ""
}

// CheckTargets validates named subflows against their active or latest version.
// The package owns the eventual contents of targets deployed alongside self.
func CheckTargets(ctx context.Context, tx pgx.Tx, g *Graph, self string, deploying map[string]bool) ([]Reason, error) {
	names := []string{}
	for _, n := range g.Nodes {
		if n.Subflow != nil {
			names = append(names, strings.ToLower(n.Subflow.Flow))
		}
	}
	if len(names) == 0 {
		return nil, nil
	}
	stored, err := StoredTargets(ctx, tx, names)
	if err != nil {
		return nil, err
	}
	return TargetReasons(g, self, stored, deploying), nil
}

// StoredTargets reads the active or else latest version of the tenant's
// flows with these lower-case names, or of all its flows when names is nil.
// The keys are lower-case names.
func StoredTargets(ctx context.Context, tx pgx.Tx, names []string) (map[string]Target, error) {
	rows, err := tx.Query(ctx, `select distinct on (d.id) lower(d.api_name collate "C"),coalesce(v.process_type,''),coalesce(v.trigger_type,''),coalesce(v.record_trigger_type,'')
 from sc_catalog.flow_definitions d join sc_catalog.flow_versions v on (v.tenant_id,v.definition_id)=(d.tenant_id,d.id)
 where d.tenant_id=`+tenant+` and ($1::text[] is null or lower(d.api_name collate "C")=any($1))
 and (d.active_version is null or v.version_number=d.active_version)
 order by d.id,v.version_number desc`, names)
	if err != nil {
		return nil, err
	}
	targets := map[string]Target{}
	var name string
	var t Target
	_, err = pgx.ForEachRow(rows, []any{&name, &t.ProcessType, &t.TriggerType, &t.RecordTriggerType}, func() error {
		targets[name] = t
		return nil
	})
	return targets, err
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
