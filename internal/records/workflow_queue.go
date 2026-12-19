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
// in the form hookRow reads it, or from now when it names no field. It reports
// false when the field is empty.
func workflowDue(t workflow.TimeTrigger, row map[string]any, now time.Time, loc *time.Location) (time.Time, bool) {
	at, wall, ok := workflowBase(t.Field, row, now, loc)
	if !ok {
		return time.Time{}, false
	}
	switch strings.ToLower(t.Unit) {
	case "days":
		if t.Offset == 0 {
			return at, true
		}
		return firstInstant(wall.AddDate(0, 0, t.Offset), loc), true
	case "hours":
		return at.Add(time.Duration(t.Offset) * time.Hour), true
	}
	return time.Time{}, false
}

// workflowBase reads the value an offset counts from: the instant, and what
// the calendar and the clock in loc show then, written as a UTC time. Days are
// counted on the latter, so a clock change moves neither hour nor date. A date
// stands for the start of that day.
func workflowBase(field string, row map[string]any, now time.Time, loc *time.Location) (at, wall time.Time, ok bool) {
	at = now
	if field != "" {
		raw, _ := workflowRowValue(row, field).(string)
		if day, err := time.Parse(time.DateOnly, raw); err == nil {
			return firstInstant(day, loc), day, true
		}
		var err error
		if at, err = time.Parse(time.RFC3339Nano, raw); err != nil {
			return time.Time{}, time.Time{}, false
		}
	}
	l := at.In(loc)
	return at, time.Date(l.Year(), l.Month(), l.Day(), l.Hour(), l.Minute(), l.Second(), l.Nanosecond(), time.UTC), true
}

// firstInstant is the first time clocks in loc show wall, a UTC time. When a
// clock change skips it, as midnight in Santiago on the first day of summer
// time, it is the time of the change.
func firstInstant(wall time.Time, loc *time.Location) time.Time {
	at := func(near time.Duration) time.Time {
		_, offset := wall.Add(near).In(loc).Zone()
		return wall.Add(-time.Duration(offset) * time.Second).In(loc)
	}
	// The offsets before and after any change on this day.
	a, b := at(-24*time.Hour), at(24*time.Hour)
	if b.Before(a) {
		a, b = b, a
	}
	for _, t := range []time.Time{a, b} {
		if t.Format(time.DateTime) == wall.Format(time.DateTime) {
			return t
		}
	}
	_, change := a.ZoneBounds()
	return change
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
	Failed            bool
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
		query := `SELECT id,definition_id,path_name,due_at,attempts>0 OR reclaims>0 FROM sc_flow.scheduled_items i
 WHERE tenant_id=$1 AND record_id=$2 AND kind='workflow' AND state='pending'`
		if worker, _ := ctx.Value(workflowWorkerKey{}).(bool); worker {
			// Deactivation preserves already queued actions until an ordinary edit.
			query += ` AND EXISTS(SELECT FROM sc_setup.workflow_rules r WHERE r.tenant_id=i.tenant_id AND r.id=i.definition_id AND r.active)`
		}
		rows, err := s.db.Query(ctx, query+" ORDER BY id FOR UPDATE", s.p.Tenant, s.id)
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
	if _, err := s.workflowDates(ctx, dates); err != nil {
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
		case item.Failed && !due.After(s.workflowEnv.Now):
			// It came due and failed: the time of its next attempt stands.
		default: // a new time is a fresh start
			if _, err := s.db.Exec(ctx, "UPDATE sc_flow.scheduled_items SET due_at=$3,attempts=0,reclaims=0,last_error=NULL,updated_at=now() WHERE tenant_id=$1 AND id=$2", s.p.Tenant, item.ID, due); err != nil {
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
