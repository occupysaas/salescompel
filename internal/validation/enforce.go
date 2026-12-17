package validation

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/jackc/pgx/v5/pgtype"
	"reflect"
	"strconv"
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
	// Globals, VLOOKUP and CURRENCYRATE read the catalog's tenant (for the
	// principal's user): the two must agree, or a rule could read rows that
	// are not the principal's.
	if p.Tenant != p.Catalog.Tenant {
		return nil, fmt.Errorf("validation: principal tenant differs from its catalog's")
	}
	checks := make([]*formula.Checked, len(rules))
	current, prior := map[string]bool{}, map[string]bool{}
	for i, r := range rules {
		for _, ref := range r.Checked.Reads {
			f := ref.Field
			if len(ref.Path) > 0 {
				f = ref.Path[0]
			}
			current[f.Name] = true
		}
		for _, f := range r.Checked.Prior {
			prior[f.Name] = true
			current[f.Name] = true
		}
		checks[i] = r.Checked
	}
	zone := p.Location
	if zone == nil {
		zone = time.UTC
	}
	inputs := make([]formula.WriteRow, len(rows))
	for i, row := range rows {
		var err error
		inputs[i].IsNew = row.IsNew
		inputs[i].New, err = ruleCells(row.New, current)
		if err != nil {
			return nil, err
		}
		inputs[i].Old, err = ruleCells(row.Old, prior)
		if err != nil {
			return nil, err
		}
	}
	results, err := formula.EvalAll(ctx, q, p.Catalog, checks, object, formula.Env{Now: time.Now(), Zone: zone, User: p.User}, inputs)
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

func ruleCells(row map[string]any, fields map[string]bool) (map[string]any, error) {
	cells := make(map[string]any, len(fields))
	for field := range fields {
		value, ok := row[field]
		if !ok {
			continue
		}
		v := reflect.ValueOf(value)
		for v.IsValid() && v.Kind() == reflect.Pointer {
			v = v.Elem()
		}
		switch v.Kind() {
		case reflect.Invalid:
			value = nil
		case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
			value = json.Number(strconv.FormatInt(v.Int(), 10))
		case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
			value = json.Number(strconv.FormatUint(v.Uint(), 10))
		default:
			value = v.Interface()
		}
		if n, ok := value.(pgtype.Numeric); ok {
			var err error
			value, err = n.Value()
			if err != nil {
				return nil, err
			}
		}
		cells[field] = value
	}
	return cells, nil
}
