package records

import (
	"context"
	"errors"
	"maps"
	"math/big"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/fieldtype"
	"salescompel/internal/formula"
	"salescompel/internal/metadata"
	"salescompel/internal/workflow"
)

// maxWorkflowRounds is how often the rules are judged again after the first
// pass; Salesforce then stops without an error (observation 3b).
const maxWorkflowRounds = 5

// fieldUpdates runs the field updates of the rules that fire, and judges the
// rules again while an update marked for it changes a value. A rule fires at
// most once. It returns the rules that fired, round by round.
func (s *saveState) fieldUpdates(ctx context.Context, set *workflow.Set) ([]workflow.Rule, error) {
	rules, _, err := s.workflowRounds(ctx, set, nil)
	return rules, err
}

// A timed trigger supplies the first round's actions. Later rounds judge the
// active rules just as they would during a save.
func (s *saveState) workflowRounds(ctx context.Context, set *workflow.Set, initial []workflow.Rule) ([]workflow.Rule, bool, error) {
	var all []workflow.Rule
	wrote := false
	fired := map[string]bool{}
	for round := 0; round <= maxWorkflowRounds; round++ {
		rules := initial
		if round != 0 || initial == nil {
			var err error
			rules, err = s.judge(ctx, set, fired)
			if err != nil {
				return nil, false, err
			}
			for _, r := range rules {
				fired[r.ID] = true
			}
			all = append(all, rules...)
		}
		own, masters, marked, err := s.fieldValues(ctx, set, rules)
		if err != nil {
			return nil, false, err
		}
		again, err := s.workflowResave(ctx, own, marked)
		if err != nil {
			return nil, false, err
		}
		for _, m := range masters {
			unit(ctx).writesMaster(m)
			if _, err := s.systemResave(ctx, m.ref, m.data); err != nil {
				return nil, false, err
			}
		}
		if len(own)+len(masters) > 0 {
			wrote = true
			s.workflowRow, s.workflowMatches = nil, nil
		}
		if !again {
			break
		}
	}
	return all, wrote, nil
}

// workflowValue is the field update that stands for one field of the record
// or, when master is set, of its master.
type workflowValue struct {
	update workflow.FieldUpdate
	target workflowTarget
	check  int // its formula's index in the batch, or -1
}

// fieldValues gives the values the fired rules' updates change: those of the
// record and those of its masters, in lock order. Of two updates of one field
// the rule with the higher position stands, then the action whose name sorts
// last (D73-03a). Every value is worked out from the record as judge read it,
// so no update sees another one of its round. marked names the fields of own
// whose update asks to judge the rules again.
func (s *saveState) fieldValues(ctx context.Context, set *workflow.Set, fired []workflow.Rule) (own map[string]any, masters []masterUpdate, marked []string, err error) {
	var values []workflowValue
	for _, r := range fired {
		for _, u := range workflowUpdates(set, r) {
			v := workflowValue{update: u, check: -1}
			var ok bool
			if v.target, ok = updateTarget(s.p, s.o, u); !ok {
				return nil, nil, nil, fieldProblem("INVALID_FIELD_FOR_INSERT_UPDATE", "Invalid target field for field update.", u.Field)
			}
			values = slices.DeleteFunc(values, func(old workflowValue) bool { return old.target.same(v.target, s.workflowRow) })
			values = append(values, v)
		}
	}
	if len(values) == 0 {
		return nil, nil, nil, nil
	}
	results, err := s.updateFormulas(ctx, values)
	if err != nil {
		return nil, nil, nil, err
	}
	own = map[string]any{}
	above := map[masterKey]*masterUpdate{}
	for _, v := range values {
		f, row := v.target.field, s.workflowRow
		var m *masterUpdate
		if v.target.master != nil {
			id, _ := s.workflowRow[v.target.master.Name].(string)
			if id == "" {
				continue
			}
			key := masterKey{v.target.object.Name, id}
			if m = above[key]; m == nil {
				m = &masterUpdate{ref: masterRef{v.target.object, id, masterLevel(s.p, v.target.object)}, data: map[string]any{}}
				if m.row, err = masterRow(ctx, s.db, s.p, m.ref); err != nil {
					return nil, nil, nil, err
				}
				above[key] = m
			}
			if row = m.row; row == nil {
				continue
			}
		}
		value, err := s.updateValue(ctx, v, row[f.Name], results)
		if err != nil {
			return nil, nil, nil, err
		}
		if sameStored(f, value, row[f.Name]) {
			continue
		}
		if f.Kind().Numeric() && value != nil {
			// Later stages see the number as stored. The write refuses one
			// that is out of range.
			if stored, _, err := coerce(f, value); err == nil {
				value = stored
			}
		}
		if m != nil {
			m.data[f.Name] = value
			continue
		}
		own[f.Name] = value
		if v.update.Reevaluate {
			marked = append(marked, f.Name)
		}
	}
	for _, m := range above {
		if len(m.data) > 0 {
			masters = append(masters, *m)
		}
	}
	slices.SortFunc(masters, func(a, b masterUpdate) int {
		if lockBefore(a.ref, b.ref) {
			return -1
		}
		return 1
	})
	return own, masters, marked, nil
}

