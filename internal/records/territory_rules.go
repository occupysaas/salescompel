package records

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/assignment"
	"salescompel/internal/metadata"
	"salescompel/internal/recordid"
)

// Plan 82 account assignment rules (D82-08 to D82-10). The active rules of
// the active territory model place accounts in the territories the rules are
// associated with. They run for one account when it is created or edited,
// and for every account on demand.

// maxTerritoryRuleItems is the documented limit of items in one rule.
const maxTerritoryRuleItems = 10

// territoryRuleBatch is how many accounts one on-demand step reads.
const territoryRuleBatch = 2000

// territoryRule is one active rule with its items in sort order and the
// territories it assigns to, inherited ones included.
type territoryRule struct {
	id, name, filter string
	items            []assignment.Criterion
	territories      []string
}

// loadTerritoryRules reads the active rules of the active model, or the one
// rule named by only, whatever its state, when only is set.
func loadTerritoryRules(ctx context.Context, db database, tenant, only string) ([]territoryRule, error) {
	rows, err := db.Query(ctx, `WITH RECURSIVE down(rule_id,territory_id,inherited) AS (
		 SELECT a.rule_id,a.territory2_id,a.is_inherited FROM sc_setup.rule_territory2_associations a WHERE a.tenant_id=$1
		 UNION SELECT d.rule_id,t.id,true FROM down d JOIN sc_setup.territory2 t ON t.tenant_id=$1 AND t.parent_territory2_id=d.territory_id WHERE d.inherited)
		SELECT r.id,r.developer_name,coalesce(r.boolean_filter,''),
		 coalesce((SELECT jsonb_agg(jsonb_build_object('field',i.field,'operation',i.operation,'value',coalesce(i.value,'')) ORDER BY i.sort_order)
		  FROM sc_setup.object_territory2_assignment_rule_items i WHERE i.tenant_id=r.tenant_id AND i.rule_id=r.id),'[]'::jsonb),
		 coalesce((SELECT array_agg(DISTINCT d.territory_id ORDER BY d.territory_id) FROM down d WHERE d.rule_id=r.id),'{}')
		FROM sc_setup.object_territory2_assignment_rules r JOIN sc_setup.territory2_models m ON m.tenant_id=r.tenant_id AND m.id=r.territory2_model_id
		WHERE r.tenant_id=$1 AND CASE WHEN $2='' THEN r.is_active AND m.state='Active' ELSE r.id=$2 END ORDER BY r.id`, tenant, only)
	if err != nil {
		return nil, dbError(err)
	}
	out, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (territoryRule, error) {
		var r territoryRule
		err := row.Scan(&r.id, &r.name, &r.filter, &r.items, &r.territories)
		return r, err
	})
	return out, dbError(err)
}

// territoryPlan is how a set of rules is decided: one boolean column per
// rule item over the account row (alias r), and each rule's filter over its
// columns.
type territoryPlan struct {
	rules []territoryRule
	cols  []string
	args  []any // $1 is the tenant
	first []int
	exprs []assignment.Expr
}

// planTerritoryRules builds every rule before anything runs: a rule with an
// item or a filter that can't be evaluated fails the plan (fail closed).
// Activation refuses such rules.
func planTerritoryRules(p Principal, rules []territoryRule) (*territoryPlan, error) {
	account, err := p.Catalog.Object("Account")
	if err != nil {
		return nil, err
	}
	plan := &territoryPlan{rules: rules, args: []any{p.Tenant}}
	for _, rule := range rules {
		if len(rule.items) > maxTerritoryRuleItems {
			return nil, fmt.Errorf("rule %s has more than %d items", rule.name, maxTerritoryRuleItems)
		}
		expr, err := assignment.ParseBooleanFilter(rule.filter, len(rule.items))
		if err != nil {
			return nil, fmt.Errorf("rule %s: %w", rule.name, err)
		}
		plan.first, plan.exprs = append(plan.first, len(plan.cols)), append(plan.exprs, expr)
		for _, item := range rule.items {
			if strings.Contains(item.Value, ",") {
				return nil, fmt.Errorf("rule %s: comma-separated values are unsupported", rule.name)
			}
			name := strings.TrimSpace(item.Field)
			if len(name) > 8 && strings.EqualFold(name[:8], "Account.") {
				name = name[8:]
			}
			f, ok := rollupDetailField(account, name)
			if !ok || f.Column == "" || strings.Contains(name, ".") {
				return nil, fmt.Errorf("rule %s: field %q can't be used in a territory assignment rule", rule.name, item.Field)
			}
			var sql string
			sql, plan.args, err = rollupPredicate(account, f, "r."+pgx.Identifier{f.Column}.Sanitize(), metadata.SummaryFilter{Field: f.Name, Operation: item.Operation, Value: item.Value}, plan.args)
			if err != nil {
				return nil, fmt.Errorf("rule %s: %w", rule.name, err)
			}
			plan.cols = append(plan.cols, "COALESCE(("+sql+"),FALSE)")
		}
	}
	return plan, nil
}

