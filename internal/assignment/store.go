package assignment

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/formula"
	"salescompel/internal/recordid"
)

// Every function here runs in the caller's transaction (metadata.OwnerTx for
// writes) and takes the tenant from its salescompel.tenant_id setting. The
// tenant is named in each statement as well, so a session that bypasses
// row-level security still sees one tenant.
const tenant = `nullif(current_setting('salescompel.tenant_id',true),'')`

// rulePrefix is the key prefix of AssignmentRule IDs.
const rulePrefix = "01Q"

// ErrNoSuchRule marks an ID that names no rule of the tenant.
var ErrNoSuchRule = errors.New("no such assignment rule")

// bump publishes a write: one per write call.
func bump(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, "UPDATE sc_setup.revisions SET revision=revision+1 WHERE tenant_id="+tenant)
	return err
}

// Replace makes rules the whole set of the object's rules (D76-03). A rule
// whose name matches a stored one in any case keeps its ID; a stored rule
// missing from rules goes with its entries. Every rule is written inactive
// with DeclaredActive as given, and its entries are written anew. Replace
// returns the stored rules with their IDs, in position order.
func Replace(ctx context.Context, tx pgx.Tx, object string, rules []Rule, by string) ([]Rule, error) {
	names := make([]string, 0, len(rules))
	seen := map[string]bool{}
	for _, r := range rules {
		key := strings.ToLower(r.Name)
		if seen[key] {
			return nil, fmt.Errorf("assignment rule %q: the name is used twice", r.Name)
		}
		seen[key] = true
		names = append(names, key)
	}
	rows, err := tx.Query(ctx, `SELECT id,lower(name) FROM sc_setup.assignment_rules
 WHERE tenant_id=`+tenant+` AND lower(sobject_type)=lower($1) FOR UPDATE`, object)
	if err != nil {
		return nil, err
	}
	stored := map[string]string{}
	var id, name string
	if _, err = pgx.ForEachRow(rows, []any{&id, &name}, func() error {
		stored[name] = id
		return nil
	}); err != nil {
		return nil, err
	}
	if _, err = tx.Exec(ctx, `DELETE FROM sc_setup.assignment_rules WHERE tenant_id=`+tenant+`
 AND lower(sobject_type)=lower($1) AND NOT (lower(name)=ANY($2))`, object, names); err != nil {
		return nil, err
	}
	for _, r := range rules {
		id, err := putRule(ctx, tx, stored[strings.ToLower(r.Name)], object, r, by)
		if err != nil {
			return nil, err
		}
		if err = putEntries(ctx, tx, id, r.Name, r.Entries); err != nil {
			return nil, err
		}
	}
	if err = bump(ctx, tx); err != nil {
		return nil, err
	}
	return List(ctx, tx, object)
}

// putRule updates the stored rule id, or inserts a new one when id is "".
// Either way the rule is inactive afterwards.
func putRule(ctx context.Context, tx pgx.Tx, id, object string, r Rule, by string) (string, error) {
	if id != "" {
		_, err := tx.Exec(ctx, `UPDATE sc_setup.assignment_rules SET sobject_type=$2,name=$3,position=$4,active=false,
 declared_active=$5,modified_by=$6,modified_at=now() WHERE tenant_id=`+tenant+` AND id=$1`,
			id, object, r.Name, r.Position, r.DeclaredActive, by)
		return id, err
	}
	id, err := recordid.New(rulePrefix)
	if err != nil {
		return "", err
	}
	_, err = tx.Exec(ctx, `INSERT INTO sc_setup.assignment_rules(tenant_id,id,sobject_type,name,position,active,declared_active,modified_by)
 VALUES(`+tenant+`,$1,$2,$3,$4,false,$5,$6)`, id, object, r.Name, r.Position, r.DeclaredActive, by)
	return id, err
}

// putEntries replaces the entries of rule id.
func putEntries(ctx context.Context, tx pgx.Tx, id, name string, entries []Entry) error {
	if _, err := tx.Exec(ctx, `DELETE FROM sc_setup.assignment_rule_entries WHERE tenant_id=`+tenant+` AND rule_id=$1`, id); err != nil {
		return err
	}
	for _, e := range entries {
		criteria := e.Criteria
		if criteria == nil {
			criteria = []Criterion{}
		}
		raw, err := json.Marshal(criteria)
		if err != nil {
			return err
		}
		kind := e.AssignedToType
		if kind == "" {
			kind = "User"
		}
		if _, err = tx.Exec(ctx, `INSERT INTO sc_setup.assignment_rule_entries(tenant_id,rule_id,sort_order,assigned_to,
 assigned_to_type,boolean_filter,criteria,formula,template,notify_cc_recipients)
 VALUES(`+tenant+`,$1,$2,$3,$4,$5,$6::jsonb,$7,$8,$9)`, id, e.Order, null(e.AssignedTo), kind,
			null(e.BooleanFilter), string(raw), null(e.Formula), null(e.Template), null(e.NotifyCcRecipients)); err != nil {
			return fmt.Errorf("assignment rule %q: entry %d: %w", name, e.Order, err)
		}
	}
	return nil
}

