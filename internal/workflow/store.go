package workflow

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"

	"salescompel/internal/assignment"
	"salescompel/internal/recordid"
)

// ErrInUse identifies references from either immediate or timed actions.
var ErrInUse = errors.New("workflow action is in use")

func bump(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, "UPDATE sc_catalog.revisions SET revision=revision+1 WHERE tenant_id="+tenant+"; UPDATE sc_setup.revisions SET revision=revision+1 WHERE tenant_id="+tenant)
	return err
}

func lock(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, "SELECT revision FROM sc_catalog.revisions WHERE tenant_id="+tenant+" FOR UPDATE")
	return err
}

// positions returns incoming names' positions. Only a full file can reorder.
func positions(old map[string]int, names []string) map[string]int {
	next := 0
	included := 0
	for _, p := range old {
		next = max(next, p+1)
	}
	for _, n := range names {
		if _, ok := old[strings.ToLower(n)]; ok {
			included++
		}
	}
	out := map[string]int{}
	for i, n := range names {
		p, ok := old[strings.ToLower(n)]
		switch {
		case included == len(old):
			p = i
		case !ok:
			p = next
			next++
		}
		out[n] = p
	}
	return out
}

// Merge applies a parsed file in the caller's tenant-scoped owner transaction.
func Merge(ctx context.Context, tx pgx.Tx, s Set, by string) error {
	if err := lock(ctx, tx); err != nil {
		return err
	}
	old, err := Load(ctx, tx, s.Object)
	if err != nil {
		return err
	}
	upos := map[string]int{}
	for _, u := range old.Updates {
		upos[strings.ToLower(u.Name)] = u.Position
	}
	var updates []string
	for n := range s.Updates {
		updates = append(updates, n)
	}
	sort.Slice(updates, func(i, j int) bool { return s.Updates[updates[i]].Position < s.Updates[updates[j]].Position })
	up := positions(upos, updates)
	put := func(kind, name string, pos int, payload any) error {
		_, e := tx.Exec(ctx, `INSERT INTO sc_setup.workflow_actions(tenant_id,sobject_type,kind,name,position,payload) VALUES(`+tenant+`,$1,$2,$3,$4,$5::jsonb - 'Position')
 ON CONFLICT (tenant_id,lower(sobject_type),kind,lower(name)) DO UPDATE SET name=excluded.name,position=excluded.position,payload=excluded.payload`, s.Object, kind, name, pos, payload)
		return e
	}
	for _, u := range s.Updates {
		if err = put("FieldUpdate", u.Name, up[u.Name], u); err != nil {
			return err
		}
	}
	for _, t := range s.Tasks {
		if err = put("Task", t.Name, 0, t); err != nil {
			return err
		}
	}
	for _, a := range s.Others {
		if err = put(a.Type, a.Name, 0, a); err != nil {
			return err
		}
	}
	previous := map[string]Rule{}
	rpos := map[string]int{}
	for _, r := range old.Rules {
		k := strings.ToLower(r.Name)
		previous[k] = r
		rpos[k] = r.Position
	}
	var names []string
	for _, r := range s.Rules {
		names = append(names, r.Name)
	}
	rp := positions(rpos, names)
	for _, r := range s.Rules {
		if err = putRule(ctx, tx, s.Object, by, r, rp[r.Name], previous[strings.ToLower(r.Name)]); err != nil {
			return err
		}
	}
	return bump(ctx, tx)
}