// workflowUpdates lists a rule's immediate field updates, by name.
func workflowUpdates(set *workflow.Set, r workflow.Rule) []workflow.FieldUpdate {
	var out []workflow.FieldUpdate
	for _, a := range r.Actions {
		if u, ok := set.Updates[a.Name]; ok && a.Type == "FieldUpdate" {
			out = append(out, u)
		}
	}
	slices.SortStableFunc(out, func(a, b workflow.FieldUpdate) int { return strings.Compare(a.Name, b.Name) })
	return out
}

// updateFormulas evaluates the formulas of values in one batch over the
// record, with the values before the caller's save as the prior ones.
func (s *saveState) updateFormulas(ctx context.Context, values []workflowValue) ([]formula.Result, error) {
	var checks []*formula.Checked
	for i, v := range values {
		if v.update.Operation != "Formula" {
			continue
		}
		c, problems := CompileWorkflowUpdate(s.p.Catalog, s.o.Name, v.target.field, v.update.Formula)
		if len(problems) > 0 || c == nil {
			return nil, updateFormulaError(v.target.field)
		}
		values[i].check = len(checks)
		checks = append(checks, c)
	}
	return s.workflowFormulas(ctx, checks, s.workflowRow, s.priorRow(), s.op == "create")
}

func updateFormulaError(f Field) error {
	return fieldProblem("FIELD_INTEGRITY_EXCEPTION", "The field update's formula can't be evaluated for this record: "+f.Label, f.Name)
}

// updateValue gives the value of one update in the shape a request sends.
// current is the target field's stored value.
func (s *saveState) updateValue(ctx context.Context, v workflowValue, current any, results []formula.Result) (any, error) {
	f := v.target.field
	switch v.update.Operation {
	case "Null":
		if f.Kind() == fieldtype.Checkbox {
			return false, nil
		}
		return nil, nil
	case "Literal":
		value, err := ParseWorkflowLiteral(f, v.update.Literal)
		if err != nil {
			return nil, err
		}
		return value, nil
	case "Formula":
		r := results[v.check]
		if r.Err {
			return nil, updateFormulaError(f)
		}
		value, ok := formulaValue(r.Value)
		if text, isText := value.(string); isText && f.Kind() == fieldtype.Percent {
			// A formula reads 25 percent as 0.25, and gives it so.
			n, isNumber := new(big.Rat).SetString(text)
			if ok = isNumber; ok {
				value = n.Mul(n, big.NewRat(100, 1)).FloatString(len(text))
			}
		}
		if !ok {
			return nil, updateFormulaError(f)
		}
		if value == nil && f.Kind() == fieldtype.Checkbox {
			value = false
		}
		return value, nil
	case "NextValue":
		return stepPicklist(f, current, 1), nil
	case "PreviousValue":
		return stepPicklist(f, current, -1), nil
	case "LookupValue":
		return s.lookupValue(ctx, v)
	}
	return nil, parseError(f, "Unsupported field update operation "+v.update.Operation)
}

