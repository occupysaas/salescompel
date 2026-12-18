package flow

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
)

// CheckTargets validates named subflows against their active or latest version.
// The package owns the eventual contents of targets deployed alongside self.
func CheckTargets(ctx context.Context, tx pgx.Tx, g *Graph, self string, deploying map[string]bool) ([]Reason, error) {
	var reasons []Reason
	for _, name := range slices.Sorted(maps.Keys(g.Nodes)) {
		n := g.Nodes[name]
		if n.Subflow == nil {
			continue
		}
		target := n.Subflow.Flow
		r := Reason{Element: n.Kind, Name: name}
		switch {
		case strings.EqualFold(target, self):
			r.Code, r.Message = CodeInvalidReference, "The flow has a subflow which refers to a parent flow. Cycles of subflows are not allowed."
		case deploying[strings.ToLower(target)]:
			continue
		default:
			var eligible bool
			err := tx.QueryRow(ctx, `select coalesce(v.process_type,'')='AutoLaunchedFlow' and coalesce(v.trigger_type,'')='' and coalesce(v.record_trigger_type,'')=''
 from sc_catalog.flow_definitions d join sc_catalog.flow_versions v on (v.tenant_id,v.definition_id)=(d.tenant_id,d.id)
 where d.tenant_id=`+tenant+` and lower(d.api_name collate "C")=lower($1 collate "C")
 and (d.active_version is null or v.version_number=d.active_version)
 order by v.version_number desc limit 1`, target).Scan(&eligible)
			switch {
			case errors.Is(err, pgx.ErrNoRows):
				r.Code, r.Message = CodeInvalidReference, fmt.Sprintf("%s (Subflow) - The flow %s doesn't exist.", name, target)
			case err != nil:
				return nil, err
			case !eligible:
				r.Code, r.Message = CodeUnsupportedOption, fmt.Sprintf("A Subflow element can’t reference a schedule-triggered flow or a record-triggered flow that runs before the record is saved. Remove the “%s” Subflow element or change its referenced flow.", target)
			default:
				continue
			}
		}
		reasons = append(reasons, r)
	}
	return reasons, nil
}