// placements returns the (account, territory) pairs the rules give the
// accounts selected by where, which continues "r.tenant_id=$1" and may use
// the returned plan's next parameter numbers through arg.
func (plan *territoryPlan) placements(ctx context.Context, db database, account Object, where string, extra ...any) (ids []string, pairs [][2]string, err error) {
	cols := "r.id"
	if len(plan.cols) > 0 {
		cols += "," + strings.Join(plan.cols, ",")
	}
	rows, err := db.Query(ctx, "SELECT "+cols+" FROM "+account.TableSQL()+" r WHERE r.tenant_id=$1 "+where, append(append([]any{}, plan.args...), extra...)...)
	if err != nil {
		return nil, nil, dbError(err)
	}
	defer rows.Close()
	hold := make([]bool, len(plan.cols))
	dest := make([]any, 0, len(plan.cols)+1)
	var id string
	dest = append(dest, &id)
	for i := range hold {
		dest = append(dest, &hold[i])
	}
	for rows.Next() {
		if err = rows.Scan(dest...); err != nil {
			return nil, nil, dbError(err)
		}
		ids = append(ids, id)
		seen := map[string]bool{}
		for i, rule := range plan.rules {
			// A rule without items places nothing.
			if len(rule.items) == 0 || !plan.exprs[i].Eval(hold[plan.first[i]:plan.first[i]+len(rule.items)]) {
				continue
			}
			for _, territory := range rule.territories {
				if !seen[territory] {
					seen[territory] = true
					pairs = append(pairs, [2]string{id, territory})
				}
			}
		}
	}
	return ids, pairs, dbError(rows.Err())
}

// reconcileTerritories makes the rule-made assignments of the accounts in
// ids equal to pairs: missing ones are added, and rule-made ones in the
// active model that no rule gives any more are removed. Assignments made by
// hand stay as they are (D82-09).
func reconcileTerritories(ctx context.Context, db database, p Principal, ids []string, pairs [][2]string, preserve []string) error {
	if len(ids) == 0 {
		return nil
	}
	o, err := p.Catalog.Object("ObjectTerritory2Association")
	if err != nil {
		return err
	}
	fresh, accounts, territories := make([]string, len(pairs)), make([]string, len(pairs)), make([]string, len(pairs))
	for i, pair := range pairs {
		if fresh[i], err = recordid.New(o.Prefix); err != nil {
			return dbError(err)
		}
		accounts[i], territories[i] = pair[0], pair[1]
	}
	if _, err = db.Exec(ctx, `DELETE FROM sc_setup.object_territory2_associations a
		USING sc_setup.territory2 t JOIN sc_setup.territory2_models m ON m.tenant_id=t.tenant_id AND m.id=t.territory2_model_id AND m.state='Active'
		WHERE a.tenant_id=$1 AND t.tenant_id=a.tenant_id AND t.id=a.territory2_id AND a.association_cause='Territory2AssignmentRule' AND a.object_id=ANY($2)
		 AND NOT (a.territory2_id=ANY($5::varchar[])) AND NOT EXISTS(SELECT FROM unnest($3::varchar[],$4::varchar[]) d(account,territory) WHERE d.account=a.object_id AND d.territory=a.territory2_id)`,
		p.Tenant, ids, accounts, territories, preserve); err != nil {
		return dbError(err)
	}
	if len(pairs) == 0 {
		return nil
	}
	_, err = db.Exec(ctx, `INSERT INTO sc_setup.object_territory2_associations(id,tenant_id,object_id,territory2_id,association_cause)
		SELECT d.id,$1,d.account,d.territory,'Territory2AssignmentRule' FROM unnest($2::varchar[],$3::varchar[],$4::varchar[]) d(id,account,territory)
		ON CONFLICT(tenant_id,object_id,territory2_id) DO NOTHING`, p.Tenant, fresh, accounts, territories)
	return dbError(err)
}

