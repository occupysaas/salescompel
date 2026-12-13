package validation

import (
	"context"
	"fmt"
	"time"

	"salescompel/internal/contract"
	"salescompel/internal/formula"
	"salescompel/internal/policy"
)

// Enforce returns the ordered validation refusal, if any, for each proposed row.
func Enforce(ctx context.Context, q formula.Querier, p policy.Principal, object string, rows []formula.WriteRow) ([]error, error) {
	failures := make([]error, len(rows))
	rules, err := Active(ctx, q, p.Catalog, object)
	if err != nil {
		return nil, err
	}
	if len(rules) == 0 {
		return failures, nil
	}
	checks := make([]*formula.Checked, len(rules))
	for i, r := range rules {
		checks[i] = r.Checked
	}
	zone := p.Location
	if zone == nil {
		zone = time.UTC
	}
	results, err := formula.EvalAll(ctx, q, p.Catalog, checks, object, formula.Env{Now: time.Now(), Zone: zone}, rows)
	if err != nil {
		return nil, err
	}
	for i, row := range results {
		var first *contract.APIError
		for j, result := range row {
			if !result.Err && result.Value != true {
				continue
			}
			r := rules[j].Rule
			message := r.Message
			if result.Err {
				message = fmt.Sprintf("Validation Formula %q Invalid (Error evaluating formula)", r.Name)
			}
			fields := []string{}
			if r.DisplayField != "" {
				fields = append(fields, r.DisplayField)
			}
			e := &contract.APIError{Status: 400, Code: contract.ValidationException, Message: message, Fields: fields, FormulaRuntime: result.Err}
			if first == nil {
				first = e
				failures[i] = e
			} else {
				first.Additional = append(first.Additional, e)
			}
		}
	}
	return failures, nil
}
