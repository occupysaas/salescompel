package records

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"salescompel/internal/assignment"
	"salescompel/internal/fieldtype"
	"salescompel/internal/formula"
	"salescompel/internal/workflow"
)

// workflowItem is one criteria item of a rule. The table has no column for a
// formula field, so check is its index in the formula batch, or -1.
type workflowItem struct {
	criterion assignment.Criterion
	field     Field
	check     int
}

// matches decides each rule's criteria for one set of field values; judge
// calls it for the new and the prior row, so the two can't disagree. It runs
// at most one formula batch and one criteria query for all the rules. A rule
// that can't be built doesn't match: activation refuses it, and it must not
// stop the save. A formula error for this record is no match either.
func (s *saveState) matches(ctx context.Context, rules []workflow.Rule, row, prior map[string]any, isNew bool) ([]bool, error) {
	match := make([]bool, len(rules))
	plans := make([]entryPlan, len(rules))
	items := make([][]workflowItem, len(rules))
	var checks []*formula.Checked
	for i, r := range rules {
		if strings.TrimSpace(r.Formula) != "" {
			opts := formula.Options{Type: formula.TBool, Blanks: formula.BlankAsBlank, Context: formula.ContextValidation}
			if c, problems := formula.Compile(s.p.Catalog, s.o.Name, r.Formula, opts); c != nil && len(problems) == 0 {
				plans[i] = entryPlan{formula: true, check: len(checks)}
				checks = append(checks, c)
			}
			continue
		}
		filter, err := assignment.ParseBooleanFilter(r.BooleanFilter, len(r.Criteria))
		if err != nil {
			continue
		}
		built, fields, ok := s.workflowItems(r.Criteria, len(checks))
		if !ok {
			continue
		}
		plans[i].filter, items[i] = filter, built
		checks = append(checks, fields...)
	}

	results, err := s.workflowFormulas(ctx, checks, row, prior, isNew)
	if err != nil {
		return nil, err
	}

	var args []any
	var cols []string
	for i := range rules {
		if len(items[i]) == 0 {
			continue
		}
		preds, next, ok := s.workflowPredicates(items[i], row, results, args)
		if !ok {
			continue
		}
		plans[i].first, plans[i].items = len(cols), len(preds)
		cols, args = append(cols, preds...), next
	}
	hits := make([]bool, len(cols))
	if len(cols) > 0 {
		dest := make([]any, len(cols))
		for i := range hits {
			dest[i] = &hits[i]
		}
		if err := s.db.QueryRow(ctx, "SELECT "+strings.Join(cols, ","), args...).Scan(dest...); err != nil {
			return nil, dbError(err)
		}
	}
	for i, p := range plans {
		switch {
		case p.formula:
			r := results[p.check]
			match[i] = !r.Err && r.Value == true
		case p.items > 0:
			match[i] = p.filter.Eval(hits[p.first : p.first+p.items])
		}
	}
	return match, nil
}

// workflowFormulas evaluates checks over one record in one batch. Without
// checks it runs no query.
func (s *saveState) workflowFormulas(ctx context.Context, checks []*formula.Checked, row, prior map[string]any, isNew bool) ([]formula.Result, error) {
	if len(checks) == 0 {
		return nil, nil
	}
	current, old := formulaFields(checks)
	in := formula.WriteRow{New: pickFields(row, current), Old: pickFields(prior, old), IsNew: isNew}
	batch, err := formula.EvalAll(ctx, s.db, s.p.Catalog, checks, s.o.Name, s.workflowEnv, []formula.WriteRow{in})
	if err != nil {
		return nil, dbError(err)
	}
	if len(batch) != 1 || len(batch[0]) != len(checks) {
		return nil, errors.New("workflow rules: formula batch returned the wrong shape")
	}
	return batch[0], nil
}

// workflowItems resolves a rule's criteria. The second result holds the
// formula fields among them, whose batch indexes start at first.
func (s *saveState) workflowItems(criteria []assignment.Criterion, first int) ([]workflowItem, []*formula.Checked, bool) {
	var items []workflowItem
	var checks []*formula.Checked
	for _, c := range criteria {
		f, ok := workflowField(s.o, c.Field)
		if !ok || f.Column == "" {
			return nil, nil, false
		}
		item := workflowItem{criterion: c, field: f, check: -1}
		if f.Formula != nil {
			// Compiled as the query source does, so both read one value.
			check, problems := formula.Compile(s.p.Catalog, s.o.Name, f.Formula.Source, formula.FieldOptions(f))
			if check == nil || len(problems) > 0 {
				return nil, nil, false
			}
			item.check = first + len(checks)
			checks = append(checks, check)
		}
		items = append(items, item)
	}
	return items, checks, true
}

// workflowPredicates renders a rule's criteria over typed bind parameters
// numbered after args, so one builder serves values that are in no table. ok
// is false when an item can't be built or its formula field fails.
func (s *saveState) workflowPredicates(items []workflowItem, row map[string]any, results []formula.Result, args []any) ([]string, []any, bool) {
	var preds []string
	for _, item := range items {
		value := row[item.field.Name]
		if item.check >= 0 {
			if results[item.check].Err {
				return nil, nil, false
			}
			value = results[item.check].Value
		}
		if item.field.Kind().Numeric() && value != nil {
			value = fmt.Sprint(value) // json.Number, or a formula's text
		}
		col := fmt.Sprintf("($%d%s)", len(args)+1, workflowCast(item.field))
		if item.check >= 0 {
			col = formula.StoredSQL(item.field, col)
		}
		pred, next, err := workflowPredicate(s.p.Tenant, s.o, col, item.field, item.criterion, append(args, value), s.workflowEnv.Now, s.workflowEnv.Zone)
		if err != nil {
			return nil, nil, false
		}
		preds, args = append(preds, pred), next
	}
	return preds, args, true
}

func workflowCast(f Field) string {
	if f.Kind().Numeric() {
		return "::numeric"
	}
	switch f.Kind() {
	case fieldtype.Date:
		return "::date"
	case fieldtype.DateTime:
		return "::timestamptz"
	case fieldtype.Checkbox:
		return "::boolean"
	}
	return "::text"
}