// assignTerritories runs the active rules for one saved account (D82-08).
// A failed rule must not remove placements that may have come from it.
func assignTerritories(ctx context.Context, db database, p Principal, id string) error {
	if !p.Sharing.Territories() {
		return nil
	}
	rules, err := loadTerritoryRules(ctx, db, p.Tenant, "")
	if err != nil {
		return err
	}
	preserve := []string{}
	plan, err := planTerritoryRules(p, rules)
	if err != nil {
		var valid []territoryRule
		for _, rule := range rules {
			if _, e := planTerritoryRules(p, []territoryRule{rule}); e != nil {
				slog.WarnContext(ctx, "Skipping invalid territory rule on account save", "rule", rule.id, "error", e)
				preserve = append(preserve, rule.territories...)
				continue
			}
			valid = append(valid, rule)
		}
		plan, err = planTerritoryRules(p, valid)
		if err != nil {
			return err
		}
	}
	if len(plan.rules) == 0 {
		return reconcileTerritories(ctx, db, p, []string{id}, nil, preserve)
	}
	account, err := p.Catalog.Object("Account")
	if err != nil {
		return err
	}
	ids, pairs, err := plan.placements(ctx, db, account, "AND r.id=$"+itoa(len(plan.args)+1), id)
	if err != nil {
		return err
	}
	return reconcileTerritories(ctx, db, p, ids, pairs, preserve)
}

// ErrNoActiveTerritoryModel is returned when rules are run without an active
// model.
var ErrNoActiveTerritoryModel = errors.New("no territory model is active")

// TerritoryRun carries the model and last committed account across batches.
type TerritoryRun struct {
	model, after string
	Accounts     int
	Done         bool
}

// RunTerritoryBatch locks accounts in ID order before evaluating their current values.
// The caller commits each batch before requesting the next one.
func (s *Tx) RunTerritoryBatch(ctx context.Context, run *TerritoryRun) error {
	p, db := s.principal, s.db
	if !setupWriteAllowed(p) {
		return errInsufficientAccess
	}
	var model string
	if err := db.QueryRow(ctx, "SELECT id FROM sc_setup.territory2_models WHERE tenant_id=$1 AND state='Active' FOR UPDATE", p.Tenant).Scan(&model); errors.Is(err, pgx.ErrNoRows) {
		return ErrNoActiveTerritoryModel
	} else if err != nil {
		return dbError(err)
	}
	if run.model != "" && run.model != model {
		return invalid("INVALID_OPERATION", "The active territory model changed during the run.")
	}
	run.model = model
	rules, err := loadTerritoryRules(ctx, db, p.Tenant, "")
	if err != nil {
		return err
	}
	plan, err := planTerritoryRules(p, rules)
	if err != nil {
		return invalid(integrityCode, "The territory assignment rules can't be evaluated: "+err.Error())
	}
	account, err := p.Catalog.Object("Account")
	if err != nil {
		return err
	}
	n := len(plan.args)
	ids, pairs, err := plan.placements(ctx, db, account, "AND r.id>$"+itoa(n+1)+" ORDER BY r.id LIMIT $"+itoa(n+2)+" FOR UPDATE", run.after, territoryRuleBatch)
	if err != nil {
		return err
	}
	if err = reconcileTerritories(ctx, db, p, ids, pairs, []string{}); err != nil {
		return err
	}
	run.Accounts += len(ids)
	if len(ids) == territoryRuleBatch {
		run.after = ids[len(ids)-1]
		return nil
	}
	run.Done = true
	_, err = db.Exec(ctx, "UPDATE sc_setup.territory2_models SET last_run_rules_end_date=$3 WHERE tenant_id=$1 AND id=$2", p.Tenant, model, time.Now().UTC())
	return dbError(err)
}

// CheckTerritoryRule reports why a rule with these items and this filter
// can't be evaluated against snap's Account, nil when it can. The Metadata
// API uses it to decide whether a deployed rule may be active.
func CheckTerritoryRule(snap *metadata.Snapshot, name, filter string, items []assignment.Criterion) error {
	_, err := planTerritoryRules(Principal{Catalog: snap}, []territoryRule{{name: name, filter: filter, items: items}})
	return err
}
