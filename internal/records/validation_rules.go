package records

import (
	"context"
	"maps"
	"salescompel/internal/formula"
	"salescompel/internal/validation"
)

type withoutRulesKey struct{}

func withoutRules(ctx context.Context) context.Context {
	return context.WithValue(ctx, withoutRulesKey{}, true)
}
func enforceWrite(ctx context.Context, db database, p Principal, o Object, id string, before, data, extra map[string]any) error {
	if !o.HasActiveValidationRules || p.Load && !p.LoadValidationRules || systemWrite(ctx) || ctx.Value(withoutRulesKey{}) == true {
		return nil
	}
	if id != "" && before == nil {
		var err error
		before, err = hookRow(ctx, db, p, o, id, true)
		if err != nil {
			return err
		}
	}
	current := map[string]any{}
	maps.Copy(current, before)

	for _, f := range o.Fields {
		if v, ok := data[f.Name]; ok {
			value, _, err := coerce(f, v)
			if err != nil {
				return err
			}
			current[f.Name] = value
		}
		if v, ok := extra[f.Column]; ok {
			current[f.Name] = v
		}
	}
	result, err := validation.Enforce(ctx, db, p, o.Name, []formula.WriteRow{{New: current, Old: before, IsNew: id == ""}})
	if err != nil {
		return err
	}
	return result[0]
}
