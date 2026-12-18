package metadeploy

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/assignment"
	"salescompel/internal/contract"
	"salescompel/internal/mdapi"
	"salescompel/internal/metadata"
)

// isLeadRules reports the Lead AssignmentRules container, the one assignment
// rule file SalesCompel parses (D76-01). Other objects' files stay stored.
func isLeadRules(kind, name string) bool {
	return kind == "AssignmentRules" && strings.EqualFold(name, assignmentObject)
}

// assignmentRules validates an AssignmentRules file. A Lead file is parsed and
// replaces Lead's rules (D76-03); its declared-active rule is activated only
// when CheckAssignmentRule passes, otherwise every rule is stored inactive and
// a Warning says why (D76-05). Validate decides; apply only writes.
func assignmentRules(ctx context.Context, s *Snapshot, c mdapi.Component) ([]mdapi.DeployMessage, *Step) {
	if !isLeadRules(c.Type, c.FullName) {
		return stored(ctx, s, c)
	}
	raw := s.Files[c.FileName]
	rules, err := assignment.Parse(assignmentObject, raw)
	if errors.Is(err, assignment.ErrTwoActive) {
		return failure(c, "Only one assignment rule can be active for Lead.")
	}
	if err != nil {
		return failure(c, "Invalid AssignmentRules: "+err.Error())
	}
	var ms []mdapi.DeployMessage
	activate := ""
	for _, r := range rules {
		if !r.DeclaredActive {
			continue
		}
		report, err := checkAssignment(ctx, s.Tx, &s.Snapshot, r, true)
		if err != nil {
			return failure(c, err.Error())
		}
		if report.Runs {
			activate = r.Name
		} else {
			ms = append(info(c), warning(c, fmt.Sprintf("Assignment rule %s was stored inactive: %s.", r.Name, reasonList(report.Reasons))))
		}
		for _, w := range report.Warnings {
			ms = append(ms, warning(c, fmt.Sprintf("Assignment rule %s: %s (%s).", r.Name, w.Message, w.Code)))
		}
	}
	return ms, &Step{func(ctx context.Context, tx pgx.Tx) (bool, bool, error) {
		return applyAssignmentRules(ctx, tx, s, c, raw, rules, activate)
	}}
}

// applyAssignmentRules stores the file's bytes, replaces Lead's rules (all
// inactive) and turns on the rule validate chose, if any.
func applyAssignmentRules(ctx context.Context, tx pgx.Tx, s *Snapshot, c mdapi.Component, raw []byte, rules []assignment.Rule, activate string) (bool, bool, error) {
	before, err := assignment.List(ctx, tx, assignmentObject)
	if err != nil {
		return false, false, err
	}
	changed, created, err := storeBytes(ctx, tx, s.Tenant, s.User, c, raw)
	if err != nil {
		return false, false, err
	}
	// One stored file per object: the same name in another case goes.
	tag, err := tx.Exec(ctx, "delete from sc_setup.metadata_components where tenant_id=$1 and type=$2 and lower(full_name)=lower($3) and full_name<>$3", s.Tenant, c.Type, c.FullName)
	if err != nil {
		return false, false, err
	}
	saved, err := assignment.Replace(ctx, tx, assignmentObject, rules, s.User)
	if err != nil {
		return false, false, err
	}
	if activate != "" {
		if err = activateChecked(ctx, tx, s.Tenant, saved, activate); err != nil {
			return false, false, err
		}
	}
	after, err := assignment.List(ctx, tx, assignmentObject)
	if err != nil {
		return false, false, err
	}
	return changed || tag.RowsAffected() > 0 || !reflect.DeepEqual(before, after), created, nil
}