// stepPicklist gives the active value next to current in the field's order.
// The last one, a blank and a value the field doesn't have stay as they are.
func stepPicklist(f Field, current any, step int) any {
	i := slices.IndexFunc(f.PicklistValues, func(p metadata.PicklistValue) bool { return p.Value == current })
	if i < 0 {
		return current
	}
	for i += step; i >= 0 && i < len(f.PicklistValues); i += step {
		if f.PicklistValues[i].Active {
			return f.PicklistValues[i].Value
		}
	}
	return current
}

// lookupValue finds a user by username or an active record type of the
// target's object by developer name.
func (s *saveState) lookupValue(ctx context.Context, v workflowValue) (any, error) {
	name := strings.TrimSpace(v.update.Lookup)
	query, args := "SELECT id FROM sc_setup.users WHERE tenant_id=$1 AND username_canonical=lower($2)", []any{s.p.Tenant, name}
	if strings.EqualFold(v.update.LookupType, "RecordType") {
		query = "SELECT id FROM sc_setup.record_types WHERE tenant_id=$1 AND lower(developer_name)=lower($2) AND sobject_type=$3 AND is_active"
		args = append(args, v.target.object.Name)
	}
	var id string
	err := s.db.QueryRow(ctx, query, args...).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fieldProblem("INVALID_CROSS_REFERENCE_KEY", "invalid cross reference id: "+name, v.target.field.Name)
	}
	return id, dbError(err)
}

// sameStored reports whether value is what the field holds. A value the field
// refuses never is, so that the write refuses it.
func sameStored(f Field, value, stored any) bool {
	a, _, err := coerce(f, value)
	if err != nil {
		return false
	}
	b, _, err := coerce(f, stored)
	if err != nil {
		return false
	}
	if at, ok := a.(time.Time); ok {
		bt, ok := b.(time.Time)
		return ok && at.Equal(bt)
	}
	return a == b
}

// workflowResave writes the updates of one round to the record and reports
// whether one of the marked fields changed: the object's hook can leave a value
// out, as the Amount of an Opportunity with products. Afterwards s holds the
// written values for the later stages and rounds.
func (s *saveState) workflowResave(ctx context.Context, data map[string]any, marked []string) (reevaluate bool, err error) {
	if len(data) == 0 {
		return false, nil
	}
	if _, moved := data["OwnerId"]; moved && s.transfer != nil {
		// The caller's own transfer comes first: an Account's Contacts follow
		// each move, and the last owner is the rule's.
		if err := s.transfer(); err != nil {
			return false, err
		}
		s.transfer = nil
	}
	r, err := s.systemResave(ctx, masterRef{Object: s.o, ID: s.id}, data)
	if err != nil {
		return false, err
	}
	s.data, s.extra = maps.Clone(s.data), maps.Clone(s.extra)
	if s.data == nil {
		s.data = map[string]any{}
	}
	if s.extra == nil {
		s.extra = map[string]any{}
	}
	for _, f := range s.o.Fields {
		if v, ok := r.data[f.Name]; ok {
			s.data[f.Name] = v
			reevaluate = reevaluate || slices.Contains(marked, f.Name) && !sameStored(f, v, s.workflowRow[f.Name])
			delete(s.extra, f.Column)
		}
	}
	maps.Copy(s.extra, r.extra) // values its hook derived, as Probability
	return reevaluate, nil
}