func putRule(ctx context.Context, tx pgx.Tx, obj, by string, r Rule, pos int, old Rule) error {
	id := old.ID
	var err error
	if id == "" {
		id, err = recordid.New("01Q")
		if err != nil {
			return err
		}
	}
	criteria := r.Criteria
	if criteria == nil {
		criteria = []assignment.Criterion{}
	}
	_, err = tx.Exec(ctx, `INSERT INTO sc_setup.workflow_rules(tenant_id,id,sobject_type,name,position,active,declared_active,trigger_type,boolean_filter,formula,criteria,deployed_by)
 VALUES(`+tenant+`,$1,$2,$3,$4,false,$5,$6,$7,$8,$9::jsonb,$10) ON CONFLICT(tenant_id,id) DO UPDATE SET
 name=excluded.name,position=excluded.position,active=false,declared_active=excluded.declared_active,trigger_type=excluded.trigger_type,
 boolean_filter=excluded.boolean_filter,formula=excluded.formula,criteria=excluded.criteria,deployed_by=excluded.deployed_by`, id, obj, r.Name, pos, r.DeclaredActive, r.Trigger, r.BooleanFilter, r.Formula, criteria, by)
	if err != nil {
		return err
	}
	for _, table := range []string{"workflow_action_refs", "workflow_time_triggers"} {
		if _, err = tx.Exec(ctx, "DELETE FROM sc_setup."+table+" WHERE tenant_id="+tenant+" AND rule_id=$1", id); err != nil {
			return err
		}
	}
	refs := func(trigger string, actions []ActionRef) error {
		for i, a := range actions {
			_, e := tx.Exec(ctx, `INSERT INTO sc_setup.workflow_action_refs VALUES(`+tenant+`,$1,$2,$3,$4,$5)`, id, trigger, i, a.Type, a.Name)
			if e != nil {
				return e
			}
		}
		return nil
	}
	if err = refs("", r.Actions); err != nil {
		return err
	}
	kept := map[string]bool{}
	for i, t := range r.Timed {
		tid := ""
		for _, o := range old.Timed {
			if !kept[o.ID] && o.Offset == t.Offset && o.Unit == t.Unit && o.Field == t.Field {
				tid = o.ID
				break
			}
		}
		if tid == "" {
			tid, err = recordid.New("0WT")
			if err != nil {
				return err
			}
		}
		kept[tid] = true
		_, err = tx.Exec(ctx, `INSERT INTO sc_setup.workflow_time_triggers VALUES(`+tenant+`,$1,$2,$3,$4,$5,$6)`, id, tid, i, t.Offset, t.Unit, t.Field)
		if err != nil {
			return err
		}
		if err = refs(tid, t.Actions); err != nil {
			return err
		}
	}
	for _, t := range old.Timed {
		if !kept[t.ID] {
			if err = cancel(ctx, tx, id, t.ID); err != nil {
				return err
			}
		}
	}
	return nil
}

func cancel(ctx context.Context, tx pgx.Tx, id, path string) error {
	_, err := tx.Exec(ctx, `DELETE FROM sc_flow.scheduled_items WHERE tenant_id=`+tenant+` AND kind='workflow' AND definition_id=$1 AND ($2='' OR path_name=$2)`, id, path)
	return err
}

// SetActive changes only this rule. Several rules can be active on one object.
func SetActive(ctx context.Context, tx pgx.Tx, id string, on bool) error {
	if err := lock(ctx, tx); err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, `UPDATE sc_setup.workflow_rules SET active=$2 WHERE tenant_id=`+tenant+` AND id=$1`, id, on)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return bump(ctx, tx)
}

// Remove deletes one named Workflow component and its dependent queue entries.
func Remove(ctx context.Context, tx pgx.Tx, object, kind, name string) error {
	if err := lock(ctx, tx); err != nil {
		return err
	}
	kind = strings.TrimPrefix(kind, "Workflow")
	if kind == "Rule" {
		var id string
		err := tx.QueryRow(ctx, `DELETE FROM sc_setup.workflow_rules WHERE tenant_id=`+tenant+` AND lower(sobject_type)=lower($1) AND lower(name)=lower($2) RETURNING id`, object, name).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if err = cancel(ctx, tx, id, ""); err != nil {
			return err
		}
	} else {
		var used bool
		err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM sc_setup.workflow_action_refs a JOIN sc_setup.workflow_rules r ON r.tenant_id=a.tenant_id AND r.id=a.rule_id WHERE r.tenant_id=`+tenant+` AND lower(r.sobject_type)=lower($1) AND a.kind=$2 AND lower(a.name)=lower($3))`, object, kind, name).Scan(&used)
		if err != nil {
			return err
		}
		if used {
			return fmt.Errorf("%s %q: %w", kind, name, ErrInUse)
		}
		if _, err = tx.Exec(ctx, `DELETE FROM sc_setup.workflow_actions WHERE tenant_id=`+tenant+` AND lower(sobject_type)=lower($1) AND kind=$2 AND lower(name)=lower($3)`, object, kind, name); err != nil {
			return err
		}
	}
	return bump(ctx, tx)
}