// activateChecked turns on the stored rule named name after checking it once
// more in tx: an assignee may have changed since validation. A rule that no
// longer passes fails the deploy rather than run (D76-05).
func activateChecked(ctx context.Context, tx pgx.Tx, tenant string, saved []assignment.Rule, name string) error {
	for _, r := range saved {
		if !strings.EqualFold(r.Name, name) {
			continue
		}
		snap, err := metadata.LoadSnapshot(ctx, tx, tenant)
		if err != nil {
			return err
		}
		report, err := checkAssignment(ctx, tx, &snap, r, true)
		if err != nil {
			return err
		}
		if !report.Runs {
			return fmt.Errorf("assignment rule %s can no longer be activated: %s", r.Name, reasonList(report.Reasons))
		}
		return assignment.SetActive(ctx, tx, r.ID, true)
	}
	return fmt.Errorf("assignment rule %s was not stored", name)
}

// recheckAssignment runs at the end of a deploy's apply, after every
// operation: a later operation of the same deploy (a field deleted or changed,
// a post-destructive change) can leave the active Lead rule unable to run.
// Then the deploy fails and rolls back (D76-05). The assignees are checked
// again only when the deploy carried the Lead file, as activateChecked does;
// a deploy that only changes users or permissions is not refused for them
// (an assignee losing access while assigned is G76-12).
func recheckAssignment(ctx context.Context, tx pgx.Tx, tenant string, ops []operation) error {
	rules, err := assignment.List(ctx, tx, assignmentObject)
	if err != nil {
		return err
	}
	users := false
	for _, op := range ops {
		users = users || !op.deletion && isLeadRules(op.c.Type, op.c.FullName)
	}
	for _, r := range rules {
		if !r.Active {
			continue
		}
		snap, err := metadata.LoadSnapshot(ctx, tx, tenant)
		if err != nil {
			return err
		}
		report, err := checkAssignment(ctx, tx, &snap, r, users)
		if err != nil {
			return err
		}
		if !report.Runs {
			return fmt.Errorf("the active assignment rule %s would no longer run after this deploy: %s", r.Name, reasonList(report.Reasons))
		}
	}
	return nil
}

// destructiveAssignment deletes the Lead file and its rules. handled is false
// for another object's file, which takes the stored component path. A Lead
// file with an active rule is refused (assumed): the rule would stop running
// while no file names it.
func destructiveAssignment(ctx context.Context, s *Snapshot, c mdapi.Component) (msgs []mdapi.DeployMessage, step *Step, handled bool) {
	if !isLeadRules(c.Type, c.FullName) {
		return nil, nil, false
	}
	rules, err := assignment.List(ctx, s.Tx, assignmentObject)
	if err != nil {
		m, _ := failure(c, err.Error())
		return m, nil, true
	}
	if name := activeRuleName(rules); name != "" {
		m, _ := failure(c, activeDeleteText(name))
		return m, nil, true
	}
	var exists bool
	if err = s.Tx.QueryRow(ctx, "select exists(select from sc_setup.metadata_components where tenant_id=$1 and type=$2 and lower(full_name)=lower($3))", s.Tenant, c.Type, c.FullName).Scan(&exists); err != nil {
		m, _ := failure(c, err.Error())
		return m, nil, true
	}
	if !exists && len(rules) == 0 {
		m, _ := missingComponent(c)
		return m, nil, true
	}
	return nil, &Step{func(ctx context.Context, tx pgx.Tx) (bool, bool, error) {
		rules, err := assignment.List(ctx, tx, assignmentObject)
		if err != nil {
			return false, false, err
		}
		if name := activeRuleName(rules); name != "" {
			return false, false, contract.Invalid("DELETE_FAILED", activeDeleteText(name))
		}
		if _, err = tx.Exec(ctx, "delete from sc_setup.metadata_components where tenant_id=$1 and type=$2 and lower(full_name)=lower($3)", s.Tenant, c.Type, c.FullName); err != nil {
			return false, false, err
		}
		if err = assignment.DeleteObject(ctx, tx, assignmentObject); err != nil {
			return false, false, err
		}
		return true, false, nil
	}}, true
}

func activeRuleName(rules []assignment.Rule) string {
	for _, r := range rules {
		if r.Active {
			return r.Name
		}
	}
	return ""
}

func activeDeleteText(name string) string {
	return "Cannot delete the active assignment rule " + name + "."
}
