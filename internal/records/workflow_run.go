package records

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"salescompel/internal/formula"
	"salescompel/internal/workflow"
)

type WorkflowOutcome struct {
	Done   bool
	Retime time.Time
	Err    *APIError
}

// RunWorkflowItem isolates action writes so a refused save can be rolled back
// and its retry recorded in the same outer transaction.
func (t *Tx) RunWorkflowItem(ctx context.Context, ruleID, triggerID, recordID string, now time.Time) (WorkflowOutcome, error) {
	ctx = UnitContext(WithRequestTime(ctx, now), t.db)
	u := unit(ctx)
	masters, entries, checks := maps.Clone(u.masters), maps.Clone(u.entries), u.postCommitChecks
	restoreCredit := emailRollbackCredit(t.db)
	var out WorkflowOutcome
	err := pgx.BeginFunc(ctx, t.db, func(sp pgx.Tx) error {
		attempt := *t
		attempt.db = sp
		var err error
		out, err = attempt.runWorkflowItem(ctx, ruleID, triggerID, recordID, now)
		return err
	})
	if err != nil {
		restoreCredit()
		u.masters, u.entries, u.postCommitChecks = masters, entries, checks
		var chunk *ChunkError
		if errors.As(err, &chunk) && len(chunk.Failures) > 0 {
			err = chunk.Failures[0].Err
		}
		var api *APIError
		if errors.As(err, &api) && api.Status < 500 {
			return WorkflowOutcome{Err: api}, nil
		}
		var pg *pgconn.PgError
		if errors.As(err, &pg) && (pg.Code == "55P03" || pg.Code == "40P01" || pg.Code == "40001") {
			return WorkflowOutcome{Err: &APIError{Status: 409, Code: "UNABLE_TO_LOCK_ROW", Message: pg.Message}}, nil
		}
		var limit *LimitError
		if errors.As(err, &limit) {
			return WorkflowOutcome{Err: &APIError{Code: "LIMIT_EXCEEDED", Message: limit.Error()}}, nil
		}
		return WorkflowOutcome{}, err
	}
	return out, nil
}

func (t *Tx) runWorkflowItem(ctx context.Context, ruleID, triggerID, id string, now time.Time) (WorkflowOutcome, error) {
	done := WorkflowOutcome{Done: true}
	if len(id) < 3 {
		return done, nil
	}
	o, ok := t.catalog.ObjectByPrefix(id[:3])
	if !ok {
		return done, nil
	}
	s := newSaveState(t.db, t.principal, "update", o.Name, id, nil, maskWorkflowResave)
	s.o, s.ctx = o, ctx
	set, zone, err := workflowSet(ctx, t.db, s.p, o)
	if err != nil {
		return done, err
	}
	// WithTenantTx holds the shared catalog lock through commit, so the
	// preview used to choose locks and the rule used to run refer to one deploy.
	r, tr, ok := timedRule(set, ruleID, triggerID)
	if !ok {
		return done, nil
	}
	if err = s.lockWorkflowTarget(ctx, set, tr); err != nil {
		return done, err
	}

	if err = s.finalWorkflowRow(ctx); err != nil || s.workflowRow == nil || s.workflowRow["IsDeleted"] == true {
		return done, err
	}
	s.workflowEnv = formula.Env{Now: now, Zone: zone, User: s.p.User}
	s.before = s.workflowRow
	match, err := s.timedMatch(ctx, r)
	if err != nil || !match {
		return done, err
	}
	if tr.Field != "" {
		if err = s.timedDate(ctx, tr.Field); err != nil {
			return done, err
		}
		due, ok := workflowDue(tr, s.workflowRow, now, zone)
		if !ok {
			return done, nil
		}
		if due.After(now) {
			return WorkflowOutcome{Retime: due}, nil
		}
	}
	r.Actions = tr.Actions
	fired := map[string]bool{}
	rules := []workflow.Rule{r}
	var others []workflow.Rule
	for round := 0; ; round++ {
		own, masters, marked, err := s.fieldValues(ctx, set, rules)
		if err != nil {
			return done, err
		}
		again, err := s.workflowResave(ctx, own, marked)
		if err != nil {
			return done, err
		}
		for _, m := range masters {
			unit(ctx).writesMaster(m)
			if _, err = s.systemResave(ctx, m.ref, m.data); err != nil {
				return done, err
			}
		}
		if len(own)+len(masters) > 0 {
			s.workflowRow, s.workflowMatches = nil, nil
		}
		if !again || round == maxWorkflowRounds {
			break
		}
		rules, err = s.judge(ctx, set, fired)
		if err != nil {
			return done, err
		}
		for _, rule := range rules {
			fired[rule.ID] = true
		}
		others = append(others, rules...)
	}
	if err = s.workflowTasks(ctx, set, tr.Actions); err != nil {
		return done, err
	}
	if len(others) > 0 {
		if err = s.finishWorkflow(ctx, set, others); err != nil {
			return done, err
		}
	}
	return done, t.EndChunk(ctx)
}
func timedRule(set *workflow.Set, rid, tid string) (workflow.Rule, workflow.TimeTrigger, bool) {
	for _, r := range set.Rules {
		if r.ID == rid {
			for _, tr := range r.Timed {
				if tr.ID == tid {
					return r, tr, true
				}
			}
		}
	}
	return workflow.Rule{}, workflow.TimeTrigger{}, false
}