func null(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// List returns the object's rules in position order, or every rule of the
// tenant by object when object is "".
func List(ctx context.Context, q formula.Querier, object string) ([]Rule, error) {
	return load(ctx, q, `($1='' OR lower(r.sobject_type)=lower($1))`, object)
}

// Get returns the rule with this exact ID; found is false when the tenant
// has none.
func Get(ctx context.Context, q formula.Querier, id string) (Rule, bool, error) {
	rules, err := load(ctx, q, `r.id=$1`, id)
	if err != nil || len(rules) == 0 {
		return Rule{}, false, err
	}
	return rules[0], true, nil
}

// SetActive turns rule id on or off. Turning it on first turns off the
// object's other active rule, so at most one runs per object.
func SetActive(ctx context.Context, tx pgx.Tx, id string, on bool) error {
	var object string
	err := tx.QueryRow(ctx, `SELECT sobject_type FROM sc_setup.assignment_rules WHERE tenant_id=`+tenant+` AND id=$1
 FOR UPDATE`, id).Scan(&object)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNoSuchRule
	}
	if err != nil {
		return err
	}
	if on {
		if _, err = tx.Exec(ctx, `UPDATE sc_setup.assignment_rules SET active=false WHERE tenant_id=`+tenant+`
 AND lower(sobject_type)=lower($1) AND active AND id<>$2`, object, id); err != nil {
			return err
		}
	}
	if _, err = tx.Exec(ctx, `UPDATE sc_setup.assignment_rules SET active=$2 WHERE tenant_id=`+tenant+` AND id=$1`, id, on); err != nil {
		return err
	}
	return bump(ctx, tx)
}

// DeleteObject removes every rule of the object with its entries.
func DeleteObject(ctx context.Context, tx pgx.Tx, object string) error {
	if _, err := tx.Exec(ctx, `DELETE FROM sc_setup.assignment_rule_entries e USING sc_setup.assignment_rules r
 WHERE e.tenant_id=`+tenant+` AND r.tenant_id=e.tenant_id AND r.id=e.rule_id AND lower(r.sobject_type)=lower($1)`, object); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM sc_setup.assignment_rules WHERE tenant_id=`+tenant+`
 AND lower(sobject_type)=lower($1)`, object); err != nil {
		return err
	}
	return bump(ctx, tx)
}

// load reads the rules matching cond (on alias r, with args) and their
// entries, rules in object and position order, entries in order.
func load(ctx context.Context, q formula.Querier, cond string, args ...any) ([]Rule, error) {
	rows, err := q.Query(ctx, `SELECT r.id,r.sobject_type,r.name,r.position,r.active,r.declared_active
 FROM sc_setup.assignment_rules r WHERE r.tenant_id=`+tenant+` AND `+cond+`
 ORDER BY lower(r.sobject_type),r.position,lower(r.name),r.id`, args...)
	if err != nil {
		return nil, err
	}
	rules, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (Rule, error) {
		var r Rule
		err := row.Scan(&r.ID, &r.Object, &r.Name, &r.Position, &r.Active, &r.DeclaredActive)
		return r, err
	})
	if err != nil || len(rules) == 0 {
		return nil, err
	}
	ids := make([]string, len(rules))
	at := map[string]int{}
	for i, r := range rules {
		ids[i], at[r.ID] = r.ID, i
	}
	rows, err = q.Query(ctx, `SELECT rule_id,sort_order,coalesce(assigned_to,''),assigned_to_type,coalesce(boolean_filter,''),
 criteria,coalesce(formula,''),coalesce(template,''),coalesce(notify_cc_recipients,'')
 FROM sc_setup.assignment_rule_entries WHERE tenant_id=`+tenant+` AND rule_id=ANY($1) ORDER BY rule_id,sort_order`, ids)
	if err != nil {
		return nil, err
	}
	var ruleID string
	var raw []byte
	var e Entry
	_, err = pgx.ForEachRow(rows, []any{&ruleID, &e.Order, &e.AssignedTo, &e.AssignedToType, &e.BooleanFilter, &raw,
		&e.Formula, &e.Template, &e.NotifyCcRecipients}, func() error {
		entry := e
		var criteria []Criterion
		if err := json.Unmarshal(raw, &criteria); err != nil {
			return fmt.Errorf("assignment rule %s: entry %d: criteria: %w", ruleID, e.Order, err)
		}
		if len(criteria) > 0 {
			entry.Criteria = criteria
		}
		i, ok := at[ruleID]
		if !ok {
			return fmt.Errorf("assignment rule entry of unknown rule %s", ruleID)
		}
		rules[i].Entries = append(rules[i].Entries, entry)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return rules, nil
}
