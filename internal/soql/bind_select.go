package soql

import (
	"strings"

	"salescompel/internal/fieldtype"
	"salescompel/internal/metadata"
)

// --- select items: fields, aggregates and functions ---

func (b *binder) bindFieldRef(obj metadata.Object, ref *FieldRef, ctx *bindCtx) (BoundColumn, BoundValue, error) {
	path, f, err := b.resolvePath(obj, ref.Path)
	if err != nil {
		return BoundColumn{}, BoundValue{}, err
	}
	key := f.Name
	c := BoundColumn{Key: key, Path: path, Field: f}
	v := BoundValue{Path: path, Field: f, Key: key}
	return c, v, nil
}

func (b *binder) bindAggregate(obj metadata.Object, a *Aggregate, ctx *bindCtx) (BoundColumn, BoundValue, error) {
	// spec: soql-02
	fn := strings.ToUpper(a.Func)
	var path []PathStep
	var f metadata.Field
	if a.Arg != nil {
		p, fl, err := b.resolveFilterPath(obj, a.Arg.Path)
		if err != nil {
			return BoundColumn{}, BoundValue{}, err
		}
		path, f = p, fl
		if err := checkAggKind(fn, f); err != nil {
			return BoundColumn{}, BoundValue{}, err
		}
	} else if fn != "COUNT" {
		return BoundColumn{}, BoundValue{}, malformed("expected field argument for " + fn)
	}
	key := a.Alias
	if key == "" {
		key = ctx.nextExprKey()
	}
	corporate := b.corporateAggregate(fn, f)
	c := BoundColumn{Key: key, Path: path, Field: f, Agg: fn, Corporate: corporate}
	v := BoundValue{Path: path, Field: f, Agg: fn, Key: key, Corporate: corporate}
	return c, v, nil
}

// callArg resolves a toLabel or date-function call's single field argument
// and applies the function's field-kind rules. SELECT, WHERE, GROUP BY,
// HAVING and ORDER BY share it so the same rules hold in every clause.
// spec: soql-02
func (b *binder) callArg(obj metadata.Object, call *Call) ([]PathStep, metadata.Field, string, bool, error) {
	if len(call.Args) != 1 {
		return nil, metadata.Field{}, "", false, malformed("function " + call.Func + " expects one field")
	}
	ref, ok := call.Args[0].(*FieldRef)
	if !ok {
		return nil, metadata.Field{}, "", false, malformed("function " + call.Func + " expects a field")
	}
	path, f, err := b.resolveFilterPath(obj, ref.Path)
	if err != nil {
		return nil, metadata.Field{}, "", false, err
	}
	if strings.EqualFold(call.Func, ConvertCurrency) {
		// S11: SELECT only, on a currency field, in a multi-currency org.
		if !b.snap.MultiCurrency {
			return nil, metadata.Field{}, "", false, malformed("convertCurrency() requires multiple currencies")
		}
		if f.Kind() != fieldtype.Currency {
			return nil, metadata.Field{}, "", false, malformed("convertCurrency expects a currency field")
		}
		return path, f, ConvertCurrency, false, nil
	}
	label := strings.EqualFold(call.Func, "toLabel")
	if label {
		if k := f.Kind(); k != fieldtype.Picklist && k != fieldtype.MultiselectPicklist {
			return nil, metadata.Field{}, "", false, malformed("toLabel expects a picklist field")
		}
		return path, f, "toLabel", true, nil
	}
	if !dateFunc[strings.ToLower(call.Func)] {
		return nil, metadata.Field{}, "", false, malformed("function " + call.Func + " is not supported")
	}
	fn := strings.ToUpper(call.Func)
	if k := f.Kind(); k != fieldtype.Date && k != fieldtype.DateTime {
		return nil, metadata.Field{}, "", false, malformed("function " + fn + " expects a date field")
	}
	return path, f, fn, false, nil
}

func (b *binder) bindCall(obj metadata.Object, call *Call, ctx *bindCtx) (BoundColumn, BoundValue, error) {
	// spec: soql-02
	path, f, fn, label, err := b.callArg(obj, call)
	if err != nil {
		return BoundColumn{}, BoundValue{}, err
	}
	key := call.Alias
	var to string
	if fn == ConvertCurrency {
		to = b.userCurrency()
		if key == "" {
			key = f.Name // an unaliased conversion takes the field's key (G54-12)
		}
	}
	if key == "" {
		key = ctx.nextExprKey()
	}
	c := BoundColumn{Key: key, Path: path, Field: f, Func: fn, Label: label, To: to}
	v := BoundValue{Path: path, Field: f, Func: fn, Label: label, Key: key, To: to}
	return c, v, nil
}

func checkAggKind(fn string, f metadata.Field) error {
	// spec: soql-02
	k := f.Kind()
	ok := false
	switch fn {
	case "SUM", "AVG":
		ok = k.Numeric()
	case "MIN", "MAX":
		ok = minMaxKind(k)
	case "COUNT", "COUNT_DISTINCT":
		ok = f.Filterable && k != fieldtype.LongTextArea
	}
	if !ok {
		return malformed("aggregate function does not accept this field type")
	}
	return nil
}

// minMaxKind is the exact MIN/MAX allowlist: numeric, date, date-time,
// text-like and picklist kinds. Checkbox, Id, reference and the remaining
// kinds are refused by the binder so they never reach PostgreSQL.
// spec: soql-05
func minMaxKind(k fieldtype.Kind) bool {
	switch k {
	case fieldtype.Number, fieldtype.Currency, fieldtype.Percent,
		fieldtype.Date, fieldtype.DateTime,
		fieldtype.Text, fieldtype.TextArea, fieldtype.Email, fieldtype.Phone,
		fieldtype.Url, fieldtype.AutoNumber, fieldtype.PersonName,
		fieldtype.Picklist:
		return true
	}
	return false
}
