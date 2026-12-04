package soql

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// FOR VIEW accepts every otherwise-valid top-level query (Plan 42 F21).
func (p *parser) forView(q *Query) error {
	if !p.atKeyword("for") {
		return nil
	}
	p.next()
	if err := p.expectKeyword("view"); err != nil {
		return err
	}
	if p.depth != 1 {
		return malformed("FOR VIEW is not supported in subqueries")
	}
	q.ForView = true
	return nil
}

// runViewRows captures root identities without exposing an unselected Id.
// Child rows and aggregate results never contribute viewed identities.
func runViewRows(ctx context.Context, tx pgx.Tx, bound *Bound, plan *Plan) ([]map[string]any, []string, error) {
	records, ids, err := collectRows(ctx, tx, bound, plan)
	if err != nil {
		return nil, nil, err
	}
	if err = executeChildren(ctx, tx, bound.Children, records, ids); err != nil {
		return nil, nil, err
	}
	if !bound.ForView || bound.Aggregate || bound.CountOnly {
		ids = nil
	}
	return records, ids, nil
}
