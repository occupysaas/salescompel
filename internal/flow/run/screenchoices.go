package run

import (
	"errors"
	"fmt"
	"slices"
	"strings"

	"salescompel/internal/flow"
	"salescompel/internal/flow/value"
	"salescompel/internal/metadata"
	"salescompel/internal/records"
	"salescompel/internal/soql"
)

type offeredChoice struct {
	Chosen
	value value.Value
}

func (d *screenReader) choices(f flow.ScreenField) ([]offeredChoice, error) {
	var out []offeredChoice
	for _, ref := range f.Choices {
		if ch := d.g.Choices[ref]; ch != nil {
			v := d.operand(*ch.Value)[0]
			if !v.IsNull() && !ch.Type.Accepts(v.Type()) {
				return nil, d.fault("UNKNOWN_EXCEPTION", "incompatible value for screen choice "+ref)
			}
			out = append(out, offeredChoice{Chosen{ref, d.plain(ch.Label)}, v})
			continue
		}
		set := d.g.ChoiceSets[ref]
		if set == nil {
			return nil, fmt.Errorf("unknown choice set %q", ref)
		}
		choices, err := d.choiceSet(set)
		if err != nil {
			return nil, err
		}
		out = append(out, choices...)
	}
	return out, nil
}
func (d *screenReader) field(object, name string) (metadata.Field, error) {
	o, err := d.auto.Object(object)
	if err != nil {
		return metadata.Field{}, err
	}
	for _, f := range o.Fields {
		if strings.EqualFold(f.Name, name) {
			return f, nil
		}
	}
	return metadata.Field{}, fmt.Errorf("unknown field %s.%s", object, name)
}
func deniedField(err error) bool {
	var api *records.APIError
	return errors.As(err, &api) && (api.Code == "INVALID_FIELD" || api.Code == "INVALID_TYPE" || api.Code == "INSUFFICIENT_ACCESS")
}

// Only a query rejected by the records layer for this flow or its budget
// fails the interview. Storage and transaction errors belong to the caller.
func (d *screenReader) queryError(err error) error {
	var limit *records.LimitError
	var api *records.APIError
	switch {
	case errors.As(err, &limit):
		return d.fault("LIMIT_EXCEEDED", limit.Message)
	case errors.As(err, &api) && api.Status < 500:
		return d.fault(api.Code, api.Message)
	default:
		return err
	}
}

// Bind a zero-row projection before consulting catalog values or following a
// lookup reference. A catalog field alone conveys no read permission.
func (d *screenReader) readable(mode records.SaveMode, object, field string) (bool, error) {
	zero := 0
	q := soql.Query{From: soql.Name(object), Select: []soql.SelectItem{fieldRef(field)}, Limit: &zero}
	_, err := d.auto.QueryGroup(d.ctx, mode, []string{soql.CanonicalQuery(&q)})
	if deniedField(err) {
		return false, nil
	}
	return err == nil, d.queryError(err)
}
func (d *screenReader) choiceSet(set *flow.ChoiceSet) ([]offeredChoice, error) {
	if d.auto == nil {
		return nil, fmt.Errorf("choice set %q requires a records transaction", set.Name)
	}
	var out []offeredChoice
	if set.PicklistObject != "" {
		ok, err := d.readable(d.mode, set.PicklistObject, set.PicklistField)
		if !ok || err != nil {
			return nil, err
		}
		f, err := d.field(set.PicklistObject, set.PicklistField)
		if err != nil {
			return nil, err
		}
		for _, p := range f.PicklistValues {
			if p.Active {
				out = append(out, offeredChoice{Chosen{set.Name + "." + p.Value, p.Label}, value.Text(p.Value)})
			}
		}
		return out, nil
	}
	limit := min(set.Limit, 200)
	q := soql.Query{From: soql.Name(set.Object), Select: []soql.SelectItem{fieldRef(set.DisplayField)}, Limit: &limit}
	if set.ValueField != set.DisplayField {
		q.Select = append(q.Select, fieldRef(set.ValueField))
	}
	if set.SortField != "" {
		q.OrderBy = []soql.OrderItem{{Value: fieldRef(set.SortField), Desc: set.SortOrder == "Desc"}}
	}
	filters := make([]soql.Expr, len(set.Filters))
	for j, f := range set.Filters {
		filters[j] = filterExpr(f, d.operand(f.Value)[0])
	}
	q.Where = combineFilters(set.FilterLogic, filters)
	if err := d.evaluationError(); err != nil {
		return nil, err
	}
	rows, err := d.auto.QueryGroup(d.ctx, d.mode, []string{soql.CanonicalQuery(&q)})
	if deniedField(err) {
		return nil, nil
	}
	if err != nil {
		return nil, d.queryError(err)
	}
	field, err := d.field(set.Object, set.ValueField)
	if err != nil {
		return nil, err
	}
	for _, row := range rows[0].Records {
		v, err := value.FromField(field, row[field.Name])
		if err != nil {
			return nil, err
		}
		if v.IsNull() {
			continue
		}
		label := ""
		if l := row[set.DisplayField]; l != nil {
			label = fmt.Sprint(l)
		}
		out = append(out, offeredChoice{Chosen{set.Name + "." + v.Text(v.Type()), label}, v})
	}
	return out, nil
}
func (d *screenReader) lookup(f flow.ScreenField, id value.Value) (string, bool, error) {
	if d.auto == nil {
		return "", false, fmt.Errorf("lookup %q requires a records transaction", f.Name)
	}
	ok, err := d.readable(records.ModeUser, f.Object, f.LookupField)
	if !ok || err != nil {
		return "", false, err
	}
	field, err := d.field(f.Object, f.LookupField)
	if err != nil {
		return "", false, err
	}
	if len(field.ReferenceTo) != 1 {
		return "", false, fmt.Errorf("expected a single lookup target for %s.%s", f.Object, f.LookupField)
	}
	obj, err := d.auto.Object(field.ReferenceTo[0])
	if err != nil {
		return "", false, err
	}
	k := slices.IndexFunc(obj.Fields, func(f metadata.Field) bool { return f.NameField })
	if k < 0 {
		return "", false, fmt.Errorf("no name field for %s", obj.Name)
	}
	name := obj.Fields[k].Name
	q := soql.Query{From: soql.Name(obj.Name), Select: []soql.SelectItem{fieldRef(name)}, Where: filterExpr(flow.Filter{Field: "Id", Operator: "EqualTo"}, id)}
	rows, err := d.auto.QueryGroup(d.ctx, records.ModeUser, []string{soql.CanonicalQuery(&q)})
	if deniedField(err) {
		return "", false, nil
	}
	if err != nil {
		return "", false, d.queryError(err)
	}
	if len(rows[0].Records) == 0 {
		return "", false, nil
	}
	label, _ := rows[0].Records[0][name].(string)
	return label, true, nil
}
