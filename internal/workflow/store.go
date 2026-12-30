package workflow

import (
	"context"
	"errors"
	"fmt"
	"slices"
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

// Merge applies a parsed file in the caller's tenant-scoped owner transaction.
// An outbound message that is new starts with its switch off, and a stored one
// whose endpoint, fields or user to send as change is turned off.
func Merge(ctx context.Context, tx pgx.Tx, s Set, by string) error {
	return MergeSending(ctx, tx, s, by, false)
}

// MergeSending is Merge with the switch that a new outbound message starts
// with (D98-04). A stored message keeps its own, but for one case: without
// send, another endpoint, other fields or another user to send as turn it off.
func MergeSending(ctx context.Context, tx pgx.Tx, s Set, by string, send bool) error {
	if err := lock(ctx, tx); err != nil {
		return err
	}
	old, err := Load(ctx, tx, s.Object)
	if err != nil {
		return err
	}
	merged, err := Merged(old, s)
	if err != nil {
		return err
	}
	resolved := map[string]Rule{}
	for _, r := range merged.Rules {
		resolved[r.Name] = r
	}
	put := func(kind, name string, payload any) error {
		_, e := tx.Exec(ctx, `INSERT INTO sc_setup.workflow_actions(tenant_id,sobject_type,kind,name,payload,source) VALUES(`+tenant+`,$1,$2,$3,$4::jsonb,$5)
 ON CONFLICT (tenant_id,lower(sobject_type),kind,lower(name)) DO UPDATE SET sobject_type=excluded.sobject_type,name=excluded.name,payload=excluded.payload,source=excluded.source`, s.Object, kind, name, payload, s.sources[otherKey(kind, name)])
		return e
	}
	for _, u := range s.Updates {
		if err = put("FieldUpdate", u.Name, u); err != nil {
			return err
		}
	}
	for _, t := range s.Tasks {
		if err = put("Task", t.Name, t); err != nil {
			return err
		}
	}
	for _, a := range s.Others {
		if err = put(a.Type, a.Name, a); err != nil {
			return err
		}
	}
	if err = syncMessages(ctx, tx, old, s, send); err != nil {
		return err
	}
	previous := map[string]Rule{}
	for _, r := range old.Rules {
		previous[strings.ToLower(r.Name)] = r
	}
	for _, r := range s.Rules {
		mergedRule := resolved[r.Name]
		prior := previous[strings.ToLower(r.Name)]
		if err = putRule(ctx, tx, s.Object, by, mergedRule, mergedRule.Position, prior, s.sources[otherKey("Rule", r.Name)]); err != nil {
			return err
		}
	}
	// A case-only rename also changes references in rules omitted by the file.
	_, err = tx.Exec(ctx, `UPDATE sc_setup.workflow_action_refs ref SET name=a.name
 FROM sc_setup.workflow_rules r JOIN sc_setup.workflow_actions a
 ON a.tenant_id=r.tenant_id AND lower(a.sobject_type)=lower(r.sobject_type)
 WHERE r.tenant_id=`+tenant+` AND lower(r.sobject_type)=lower($1)
 AND ref.tenant_id=r.tenant_id AND ref.rule_id=r.id AND ref.kind=a.kind
 AND lower(ref.name)=lower(a.name) AND ref.name<>a.name`, s.Object)
	if err != nil {
		return err
	}
	return bump(ctx, tx)
}

func putRule(ctx context.Context, tx pgx.Tx, obj, by string, r Rule, pos int, old Rule, source string) error {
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
	_, err = tx.Exec(ctx, `INSERT INTO sc_setup.workflow_rules(tenant_id,id,sobject_type,name,position,active,declared_active,trigger_type,boolean_filter,formula,criteria,deployed_by,source)
 VALUES(`+tenant+`,$1,$2,$3,$4,false,$5,$6,$7,$8,$9::jsonb,$10,$11) ON CONFLICT(tenant_id,id) DO UPDATE SET
 sobject_type=excluded.sobject_type,name=excluded.name,position=excluded.position,active=false,declared_active=excluded.declared_active,trigger_type=excluded.trigger_type,
 boolean_filter=excluded.boolean_filter,formula=excluded.formula,criteria=excluded.criteria,deployed_by=excluded.deployed_by,source=excluded.source`, id, obj, r.Name, pos, r.DeclaredActive, r.Trigger, r.BooleanFilter, r.Formula, criteria, by, source)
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
		if kind == outboundKind {
			if _, err = RemoveMessage(ctx, tx, object, name); err != nil {
				return err
			}
		}
	}
	return bump(ctx, tx)
}

// Merged previews replacing named components, retaining omitted components and
// their active state. Even on a missing reference it returns the complete set,
// so validation can report problems in rule order.
func Merged(old, file Set) (Set, error) {
	s := empty(file.Object)
	names := map[string]string{}
	for _, src := range []Set{old, file} {
		for _, u := range src.Updates {
			k := otherKey("FieldUpdate", strings.ToLower(u.Name))
			delete(s.Updates, names[k])
			names[k] = u.Name
			s.Updates[u.Name] = u
		}
		for _, t := range src.Tasks {
			k := otherKey("Task", strings.ToLower(t.Name))
			delete(s.Tasks, names[k])
			names[k] = t.Name
			s.Tasks[t.Name] = t
		}
		for _, a := range src.Others {
			k := otherKey(a.Type, strings.ToLower(a.Name))
			delete(s.Others, otherKey(a.Type, names[k]))
			if a.Type == outboundKind {
				delete(s.Messages, names[k])
				m, ok := src.Messages[a.Name]
				if !ok {
					// A set built without the content has no source to store
					// either, so this is what Load will return for it.
					m = OutboundMessage{Name: a.Name, Invalid: true}
				}
				s.Messages[a.Name] = m
			}
			names[k] = a.Name
			s.Others[otherKey(a.Type, a.Name)] = a
		}
	}
	var missing error
	resolve := func(refs []ActionRef) []ActionRef {
		out := slices.Clone(refs)
		for i, a := range out {
			if n := names[otherKey(a.Type, strings.ToLower(a.Name))]; n != "" {
				out[i].Name = n
			} else if missing == nil {
				missing = fmt.Errorf("In field: name - no Workflow%s named %s.%s found", a.Type, s.Object, a.Name)
			}
		}
		return out
	}
	s.Rules = slices.Clone(old.Rules)
	index := map[string]int{}
	next := 0
	for i, r := range s.Rules {
		index[strings.ToLower(r.Name)] = i
		next = max(next, r.Position+1)
	}
	for _, r := range file.Rules {
		r.Active = false // Included rules are activated separately after Merge.
		if i, ok := index[strings.ToLower(r.Name)]; ok {
			r.ID = s.Rules[i].ID
			r.Position = s.Rules[i].Position
			s.Rules[i] = r
		} else {
			r.Position = next
			next++
			s.Rules = append(s.Rules, r)
		}
	}
	for i := range s.Rules {
		r := &s.Rules[i]
		r.Actions = resolve(r.Actions)
		r.Timed = slices.Clone(r.Timed)
		for j := range r.Timed {
			r.Timed[j].Actions = resolve(r.Timed[j].Actions)
		}
	}
	return s, missing
}
