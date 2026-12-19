package records

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/workflow"
)

// workflowDue gives the time a trigger is due: its offset from a field of row,
// in the form hookRow reads it, or from now when it names no field. A date
// counts from midnight in loc, and a day is a calendar day there, so a clock
// change doesn't move the hour. It reports false when the field is empty.
func workflowDue(t workflow.TimeTrigger, row map[string]any, now time.Time, loc *time.Location) (time.Time, bool) {
	base := now.In(loc)
	if t.Field != "" {
		raw, _ := workflowRowValue(row, t.Field).(string)
		var err error
		if len(raw) == len(time.DateOnly) {
			base, err = time.ParseInLocation(time.DateOnly, raw, loc)
		} else {
			base, err = time.Parse(time.RFC3339Nano, raw)
		}
		if err != nil {
			return time.Time{}, false
		}
		base = base.In(loc)
	}
	switch strings.ToLower(t.Unit) {
	case "days":
		return base.AddDate(0, 0, t.Offset), true
	case "hours":
		return base.Add(time.Duration(t.Offset) * time.Hour), true
	}
	return time.Time{}, false
}

// workflowRowValue reads a field named bare or as Object.Field, in any case.
func workflowRowValue(row map[string]any, name string) any {
	if _, field, qualified := strings.Cut(name, "."); qualified {
		name = field
	}
	for k, v := range row {
		if strings.EqualFold(k, strings.TrimSpace(name)) {
			return v
		}
	}
	return nil
}

type workflowPending struct {
	ID, Rule, Trigger string
	Due               time.Time
	Attempts          int
}

// maintainItems queues the time triggers of the rules that fired and brings
// the record's other pending items in line with its final values: an item goes
// when its rule no longer matches, is inactive or has lost its date, and moves
// when the date did (D73-07). Items a worker has claimed are left to it.
func (s *saveState) maintainItems(ctx context.Context, set *workflow.Set, fired []workflow.Rule) error {
	timed := func(r workflow.Rule) bool { return len(r.Timed) > 0 }
	if !slices.ContainsFunc(set.Rules, timed) {
		return nil // a trigger's items go with it, so there are none
	}
	var pending []workflowPending
	if s.op != "create" {
		// The row locks keep the worker from claiming an item meanwhile.
		rows, err := s.db.Query(ctx, `SELECT id,definition_id,path_name,due_at,attempts FROM sc_flow.scheduled_items
 WHERE tenant_id=$1 AND record_id=$2 AND kind='workflow' AND state='pending' ORDER BY id FOR UPDATE`, s.p.Tenant, s.id)
		if err != nil {
			return dbError(err)
		}
		if pending, err = pgx.CollectRows(rows, pgx.RowToStructByPos[workflowPending]); err != nil {
			return dbError(err)
		}
	}
	fresh, needed := map[string]bool{}, map[string]bool{}
	for _, r := range fired {
		if timed(r) {
			fresh[r.ID], needed[r.ID] = true, true
		}
	}
	for _, item := range pending {
		needed[item.Rule] = true
	}
	if len(needed) == 0 {
		return nil
	}
	rules, err := s.stillMatching(ctx, set, needed)
	if err != nil {
		return err
	}
	triggers := map[string]workflow.TimeTrigger{}
	var dates []string
	for _, r := range rules {
		for _, t := range r.Timed {
			triggers[t.ID], dates = t, append(dates, t.Field)
		}
	}
	if err := s.workflowDates(ctx, dates); err != nil {
		return err
	}

	var drop []string
	for _, item := range pending {
		t, keep := triggers[item.Trigger]
		due, ok := workflowDue(t, s.workflowRow, s.workflowEnv.Now, s.workflowEnv.Zone)
		switch {
		case !keep || !ok || fresh[item.Rule]:
			drop = append(drop, item.ID) // a rule that fired again queues anew
		case t.Field == "" || due.Equal(item.Due):
		case item.Attempts > 0 && !due.After(s.workflowEnv.Now):
			// It came due and failed: the time of its next attempt stands.
		default:
			if _, err := s.db.Exec(ctx, "UPDATE sc_flow.scheduled_items SET due_at=$3,updated_at=now() WHERE tenant_id=$1 AND id=$2", s.p.Tenant, item.ID, due); err != nil {
				return dbError(err)
			}
		}
	}
	if len(drop) > 0 {
		if _, err := s.db.Exec(ctx, "DELETE FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND id=ANY($2)", s.p.Tenant, drop); err != nil {
			return dbError(err)
		}
	}
	var items []ScheduledItem
	for _, r := range rules {
		if !fresh[r.ID] {
			continue
		}
		for _, t := range r.Timed {
			if due, ok := workflowDue(t, s.workflowRow, s.workflowEnv.Now, s.workflowEnv.Zone); ok {
				items = append(items, ScheduledItem{Kind: "workflow", DefinitionID: r.ID, PathName: t.ID, RecordID: s.id, RunAs: s.p.User, DueAt: due})
			}
		}
	}
	return dbErrorPreserve(s.automation(ctx).QueueScheduled(ctx, items))
}

// stillMatching returns the active rules among needed whose criteria the
// record's final values meet. It evaluates only rules judge has no result for
// on these values.
func (s *saveState) stillMatching(ctx context.Context, set *workflow.Set, needed map[string]bool) ([]workflow.Rule, error) {
	if err := s.finalWorkflowRow(ctx); err != nil || s.workflowRow == nil {
		return nil, err
	}
	var open []workflow.Rule
	for _, r := range set.Rules {
		if _, judged := s.workflowMatches[r.ID]; r.Active && needed[r.ID] && !judged {
			open = append(open, r)
		}
	}
	if len(open) > 0 {
		match, err := s.matches(ctx, open, s.workflowRow, s.priorRow(), s.op == "create")
		if err != nil {
			return nil, err
		}
		s.keepMatches(open, match)
	}
	var result []workflow.Rule
	for _, r := range set.Rules {
		if r.Active && needed[r.ID] && s.workflowMatches[r.ID] {
			result = append(result, r)
		}
	}
	return result, nil
}

// keepMatches remembers which rules the values in workflowRow meet.
func (s *saveState) keepMatches(rules []workflow.Rule, match []bool) {
	if s.workflowMatches == nil {
		s.workflowMatches = map[string]bool{}
	}
	for i, r := range rules {
		s.workflowMatches[r.ID] = match[i]
	}
}