// systemResave writes data to the record of ref as a part of this save: the
// save of D73-03, with system access and without custom validation, flows or
// workflow rules. Its automation keeps the saving user's rights. It counts
// against no limit and is not an after-save entry.
func (s *saveState) systemResave(ctx context.Context, ref masterRef, data map[string]any) (*saveState, error) {
	return s.systemWrite(ctx, ref, data, maskWorkflowResave)
}

// systemWrite is systemResave with the stages of mask.
func (s *saveState) systemWrite(ctx context.Context, ref masterRef, data map[string]any, mask stageMask) (*saveState, error) {
	r := newSaveState(s.db, systemPrincipal(s.p), "update", ref.Object.Name, ref.ID, data, mask)
	r.mode, r.rules, r.resave = ModeSystem, false, true
	r.systemRecordType, _ = data["RecordTypeId"].(string)
	if _, ok := ctx.Value(automationCallerKey{}).(Principal); !ok {
		ctx = context.WithValue(ctx, automationCallerKey{}, s.p)
	}
	if blobFor(ctx, ref.Object.Name) != nil {
		ctx = context.WithValue(ctx, blobKey{}, nil) // the caller's body is stored already
	}
	r.ctx = ctx
	// The object's hook sees only values the fields accept, as for a caller.
	if err := Validate(r.p, ref.Object.Name, data, false); err != nil {
		if h := hooks[ref.Object.Name].ValidationError; h != nil {
			err = h(data, err)
		}
		return nil, err
	}
	if err := r.initializeWrite(ctx, ref.Object); err != nil {
		return nil, err
	}
	return r, runStages(r.ctx, r, SaveStages)
}

// ParseWorkflowLiteral reads a field update's literal value in the form the
// Metadata API holds it: 1, true, 0 or false for a checkbox, YYYY-MM-DD for a
// date, ISO 8601 for a date-time, a plain decimal for a number. The deploy
// check and the save share it. A text is not checked against the field's
// length or values: Salesforce accepts those at deploy (observation 1m) and
// refuses them when the rule runs.
func ParseWorkflowLiteral(f Field, literal string) (any, error) {
	switch f.Kind() {
	case fieldtype.Checkbox:
		switch literal {
		case "1", "true":
			return true, nil
		case "0", "false":
			return false, nil
		}
		return nil, parseError(f, "Expected true, false, 1 or 0")
	case fieldtype.Number, fieldtype.Percent, fieldtype.Date, fieldtype.DateTime, fieldtype.Email:
		if literal == "" {
			return nil, parseError(f, "Expected a value")
		}
		if _, _, err := coerce(f, literal); err != nil {
			return nil, err
		}
		return literal, nil
	case fieldtype.Text, fieldtype.TextArea, fieldtype.LongTextArea, fieldtype.Phone, fieldtype.Url, fieldtype.Picklist, fieldtype.PersonName:
		return literal, nil
	}
	return nil, parseError(f, "Unsupported literal value")
}

// CompileWorkflowUpdate compiles the formula of an update of field f, read on
// object: the rule's own object, also for an update of its master. A nil
// result without a problem means no formula fits the field.
func CompileWorkflowUpdate(snap *metadata.Snapshot, object string, f Field, source string) (*formula.Checked, []formula.Problem) {
	var typ formula.Type
	switch k := f.Kind(); {
	case k.Numeric():
		typ = formula.TNumber
	case k == fieldtype.Checkbox:
		typ = formula.TBool
	case k == fieldtype.Date:
		typ = formula.TDate
	case k == fieldtype.DateTime:
		typ = formula.TDateTime
	case k == fieldtype.Text, k == fieldtype.TextArea, k == fieldtype.LongTextArea, k == fieldtype.Phone, k == fieldtype.Url, k == fieldtype.Email, k == fieldtype.Picklist, k == fieldtype.PersonName:
		typ = formula.TText
	default:
		return nil, nil
	}
	return formula.Compile(snap, object, source, formula.Options{Type: typ, Context: formula.ContextValidation, Blanks: formula.BlankAsBlank})
}
