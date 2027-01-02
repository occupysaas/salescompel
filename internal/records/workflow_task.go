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
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"salescompel/internal/workflow"
)

// finishWorkflow runs what follows the last field update: the tasks and the
// outbound messages of every rule that fired, in position order whatever round
// it fired in, and then the record's time-dependent items.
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
		if err := s.workflowMessages(ctx, set, r.Actions); err != nil {
			return err
		}
	}
	return s.maintainItems(ctx, set, fired)
}

// finalWorkflowRow reads the record again if an update or a task was written
// since. The row stays nil when automation deleted the record.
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
// It returns the first field whose formula could not be evaluated.
func (s *saveState) workflowDates(ctx context.Context, names []string) (faulty string, err error) {
	var fields []Field
	var checks []*formula.Checked
	for _, name := range names {
		f, ok := workflowField(s.o, name)
		if name == "" || !ok || f.Formula == nil {
			continue
		}
		if c, problems := formula.Compile(s.p.Catalog, s.o.Name, f.Formula.Source, formula.FieldOptions(f)); c != nil && len(problems) == 0 {
			fields, checks = append(fields, f), append(checks, c)
		} else if faulty == "" {
			faulty = f.Name
		}
	}
	results, err := s.workflowFormulas(ctx, checks, s.workflowRow, s.priorRow(), s.op == "create")
	if err != nil {
		return "", err
	}
	for i, f := range fields {
		s.workflowRow[f.Name] = nil
		if results[i].Err && faulty == "" {
			faulty = f.Name
		}
		if value, ok := formulaValue(results[i].Value); ok && !results[i].Err {
			s.workflowRow[f.Name] = value
		}
	}
	return faulty, nil
}

// workflowTasks creates the tasks among refs on the record's final values,
// with system access and the automation of any task (D73-05). Like the second
// save they count against no limit: a batch of 200 records would otherwise
// pass the limit on statements with one rule. An action of another type, a
// task that can't run and one for the account of a record without an account
// do nothing.
func (s *saveState) workflowTasks(ctx context.Context, set *workflow.Set, refs []workflow.ActionRef) error {
	for _, ref := range refs {
		task, ok := set.Tasks[ref.Name]
		if ref.Type != "Task" || !ok {
			continue
		}
		if code, _ := CheckWorkflowTask(s.p.Catalog, s.o, task); code != "" {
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
		if _, err := s.workflowDates(ctx, []string{task.OffsetField}); err != nil {
			return err
		}
		data := map[string]any{"Subject": task.Subject, "IsReminderSet": true, "TaskSubtype": "Task", "OwnerId": owner}
		for name, value := range map[string]string{"Description": task.Description, "Priority": task.Priority, "Status": task.Status} {
			if value != "" {
				data[name] = value
			}
		}
		data[taskRelation(s.p.Catalog, s.o)] = s.id
		if _, wall, ok := workflowBase(task.OffsetField, s.workflowRow, s.workflowEnv.Now, s.workflowEnv.Zone); ok {
			data["ActivityDate"] = wall.AddDate(0, 0, task.DueOffset).Format(time.DateOnly)
		}
		a := s.automation(ctx)
		p, err := a.caller(ModeSystem)
		if err != nil {
			return err
		}
		if _, err = a.writeRow(ctx, p, ModeSystem, "create", "Task", "", data); err != nil {
			return err
		}
		s.workflowRow, s.workflowMatches = nil, nil // its automation can write the record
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
		id, err := s.taskAssignee(ctx, strings.ToLower(strings.TrimSpace(t.AssignedTo)))
		return id, err == nil, err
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
		up, ok := ownerMaster(ref.Object)
		if !ok {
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

// forgetAssignees drops the checked task assignees: a user, a permission or
// the chunk has changed.
func (u *saveContext) forgetAssignees() {
	if u != nil {
		u.workflowDefinitions.assignees = nil
	}
}

// ownsTasks reports whether taskAssignee has found that the user can own
// tasks, and nothing has changed since.
func (u *saveContext) ownsTasks(user string) bool {
	if u == nil {
		return false
	}
	for _, id := range u.workflowDefinitions.assignees {
		if id == user {
			return true
		}
	}
	return false
}

// taskAssignee finds the user with a username and checks that the user can
// own tasks, once per chunk of saves: many records name the same one.
func (s *saveState) taskAssignee(ctx context.Context, username string) (string, error) {
	cache := &unit(ctx).workflowDefinitions
	if id, ok := cache.assignees[username]; ok {
		return id, nil
	}
	var id string
	err := s.db.QueryRow(ctx, "SELECT id FROM sc_setup.users WHERE tenant_id=$1 AND username_canonical=lower($2) AND is_active", s.p.Tenant, username).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", crossReference("OwnerId")
	}
	if err != nil {
		return "", dbError(err)
	}
	if err := checkOwner(ctx, s.db, s.p, "Task", id); err != nil {
		return "", err
	}
	if cache.assignees == nil {
		cache.assignees = map[string]string{}
	}
	cache.assignees[username] = id
	return id, nil
}

// CheckWorkflowTask says why a rule on o can never create task, with the code
// activation reports, or returns no code. The save skips such a task.
func CheckWorkflowTask(snap *metadata.Snapshot, o Object, task workflow.Task) (code, message string) {
	if taskRelation(snap, o) == "" {
		return "action-unsupported", "A task can't be related to " + o.Name + " records"
	}
	switch strings.ToLower(task.AssignedToType) {
	case "user", "creator":
	case "owner":
		if !hasWorkflowOwner(snap, o) {
			return "assignee-unsupported", o.Name + " records have no owner to assign a task to"
		}
	case "accountowner", "accountcreator":
		if _, ok := rollupDetailField(o, "AccountId"); !ok {
			return "assignee-unsupported", "Task requires an account"
		}
	default:
		return "assignee-unsupported", "Unsupported task assignee: " + task.AssignedToType
	}
	return "", ""
}

// taskRelation is the field of Task that can point at o's records, or "".
func taskRelation(snap *metadata.Snapshot, o Object) string {
	for _, name := range []string{"WhoId", "WhatId"} {
		if f, err := snap.Field("Task", name); err == nil && slices.Contains(f.ReferenceTo, o.Name) {
			return name
		}
	}
	if o.Prefix == "" {
		// One the deploy being checked creates: it gets a key prefix, and is
		// listed if activities take it.
		o.Prefix = "new"
		if metadata.ActivityTarget(o) {
			return "WhatId"
		}
	}
	return ""
}

// hasWorkflowOwner reports whether taskOwner finds an owner for o's records:
// their own, or for a detail the master's.
func hasWorkflowOwner(snap *metadata.Snapshot, o Object) bool {
	for {
		up, ok := ownerMaster(o)
		if !ok {
			_, ok = rollupDetailField(o, "OwnerId")
			return ok
		}
		var err error
		if o, err = snap.Object(up.ReferenceTo[0]); err != nil {
			return false
		}
	}
}

// ownerMaster is the field naming the master whose owner a detail shares.
func ownerMaster(o Object) (Field, bool) {
	up, ok := policy.ControllingField(o)
	return up, ok && up.Kind() == fieldtype.MasterDetail && len(up.ReferenceTo) == 1
}