func (s *saveState) lockWorkflowTarget(ctx context.Context, set *workflow.Set, tr workflow.TimeTrigger) error {
	keys, above, err := workflowReach(ctx, s.db, s.p, s.o)
	if err != nil {
		return err
	}
	if above == nil {
		above = masterFields{}
	}
	own := map[string]any{}
	for _, u := range workflowUpdates(set, workflow.Rule{Actions: tr.Actions}) {
		target, ok := updateTarget(s.p, s.o, u)
		if !ok {
			continue
		}
		if target.master == nil {
			own[target.field.Name] = nil
			continue
		}
		name := target.object.Name
		keys = addKeys(keys, rollupKey{field: *target.master, master: name})
		if above[name] == nil {
			above[name] = map[string]any{}
		}
		above[name][target.field.Name] = nil
	}
	summarized, err := relevantKeys(s.p, s.o, own)
	if err != nil {
		return err
	}
	keys = addKeys(keys, summarized...)
	masters := map[string][]string{}
	var before []string
	if len(keys) > 0 {
		before, _, err = readRollupKeys(ctx, s.db, s.p, s.o, keys, s.id)
		if err != nil {
			return err
		}
		for i, id := range before {
			addMaster(masters, keys[i].master, id)
		}
	}
	if err = lockMasters(ctx, s.db, s.p, masters, &masterRef{Object: s.o, ID: s.id}, above); err != nil {
		return err
	}
	if len(keys) > 0 {
		after, found, err := readRollupKeys(ctx, s.db, s.p, s.o, keys, s.id)
		if err != nil {
			return err
		}
		if found && !slices.Equal(before, after) {
			return errRollupMasterMoved
		}
	}
	return nil
}

// Save-time criteria treat a formula fault as a non-match. A queued
// action must surface the fault to Setup instead.
func (s *saveState) timedMatch(ctx context.Context, r workflow.Rule) (bool, error) {
	fault := invalid("FIELD_INTEGRITY_EXCEPTION", "Workflow criteria formula could not be evaluated: "+r.Name)
	if r.Formula != "" {
		c, problems := formula.Compile(s.p.Catalog, s.o.Name, r.Formula, formula.Options{Type: formula.TBool, Blanks: formula.BlankAsBlank, Context: formula.ContextValidation})
		if c == nil || len(problems) > 0 {
			return false, fault
		}
		results, err := s.workflowFormulas(ctx, []*formula.Checked{c}, s.workflowRow, s.before, false)
		if err != nil {
			return false, err
		}
		if results[0].Err {
			return false, fault
		}
		return results[0].Value == true, nil
	}
	_, fields, ok := s.workflowItems(r.Criteria, 0)
	if !ok {
		return false, fault
	}
	results, err := s.workflowFormulas(ctx, fields, s.workflowRow, s.before, false)
	if err != nil {
		return false, err
	}
	for _, result := range results {
		if result.Err {
			return false, fault
		}
	}
	match, err := s.matches(ctx, []workflow.Rule{r}, s.workflowRow, s.before, false)
	if err != nil {
		return false, err
	}
	return match[0], nil
}

func (s *saveState) timedDate(ctx context.Context, name string) error {
	f, ok := workflowField(s.o, name)
	if !ok || f.Formula == nil {
		return nil
	}
	fault := fieldProblem("FIELD_INTEGRITY_EXCEPTION", "Workflow date formula could not be evaluated: "+f.Name, f.Name)
	c, problems := formula.Compile(s.p.Catalog, s.o.Name, f.Formula.Source, formula.FieldOptions(f))
	if c == nil || len(problems) > 0 {
		return fault
	}
	results, err := s.workflowFormulas(ctx, []*formula.Checked{c}, s.workflowRow, s.before, false)
	if err != nil {
		return err
	}
	if results[0].Err {
		return fault
	}
	s.workflowRow[f.Name], _ = formulaValue(results[0].Value)
	return nil
}
