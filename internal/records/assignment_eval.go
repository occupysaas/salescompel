package records

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/assignment"
	"salescompel/internal/formula"
	"salescompel/internal/metadata"
)

// errAssignmentCriterion marks a criteria item the evaluation can't build.
var errAssignmentCriterion = errors.New("assignment criteria item cannot be evaluated")

// entryPlan is how one entry is decided: a formula (check is its index in
// the formula batch), criteria items (columns first to first+items of the
// criteria query) or neither, which always matches.
type entryPlan struct {
	formula      bool
	check        int
	first, items int
	filter       assignment.Expr
}

// matchEntry returns the rule's first entry that holds for the saved Lead,
// nil when none does (D76-06, D76-07). Every entry is built before anything
// runs: a rule with an item, filter or formula that can't be evaluated fails
// as a whole (fail closed). Activation refuses such rules, so only a rule
// named by ID reaches that failure.
func (s *saveState) matchEntry(ctx context.Context, rule assignment.Rule) (*assignment.Entry, error) {
	plans := make([]entryPlan, len(rule.Entries))
	var checks []*formula.Checked
	var cols []string
	args := []any{s.p.Tenant, s.id}
	opts := formula.Options{Type: formula.TBool, Blanks: formula.BlankAsBlank, Context: formula.ContextValidation}
	for i, e := range rule.Entries {
		switch {
		case strings.TrimSpace(e.Formula) != "":
			c, problems := formula.Compile(s.p.Catalog, assignmentObject, e.Formula, opts)
			if len(problems) > 0 || c == nil {
				return nil, invalidAssignmentRule()
			}
			plans[i] = entryPlan{formula: true, check: len(checks)}
			checks = append(checks, c)
		case len(e.Criteria) > 0:
			filter, err := e.Filter()
			if err != nil {
				return nil, invalidAssignmentRule()
			}
			plans[i] = entryPlan{first: len(cols), items: len(e.Criteria), filter: filter}
			for _, c := range e.Criteria {
				pred, next, err := assignmentPredicate(s.o, c, args)
				if err != nil {
					return nil, invalidAssignmentRule()
				}
				args = next
				cols = append(cols, "COALESCE(("+pred+"),false)")
			}
		}
	}
	items, err := s.criteriaResults(ctx, cols, args)
	if err != nil {
		return nil, err
	}
	var results []formula.Result
	for i := range rule.Entries {
		p := plans[i]
		match := true
		switch {
		case p.formula:
			// The formula batch runs only once an entry needs it.
			if results == nil {
				if results, err = s.assignmentFormulas(ctx, checks); err != nil {
					return nil, err
				}
			}
			// An error evaluating the formula for this record is no match
			// (assumed): the rule passed its checks at activation, and one
			// record's values should not stop the save.
			r := results[p.check]
			match = !r.Err && r.Value == true
		case p.items > 0:
			match = p.filter.Eval(items[p.first : p.first+p.items])
		}
		if match {
			return &rule.Entries[i], nil
		}
	}
	return nil, nil
}

// assignmentPredicate renders one criteria item over the saved Lead (alias
// r) with the roll-up filter builder, which gives it its list view meaning
// (D76-14). The field is the Lead's own, named bare or as Lead.Field; values
// are bind parameters numbered after args.
func assignmentPredicate(lead Object, c assignment.Criterion, args []any) (string, []any, error) {
	name := strings.TrimSpace(c.Field)
	if len(name) > len(assignmentObject)+1 && strings.EqualFold(name[:len(assignmentObject)+1], assignmentObject+".") {
		name = name[len(assignmentObject)+1:]
	}
	if c.ValueField != "" || strings.Contains(name, ".") {
		return "", nil, errAssignmentCriterion
	}
	f, ok := rollupDetailField(lead, name)
	if !ok || f.Column == "" {
		return "", nil, errAssignmentCriterion
	}
	col := "r." + pgx.Identifier{f.Column}.Sanitize()
	return rollupPredicate(lead, f, col, metadata.SummaryFilter{Field: f.Name, Operation: c.Operation, Value: c.Value}, args)
}

// criteriaResults decides every criteria item of the rule in one query over
// the saved row; no items run no query.
func (s *saveState) criteriaResults(ctx context.Context, cols []string, args []any) ([]bool, error) {
	if len(cols) == 0 {
		return nil, nil
	}
	out := make([]bool, len(cols))
	dest := make([]any, len(cols))
	for i := range out {
		dest[i] = &out[i]
	}
	err := s.db.QueryRow(ctx, "SELECT "+strings.Join(cols, ",")+" FROM "+s.o.TableSQL()+" r WHERE r.tenant_id=$1 AND r.id=$2", args...).Scan(dest...)
	if err != nil {
		return nil, dbError(err)
	}
	return out, nil
}

// assignmentFormulas evaluates the rule's formulas in one batch, in the
// validation context, over the saved row and the pre-write row on update.
// Only the fields the formulas read are passed, as validation.Enforce does.
func (s *saveState) assignmentFormulas(ctx context.Context, checks []*formula.Checked) ([]formula.Result, error) {
	current, prior := formulaFields(checks)
	row, err := hookRow(ctx, s.db, s.p, s.o, s.id, false)
	if err != nil {
		return nil, err
	}
	old := s.before
	if old == nil {
		old = s.slotOld
	}
	zone := s.p.Location
	if zone == nil {
		zone = time.UTC
	}
	in := formula.WriteRow{New: pickFields(row, current), Old: pickFields(old, prior), IsNew: s.op == "create"}
	results, err := formula.EvalAll(ctx, s.db, s.p.Catalog, checks, assignmentObject, formula.Env{Now: time.Now(), Zone: zone}, []formula.WriteRow{in})
	if err != nil {
		return nil, dbError(err)
	}
	if len(results) != 1 || len(results[0]) != len(checks) {
		return nil, errors.New("assignment rules: formula batch returned the wrong shape")
	}
	return results[0], nil
}

// pickFields copies the named fields of row; a nil row stays nil.
func pickFields(row map[string]any, names map[string]bool) map[string]any {
	if row == nil {
		return nil
	}
	out := make(map[string]any, len(names))
	for name := range names {
		if v, ok := row[name]; ok {
			out[name] = v
		}
	}
	return out
}

// formulaFields names the root fields checks read, of the current and of the
// prior row.
func formulaFields(checks []*formula.Checked) (map[string]bool, map[string]bool) {
	current, prior := map[string]bool{}, map[string]bool{}
	for _, c := range checks {
		for _, ref := range c.Reads {
			f := ref.Field
			if len(ref.Path) > 0 {
				f = ref.Path[0]
			}
			current[f.Name] = true
		}
		for _, f := range c.Prior {
			prior[f.Name] = true
			current[f.Name] = true
		}
	}
	return current, prior
}
