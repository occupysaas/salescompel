package soql

import (
	"strings"

	"salescompel/internal/metadata"
)

// filterValue binds a WHERE or HAVING operand. Aggregates are refused outside
// HAVING so the compiler never sees one in WHERE. spec: soql-03
func (b *binder) filterValue(v ValueExpr, obj metadata.Object, ctx *bindCtx) (BoundValue, error) {
	left, err := b.resolveValue(v, obj, ctx)
	if err != nil {
		return BoundValue{}, err
	}
	if left.Agg != "" && !ctx.having {
		return BoundValue{}, malformed("aggregates are not allowed in WHERE")
	}
	return left, nil
}

// resolveValue binds a group/having/order operand without assigning select keys.
func (b *binder) resolveValue(v ValueExpr, obj metadata.Object, ctx *bindCtx) (BoundValue, error) {
	switch t := v.(type) {
	case *FieldRef:
		path, f, err := b.resolveFilterPath(obj, t.Path)
		if err != nil {
			return BoundValue{}, err
		}
		return BoundValue{Path: path, Field: f, Key: f.Name}, nil
	case *Aggregate:
		fn := strings.ToUpper(t.Func)
		var path []PathStep
		var f metadata.Field
		if t.Arg != nil {
			p, fl, err := b.resolveFilterPath(obj, t.Arg.Path)
			if err != nil {
				return BoundValue{}, err
			}
			path, f = p, fl
			if err := checkAggKind(fn, f); err != nil {
				return BoundValue{}, err
			}
		} else if fn != "COUNT" {
			return BoundValue{}, malformed("expected field argument for " + fn)
		}
		return BoundValue{Path: path, Field: f, Agg: fn, Corporate: b.corporateAggregate(fn, f)}, nil
	case *Call:
		path, f, fn, label, err := b.callArg(obj, t)
		if err != nil {
			return BoundValue{}, err
		}
		if fn == ConvertCurrency {
			return BoundValue{}, malformed("convertCurrency() is only valid in the SELECT list")
		}
		return BoundValue{Path: path, Field: f, Func: fn, Label: label}, nil
	}
	return BoundValue{}, malformed("expected field or function")
}

// bindOrderValue resolves an ORDER BY key. Unqualified names resolve against
// the object's fields first, then select aliases.
// spec: soql-05
func (b *binder) bindOrderValue(v ValueExpr, obj metadata.Object, ctx *bindCtx) (BoundValue, error) {
	if ref, ok := v.(*FieldRef); ok && len(ref.Path) == 1 {
		if _, err := b.snap.Field(obj.Name, ref.Path[0]); err == nil {
			return b.resolveValue(v, obj, ctx)
		}
		if av, ok := ctx.aliases[strings.ToLower(ref.Path[0])]; ok {
			return av, nil
		}
	}
	return b.resolveValue(v, obj, ctx)
}
