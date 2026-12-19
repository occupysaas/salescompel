package run

import (
	"encoding/json"
	"maps"
	"slices"
	"strings"

	"salescompel/internal/flow"
	"salescompel/internal/flow/value"
)

// Preserve the actual decimal operand, including for collection membership.
// A literal's declared display scale can be zero even if it is fractional.
func conditionValue(v value.Value) any {
	if v.IsNull() {
		return nil
	}
	if v.Type().Collection {
		out := make([]any, v.Len())
		for j := range out {
			out[j] = conditionValue(v.Item(j))
		}
		return out
	}
	if v.Type().Kind == value.KNumber || v.Type().Kind == value.KCurrency {
		return json.Number(v.Param().(string))
	}
	return v.Wire(v.Type())
}
func (d *screenReader) local(ref string) string {
	if res := d.g.Resources[ref]; res != nil && res.Kind == flow.ScreenInput {
		if _, ok := d.fields[res.Name]; ok {
			return res.Name
		}
	}
	return ""
}
func (d *screenReader) condition(c flow.Condition) (ConditionView, error) {
	left := d.local(c.Left)
	if c.Operator == "WasSelected" {
		for _, f := range d.screen.Fields {
			if slices.Contains(f.Choices, c.Left) {
				left = c.Left
				break
			}
		}
	}
	if left != "" {
		cv := ConditionView{Field: left, Operator: c.Operator, ValueField: d.local(c.Right.Ref)}
		if cv.ValueField == "" {
			rhs := d.operand(c.Right)[0]
			if rhs.Type().Kind == value.KRecord {
				return ConditionView{}, d.fault("UNKNOWN_EXCEPTION", "record operand in screen visibility for "+left)
			}
			cv.Value = conditionValue(rhs)
		}
		return cv, d.evaluationError()
	}
	rhs := d.operand(c.Right)[0]
	var yes bool
	switch c.Operator {
	case "WasVisited":
		yes = rhs.Param() == d.state.wasVisited(c.Left)
	case "WasSelected":
		yes = rhs.Param() == d.state.wasSelected(d.g, c.Left)
	default:
		lhs := d.ref(c.Left)[0]
		if d.missingOutput(d.members[0], c.Left) {
			lhs = comparisonNull(c.Operator, rhs.Type(), true)
		}
		if d.missingOutput(d.members[0], c.Right.Ref) {
			rhs = comparisonNull(c.Operator, lhs.Type(), false)
		}
		if err := d.evaluationError(); err != nil {
			return ConditionView{}, err
		}
		var err error
		yes, err = value.Compare(c.Operator, lhs, rhs)
		if err != nil {
			if lhs.Type().Kind == value.KRecord || rhs.Type().Kind == value.KRecord {
				return ConditionView{}, d.fault("UNKNOWN_EXCEPTION", err.Error())
			}
			return ConditionView{}, err
		}
	}
	return ConditionView{Result: &yes}, d.evaluationError()
}

func screenType(kind flow.FieldKind) value.Type {
	switch kind {
	case "number":
		return value.Type{Kind: value.KNumber}
	case "currency":
		return value.Type{Kind: value.KCurrency}
	case "toggle", "checkbox":
		return value.Type{Kind: value.KBoolean}
	case "date":
		return value.Type{Kind: value.KDate}
	case "datetime":
		return value.Type{Kind: value.KDateTime}
	}
	return value.Type{}
}
func wireOperand(x any, t value.Type) value.Value {
	b, err := json.Marshal(x)
	if err != nil {
		return value.Null(t)
	}
	v, _ := value.FromJSON(t, "", b)
	return v
}

// Browser choice answers contain IDs. Only the compiled condition operands
// use the offered values. WasSelected tests the ID even for equal-valued offers.
func draftOperand(f FieldView, raw json.RawMessage) Answer {
	typ := screenType(f.Type)
	typ.Scale = f.Scale
	if !choiceField(f.Type) {
		v, _ := screenScalar(typ, f.Name, raw)
		return Answer{Value: v}
	}
	ids, ok := choiceIDs(f.Type, raw)
	// The wire does not separately declare a choice's data type. Infer the
	// common JSON scalar type from its offers, including for an empty selection.
	if !multiChoice(f.Type) {
		for _, ch := range f.Choices {
			if ch.Value == nil {
				continue
			}
			switch ch.Value.(type) {
			case bool:
				typ.Kind = value.KBoolean
			case json.Number, float64:
				typ.Kind = value.KNumber
			}
			break
		}
	}
	a := Answer{Value: value.Null(typ)}
	if !ok {
		return a
	}
	var parts []string
	for _, id := range ids {
		k := slices.IndexFunc(f.Choices, func(ch ChoiceView) bool { return ch.ID == id })
		if k < 0 {
			return Answer{Value: value.Null(typ)}
		}
		ch := f.Choices[k]
		a.Chosen = append(a.Chosen, Chosen{ID: id, Label: ch.Label})
		if multiChoice(f.Type) {
			parts = append(parts, choiceText(ch.Value))
		} else {
			a.Value = wireOperand(ch.Value, typ)
		}
	}
	if len(parts) > 0 {
		a.Value = value.Text(strings.Join(parts, ";"))
	}
	return a
}

func screenVisibility(view ScreenView, raw map[string]json.RawMessage) map[string]bool {
	draft := make(map[string]Answer, len(view.Fields))
	visible := make(map[string]bool, len(view.Fields))
	for _, f := range view.Fields {
		draft[f.Name] = draftOperand(f, raw[f.Name])
		visible[f.Name] = true
	}
	// Simultaneous passes make results independent of field declaration order.
	for range view.Fields {
		next := maps.Clone(visible)
		for _, f := range view.Fields {
			if f.Visible == nil {
				continue
			}
			tests := make([]bool, len(f.Visible.Conditions))
			for j, c := range f.Visible.Conditions {
				tests[j] = draftCondition(c, draft, visible)
			}
			next[f.Name] = matches(f.Visible.Logic, tests)
		}
		if maps.Equal(next, visible) {
			break
		}
		visible = next
	}
	return visible
}
func draftCondition(c ConditionView, draft map[string]Answer, visible map[string]bool) bool {
	if c.Result != nil {
		return *c.Result
	}
	get := func(name string) value.Value {
		v := draft[name].Value
		if !visible[name] {
			return value.Null(v.Type())
		}
		return v
	}
	left := get(c.Field)
	typ := left.Type()
	switch c.Operator {
	case "IsNull", "IsBlank", "WasSelected":
		typ = value.Type{Kind: value.KBoolean}
	case "In", "NotIn":
		typ.Collection = true
	}
	var right value.Value
	if c.ValueField != "" {
		right = get(c.ValueField)
		// Choices carry JSON scalars. Dates in a choice are ISO strings,
		// while a date input has the runner's date type.
		if !typ.Accepts(right.Type()) {
			right = wireOperand(conditionValue(right), typ)
		}
	} else {
		right = wireOperand(c.Value, typ)
	}
	if c.Operator == "WasSelected" {
		selected := false
		for name, a := range draft {
			if visible[name] && slices.ContainsFunc(a.Chosen, func(ch Chosen) bool { return ch.ID == c.Field }) {
				selected = true
				break
			}
		}
		return right.Param() == selected
	}
	yes, _ := value.Compare(c.Operator, left, right)
	return yes
}
