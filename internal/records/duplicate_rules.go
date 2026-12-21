package records

import (
	"context"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/duplicates"
	"salescompel/internal/policy"
	"salescompel/internal/soql"
)

// duplicateRules runs the object's duplicate rules on a create or an update
// (Plan 77), after validation and before the record is written. The data
// load, system writes and the master save after a roll-up don't run them.
func (s *saveState) duplicateRules(ctx context.Context) error {
	db, ok := s.db.(pgx.Tx)
	if !ok || s.p.Load || s.p.Catalog == nil || !s.mask[StageSave] || systemWrite(ctx) || (s.op != "create" && s.op != "update") {
		return nil
	}
	set, err := duplicates.Load(ctx, db, s.p.Tenant, s.p.Catalog.Revision)
	if err != nil {
		return dbError(err)
	}
	if !set.Actionable(s.object, s.op) {
		return nil
	}
	if err = s.slotSnapshot(ctx); err != nil {
		return err
	}
	env := duplicates.Env{Catalog: s.p.Catalog, Query: func(ctx context.Context, system bool, text string) ([]map[string]any, error) {
		p := s.p
		if system {
			sys := p.Perms.System()
			sys.ModifyAllData = true
			p.Perms = policy.Union(policy.PermissionSet{System: sys})
		}
		execution, err := policy.ForAPI(p, "65.0")
		if err != nil {
			return nil, err
		}
		result, err := Bind(db, execution, *p.Catalog).Query(ctx, text, soql.Options{MaxResultRows: 201})
		return result.Records, err
	}}
	return set.Check(ctx, env, s.object, s.op, s.id, &slotRow{s: s})
}
