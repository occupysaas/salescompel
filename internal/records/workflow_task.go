package records

import (
	"cmp"
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/fieldtype"
	"salescompel/internal/formula"
	"salescompel/internal/policy"
	"salescompel/internal/workflow"
)

// finishWorkflow runs what follows the last field update: the tasks of every
// rule that fired, in position order whatever round it fired in, and then the
// record's time-dependent items.
func (s *saveState) finishWorkflow(ctx context.Context, set *workflow.Set, fired []workflow.Rule) error {
	rules := slices.Clone(fired)
	slices.SortStableFunc(rules, func(a, b workflow.Rule) int { return cmp.Compare(a.Position, b.Position) })
	for _, r := range rules {
		if err := s.workflowTasks(ctx, set, r.Actions); err != nil {
			var api *APIError
			if errors.As(err, &api) && api.Status < 500 {
				named := *api
				named.Message = "Workflow rule " + r.Name + ": " + api.Message
				return &named
			}
			return err
		}
	}
	return s.maintainItems(ctx, set, fired)
}

// finalWorkflowRow reads the record again if an update was written after
// judge last read it. The row stays nil when automation deleted the record.
func (s *saveState) finalWorkflowRow(ctx context.Context) error {
	if s.workflowRow != nil {
		return nil
	}
	row, err := masterRow(ctx, s.db, s.p, masterRef{Object: s.o, ID: s.id})
	s.workflowRow = row
	return err
}

// workflowDates adds the values of the formula fields among names to
// workflowRow: they have no column. One that fails stays empty.
func (s *saveState) workflowDates(ctx context.Context, names []string) error {
	var fields []Field
	var checks []*formula.Checked
	for _, name := range names {
		f, ok := workflowField(s.o, name)
		if name == "" || !ok || f.Formula == nil {
			continue
		}
		if c, problems := formula.Compile(s.p.Catalog, s.o.Name, f.Formula.Source, formula.FieldOptions(f)); c != nil && len(problems) == 0 {
			fields, checks = append(fields, f), append(checks, c)
		}
	}
	results, err := s.workflowFormulas(ctx, checks, s.workflowRow, s.priorRow(), s.op == "create")
	if err != nil {
		return err
	}
	for i, f := range fields {
		s.workflowRow[f.Name] = nil
		if value, ok := formulaValue(results[i].Value); ok && !results[i].Err {
			s.workflowRow[f.Name] = value
		}
	}
	return nil
}

// workflowTasks creates the tasks among refs on the record's final values,
// with system access and the automation of any task (D73-05). Like the second
// save they count against no limit: a batch of 200 records would otherwise
// pass the limit on statements with one rule. An action of another type, a
// task for a role or team, and one for the account of a record without an
// account do nothing.
func (s *saveState) workflowTasks(ctx context.Context, set *workflow.Set, refs []workflow.ActionRef) error {
	for _, ref := range refs {
		task, ok := set.Tasks[ref.Name]
		if ref.Type != "Task" || !ok {
			continue
		}
		if err := s.finalWorkflowRow(ctx); err != nil || s.workflowRow == nil {
			return err
		}
		owner, ok, err := s.taskOwner(ctx, task)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		if err := s.workflowDates(ctx, []string{task.OffsetField}); err != nil {
			return err
		}
		data := map[string]any{"Subject": task.Subject, "IsReminderSet": true, "TaskSubtype": "Task", "OwnerId": owner}
		for name, value := range map[string]string{"Description": task.Description, "Priority": task.Priority, "Status": task.Status} {
			if value != "" {
				data[name] = value
			}
		}
		if s.o.Name == "Contact" || s.o.Name == "Lead" {
			data["WhoId"] = s.id
		} else {
			data["WhatId"] = s.id
		}
		offset := workflow.TimeTrigger{Field: task.OffsetField, Unit: "Days", Offset: task.DueOffset}
		if due, ok := workflowDue(offset, s.workflowRow, s.workflowEnv.Now, s.workflowEnv.Zone); ok {
			data["ActivityDate"] = due.Format(time.DateOnly)
		}
		a := s.automation(ctx)
		p, err := a.caller(ModeSystem)
		if err != nil {
			return err
		}
		if _, err = a.writeRow(ctx, p, ModeSystem, "create", "Task", "", data); err != nil {
			return err
		}
	}
	return nil
}

// taskOwner finds the user a task is for. It reports false when there is
// nobody to assign it to.
func (s *saveState) taskOwner(ctx context.Context, t workflow.Task) (string, bool, error) {
	field := "OwnerId"
	ref := masterRef{Object: s.o, ID: s.id}
	row := s.workflowRow
	switch strings.ToLower(t.AssignedToType) {
	case "user":
		var id string
		err := s.db.QueryRow(ctx, "SELECT id FROM sc_setup.users WHERE tenant_id=$1 AND username_canonical=lower($2) AND is_active", s.p.Tenant, strings.TrimSpace(t.AssignedTo)).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return "", false, crossReference("OwnerId")
		}
		return id, true, dbError(err)
	case "owner":
	case "creator":
		field = "CreatedById"
	case "accountowner", "accountcreator":
		if strings.EqualFold(t.AssignedToType, "accountCreator") {
			field = "CreatedById"
		}
		ref.ID, _ = row["AccountId"].(string)
		if ref.ID == "" {
			return "", false, nil
		}
		var err error
		if ref.Object, err = s.p.Catalog.Object("Account"); err != nil {
			return "", false, err
		}
		if row, err = masterRow(ctx, s.db, s.p, ref); err != nil {
			return "", false, err
		}
	default:
		return "", false, nil
	}
	// A detail belongs to its master's owner, whatever its own column holds.
	for field == "OwnerId" {
		up, ok := policy.ControllingField(ref.Object)
		if !ok || up.Kind() != fieldtype.MasterDetail || len(up.ReferenceTo) != 1 {
			break
		}
		ref.ID, _ = row[up.Name].(string)
		var err error
		if ref.Object, err = s.p.Catalog.Object(up.ReferenceTo[0]); err != nil {
			return "", false, err
		}
		if row, err = masterRow(ctx, s.db, s.p, ref); err != nil {
			return "", false, err
		}
	}
	id, _ := row[field].(string)
	if id == "" {
		return "", false, crossReference("OwnerId")
	}
	return id, true, nil
}
