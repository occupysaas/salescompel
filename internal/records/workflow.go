package records

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/fieldtype"
	"salescompel/internal/formula"
	"salescompel/internal/policy"
	"salescompel/internal/workflow"
)

// workflowDefinitionCache keeps the objects' rules and the org's time zone for
// one transaction and catalog revision, as flowDefinitionCache does flows.
type workflowDefinitionCache struct {
	tx       pgx.Tx
	tenant   string
	revision int64
	zone     *time.Location
	sets     map[string]*workflow.Set

	assignees map[string]string // user ids by username, see taskAssignee
}

// workflow is the workflow-rules stage: it judges the object's rules, runs the
// field updates of those that fire, then creates their tasks, queues their
// outbound messages and maintains the record's time-dependent items.
// An object without the catalog flag costs no query. Data loads don't run
// rules.
func (s *saveState) workflow(ctx context.Context) error {
	if !s.o.HasWorkflow || s.p.Load || (s.op != "create" && s.op != "update") {
		return nil
	}
	set, zone, err := workflowSet(ctx, s.db, s.p, s.o)
	if err != nil {
		return err
	}
	// The org's zone, as scheduled paths use, and one instant for this save and
	// the master saves it causes.
	s.workflowEnv = formula.Env{Now: unit(ctx).instant(ctx), Zone: zone, User: s.p.User}
	rules, err := s.fieldUpdates(ctx, set)
	if err == nil {
		err = s.finishWorkflow(ctx, set, rules)
	}
	if observe := workflowObserver(); err == nil && len(rules) > 0 && observe != nil {
		observe(s, rules)
	}
	if err != nil && !s.mask[StageSave] {
		return &masterUpdateError{err}
	}
	return err
}

// workflowSet reads the object's rules and the org's time zone, each once per
// transaction and catalog revision.
func workflowSet(ctx context.Context, db database, p Principal, o Object) (*workflow.Set, *time.Location, error) {
	cache := &unit(ctx).workflowDefinitions
	tx, _ := db.(pgx.Tx)
	if root, ok := tx.(interface{ rootTx() pgx.Tx }); ok {
		tx = root.rootTx()
	}
	if cache.sets == nil || cache.tx != tx || cache.tenant != p.Tenant || cache.revision != p.Catalog.Revision {
		var zone string
		if err := db.QueryRow(ctx, "SELECT coalesce((SELECT time_zone_sid_key FROM sc_catalog.settings WHERE tenant_id=$1),'UTC')", p.Tenant).Scan(&zone); err != nil {
			return nil, nil, dbError(err)
		}
		loc, err := time.LoadLocation(zone)
		if err != nil {
			loc = time.UTC
		}
		*cache = workflowDefinitionCache{tx: tx, tenant: p.Tenant, revision: p.Catalog.Revision, zone: loc, sets: map[string]*workflow.Set{}}
	}
	set := cache.sets[o.Name]
	if set == nil {
		var err error
		if set, err = workflow.Cached(ctx, db, p.Catalog, o.Name); err != nil {
			return nil, nil, dbError(err)
		}
		cache.sets[o.Name] = set
	}
	return set, cache.zone, nil
}

// judge returns the rules that fire, in position order. fired holds the ids of
// rules that already fired in this save. The rules are judged on the record as
// stored now, which earlier stages may have saved again (an assignment rule, a
// trigger), also on a master's save after a roll-up.
func (s *saveState) judge(ctx context.Context, set *workflow.Set, fired map[string]bool) ([]workflow.Rule, error) {
	isNew := s.op == "create"
	var candidates []workflow.Rule
	for _, r := range set.Rules {
		if !r.Active || fired[r.ID] {
			continue
		}
		switch r.Trigger {
		case "onCreateOnly":
			if !isNew {
				continue
			}
		case "onCreateOrTriggeringUpdate", "onAllChanges":
		default:
			continue
		}
		candidates = append(candidates, r)
	}
	if len(candidates) == 0 {
		return nil, nil
	}
	row, err := masterRow(ctx, s.db, s.p, masterRef{Object: s.o, ID: s.id})
	if err != nil || row == nil { // nil: a trigger deleted the record
		return nil, err
	}
	s.workflowRow = row
	prior := s.priorRow()
	match, err := s.matches(ctx, candidates, row, prior, isNew)
	if err != nil {
		return nil, err
	}
	s.keepMatches(candidates, match)
	var entering []workflow.Rule
	var indices []int
	for i, r := range candidates {
		if match[i] && !isNew && r.Trigger == "onCreateOrTriggeringUpdate" {
			entering = append(entering, r)
			indices = append(indices, i)
		}
	}
	if len(entering) > 0 && !s.workflowReparented(row, prior) {
		old, err := s.matches(ctx, entering, prior, nil, false)
		if err != nil {
			return nil, err
		}
		for i, was := range old {
			match[indices[i]] = !was
		}
	}
	var result []workflow.Rule
	for i, r := range candidates {
		if match[i] {
			result = append(result, r)
		}
	}
	return result, nil
}

// workflowReparented reports whether an update moved the record to another
// parent: one that controls its access or one whose roll-ups summarize it.
// Opportunity.AccountId counts without a roll-up too (observation 2b).
func (s *saveState) workflowReparented(row, old map[string]any) bool {
	changed := func(name string) bool {
		f, ok := rollupDetailField(s.o, name)
		return ok && row[f.Name] != old[f.Name]
	}
	for _, f := range s.o.Fields {
		if f.Options.Kind == fieldtype.MasterDetail && changed(f.Name) {
			return true
		}
	}
	if f, ok := policy.ControllingField(s.o); ok && changed(f.Name) {
		return true
	}
	if s.o.Name == "Opportunity" && changed("AccountId") {
		return true
	}
	for _, r := range s.p.Catalog.RollupsOver(s.o.Name) {
		if changed(r.Field.Options.Summary.ForeignKey) {
			return true
		}
	}
	return false
}
