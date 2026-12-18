package records

import (
	"context"
	"errors"
	"maps"
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/assignment"
	"salescompel/internal/recordid"
)

// AutoAssignMode says which assignment rule, if any, a save runs (Plan 76).
type AutoAssignMode int

const (
	// AutoAssignNone runs no rule; it is what an unset choice means.
	AutoAssignNone AutoAssignMode = iota
	// AutoAssignActive runs the object's active rule, if it has one.
	AutoAssignActive
	// AutoAssignRule runs the rule named by RuleID, which must be the
	// object's active rule (D76-09).
	AutoAssignRule
)

// AutoAssign is a request's assignment rule choice. RuleID is used only with
// AutoAssignRule.
type AutoAssign struct {
	Mode   AutoAssignMode
	RuleID string
}

type autoAssignKey struct{}

// WithAutoAssign sets the assignment rule choice for every record save made
// with ctx, the saves of automation included (D76-19).
func WithAutoAssign(ctx context.Context, a AutoAssign) context.Context {
	return context.WithValue(ctx, autoAssignKey{}, a)
}

// autoAssign is ctx's choice, AutoAssignNone when none was set.
func autoAssign(ctx context.Context) AutoAssign {
	a, _ := ctx.Value(autoAssignKey{}).(AutoAssign)
	return a
}

// assignmentObject is the one object whose assignment rules run (D76-01).
const assignmentObject = "Lead"

// assignmentRulePrefix is the key prefix of AssignmentRule IDs.
const assignmentRulePrefix = "01Q"

// invalidAssignmentRule is the error for a rule ID that names no active Lead
// rule of the tenant, and for a named rule that can't be evaluated. A function, so
// each failure gets its own error value.
func invalidAssignmentRule() error {
	return invalid("INVALID_CROSS_REFERENCE_KEY", "Invalid assignment rule ID")
}

// assignmentApplies reports whether this save runs an assignment rule: a
// create or update of a Lead that writes the record (never a master save),
// outside a data load (D76-11), not the owner resave itself, with a choice.
func (s *saveState) assignmentApplies(ctx context.Context) bool {
	return (s.op == "create" || s.op == "update") && strings.EqualFold(s.object, assignmentObject) &&
		s.mask[StageSave] && !s.p.Load && !s.resave && autoAssign(ctx).Mode != AutoAssignNone
}

// assign runs the assignment-rules stage: the chosen rule's first matching
// entry names the Lead's owner, and a different owner is set by a resave of
// the same record in system mode (D76-06, D76-07, D76-08).
func (s *saveState) assign(ctx context.Context) error {
	if !s.assignmentApplies(ctx) {
		return nil
	}
	rule, err := s.assignmentRule(ctx)
	if err != nil || rule == nil {
		return err
	}
	entry, err := s.matchEntry(ctx, *rule)
	if err != nil || entry == nil {
		return err
	}
	user, err := s.assignee(ctx, *entry)
	if err != nil {
		return err
	}
	owner, ok := rollupDetailField(s.o, "OwnerId")
	if !ok || owner.Column == "" {
		return errors.New("assignment rules: Lead has no owner field")
	}
	var current *string
	if err = s.db.QueryRow(ctx, "SELECT "+pgx.Identifier{owner.Column}.Sanitize()+" FROM "+s.o.TableSQL()+
		" WHERE tenant_id=$1 AND id=$2", s.p.Tenant, s.id).Scan(&current); err != nil {
		return dbError(err)
	}
	if current != nil && *current == user {
		return nil
	}
	return s.reassign(ctx, user, owner)
}

// assignmentRule loads the rule the choice names; nil means none runs.
func (s *saveState) assignmentRule(ctx context.Context) (*assignment.Rule, error) {
	choice := autoAssign(ctx)
	switch choice.Mode {
	case AutoAssignActive:
		rule, err := assignment.Active(ctx, s.db, s.p.Catalog, assignmentObject)
		if err != nil {
			return nil, dbError(err)
		}
		return rule, nil
	case AutoAssignRule:
		id, err := recordid.Normalize(assignmentRulePrefix, choice.RuleID)
		if err != nil {
			return nil, invalidAssignmentRule()
		}
		// Only the active rule may be named (D76-09): an inactive rule could
		// name any Lead reader, and the resave moves the Lead without the
		// caller's transfer right.
		rule, err := assignment.Active(ctx, s.db, s.p.Catalog, assignmentObject)
		if err != nil {
			return nil, dbError(err)
		}
		if rule == nil || rule.ID != id {
			return nil, invalidAssignmentRule()
		}
		return rule, nil
	}
	// An unknown mode is a caller's mistake: fail closed.
	return nil, invalidAssignmentRule()
}

// assignee resolves the winning entry's user (D76-13) and applies the owner
// rule to it. A queue can't own a Lead yet (G76-01).
func (s *saveState) assignee(ctx context.Context, e assignment.Entry) (string, error) {
	if strings.EqualFold(strings.TrimSpace(e.AssignedToType), "Queue") {
		return "", crossReference("OwnerId")
	}
	// The lookup metadeploy's assigneeProblem uses at activation.
	var user string
	err := s.db.QueryRow(ctx, `SELECT id FROM sc_setup.users WHERE tenant_id=$1 AND (id=$2 OR username_canonical=lower($2))
 ORDER BY id=$2 DESC,id LIMIT 1`, s.p.Tenant, strings.TrimSpace(e.AssignedTo)).Scan(&user)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", crossReference("OwnerId")
	}
	if err != nil {
		return "", dbError(err)
	}
	if err = checkOwner(ctx, s.db, s.p, assignmentObject, user); err != nil {
		return "", err
	}
	return user, nil
}

// reassign saves the Lead again with only OwnerId, in system mode. Only the
// transfer check (checkUpdate, in initializeWrite) runs with the caller's
// principal plus Modify All Data, so record access can't refuse the owner
// change; checkUpdate sets the resave's transfer, so manual shares go at its
// sharing stage. The resave's stages then run as the caller, so field checks
// and the automation of its trigger stages have the caller's rights, not
// Modify All Data. checkOwner still applies to the new owner. The resave
// skips custom validation rules and this stage, counts against no limit
// (D65-03) and is not an after-save entry. The outer save's later stages then
// read the new owner from its data.
func (s *saveState) reassign(ctx context.Context, user string, owner Field) error {
	r := newSaveState(s.db, systemPrincipal(s.p), "update", assignmentObject, s.id, map[string]any{"OwnerId": user}, maskAssignmentResave)
	r.mode, r.rules, r.resave, r.ctx = ModeSystem, false, true, ctx
	if err := r.initializeWrite(ctx, s.o); err != nil {
		return err
	}
	r.p = s.p
	if err := runStages(r.ctx, r, SaveStages); err != nil {
		return err
	}
	s.data = maps.Clone(s.data)
	if s.data == nil {
		s.data = map[string]any{}
	}
	// The owner the resave wrote: a before trigger in it may have set
	// another one, which checkOwner checked as it did user.
	s.data["OwnerId"] = r.data["OwnerId"]
	s.extra = maps.Clone(s.extra)
	delete(s.extra, owner.Column)
	return nil
}
