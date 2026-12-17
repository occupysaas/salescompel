package value

import (
	"fmt"
	"math/big"
	"reflect"
	"slices"
	"strings"
	"time"

	"salescompel/internal/recordid"
)

// Flow folds text comparisons except when an operand is a Salesforce ID.
func comparisonText(a, b string) (string, string) {
	if _, err := recordid.Normalize("", a); err == nil {
		return a, b
	}
	if _, err := recordid.Normalize("", b); err == nil {
		return a, b
	}
	return strings.ToLower(a), strings.ToLower(b)
}

func equal(l, r Value) bool {
	if l.IsNull() || r.IsNull() {
		return l.IsNull() && r.IsNull()
	}
	if !l.typ.accepts(r.typ) {
		return false
	}
	switch x := l.data.(type) {
	case string:
		a, b := comparisonText(x, r.data.(string))
		return a == b
	case *big.Rat:
		return x.Cmp(r.data.(*big.Rat)) == 0
	case []Value:
		return slices.EqualFunc(x, r.data.([]Value), equal)
	case time.Time:
		return x.Equal(r.data.(time.Time))
	default:
		return reflect.DeepEqual(x, r.data)
	}
}
func index(items []Value, v Value) int {
	return slices.IndexFunc(items, func(item Value) bool { return equal(item, v) })
}
func (v Value) items() []Value { items, _ := v.data.([]Value); return items }
func Compare(op string, l, r Value) (bool, error) {
	switch op {
	case "EqualTo":
		return equal(l, r), nil
	case "NotEqualTo":
		return !equal(l, r), nil
	case "IsNull", "IsBlank", "IsEmpty":
		expected, ok := r.data.(bool)
		if !ok {
			break
		}
		yes := l.IsNull()
		switch op {
		case "IsBlank":
			if !l.typ.textual() || l.typ.Collection {
				break
			}
			s, _ := l.data.(string)
			yes = strings.TrimSpace(s) == ""
		case "IsEmpty":
			if !l.typ.Collection {
				return false, fmt.Errorf("IsEmpty requires a collection")
			}
			yes = len(l.items()) == 0
		}
		return yes == expected, nil
	case "In", "NotIn":
		if !r.typ.Collection || !r.typ.element().accepts(l.typ) {
			break
		}
		return (index(r.items(), l) >= 0) == (op == "In"), nil
	case "StartsWith", "EndsWith", "Contains":
		if op == "Contains" && l.typ.Collection && l.typ.element().accepts(r.typ) {
			return index(l.items(), r) >= 0, nil
		}
		a, ok := l.data.(string)
		b, valid := r.data.(string)
		if !l.typ.textual() || !r.typ.textual() {
			break
		}
		if !ok || !valid {
			return false, nil
		}
		a, b = comparisonText(a, b)
		switch op {
		case "StartsWith":
			return strings.HasPrefix(a, b), nil
		case "EndsWith":
			return strings.HasSuffix(a, b), nil
		default:
			return strings.Contains(a, b), nil
		}
	case "GreaterThan", "LessThan", "GreaterThanOrEqualTo", "LessThanOrEqualTo":
		if !l.typ.accepts(r.typ) || l.typ.Collection {
			break
		}
		if l.IsNull() || r.IsNull() {
			return false, nil
		}
		var cmp int
		switch a := l.data.(type) {
		case string:
			cmp = strings.Compare(comparisonText(a, r.data.(string)))
		case time.Time:
			cmp = a.Compare(r.data.(time.Time))
		case *big.Rat:
			cmp = a.Cmp(r.data.(*big.Rat))
		default:
			return false, fmt.Errorf("%s requires ordered operands", op)
		}
		switch op {
		case "GreaterThan":
			return cmp > 0, nil
		case "LessThan":
			return cmp < 0, nil
		case "GreaterThanOrEqualTo":
			return cmp >= 0, nil
		default:
			return cmp <= 0, nil
		}
	}
	return false, fmt.Errorf("unsupported comparison %q for %v and %v", op, l.typ, r.typ)
}

func Assign(op string, target, operand Value) (Value, error) {
	typ := target.typ
	switch {
	case op == "Assign" && typ.accepts(operand.typ):
		return Value{typ, operand.data}, nil
	case op == "AssignCount" && typ.numeric() && !typ.Collection && operand.typ.Collection:
		return Value{typ, new(big.Rat).SetInt64(int64(len(operand.items())))}, nil
	case typ.Collection:
		return assignList(op, target, operand)
	case typ.textual() && (op == "Add" || op == "Assign" || op == "AddItem" && typ.Kind == KMultipicklist):
		s := operand.Text(operand.typ)
		if op != "Assign" {
			prefix := target.Text(typ)
			if op == "AddItem" && prefix != "" {
				prefix += "; "
			}
			s = prefix + s
		}
		return Value{typ, s}, nil
	case op == "Add" || op == "Subtract":
		if typ.Kind == KDate && !target.IsNull() && operand.typ.numeric() && !operand.typ.Collection && !operand.IsNull() {
			days := operand.data.(*big.Rat)
			d, err := time.Parse(time.DateOnly, target.Text(typ))
			if err != nil || !days.IsInt() || !days.Num().IsInt64() {
				break
			}
			offset := days.Num().Int64()
			if offset < -3652059 || offset > 3652059 {
				break
			}
			if op == "Subtract" {
				offset = -offset
			}
			d = d.AddDate(0, 0, int(offset))
			if d.Year() < 1 || d.Year() > 9999 {
				break
			}
			return Date(d.Format(time.DateOnly)), nil
		}
		if !typ.accepts(operand.typ) {
			break
		}
		if typ.numeric() {
			n := new(big.Rat)
			if !target.IsNull() {
				n.Set(target.data.(*big.Rat))
			}
			if !operand.IsNull() {
				r := operand.data.(*big.Rat)
				if op == "Add" {
					n.Add(n, r)
				} else {
					n.Sub(n, r)
				}
			}
			return Value{typ, n}, nil
		}
	}
	return target, fmt.Errorf("unsupported assignment %q for %v and %v", op, typ, operand.typ)
}

func assignList(op string, target, operand Value) (Value, error) {
	items := slices.Clone(target.items())
	elem := target.typ.element()
	switch op {
	case "Add", "AddItem", "AddAtStart":
		more := []Value{operand}
		if operand.typ.Collection && target.typ.accepts(operand.typ) {
			more = operand.items()
		} else if !elem.accepts(operand.typ) {
			return target, fmt.Errorf("invalid operand for %s", op)
		}
		if op == "AddAtStart" {
			items = slices.Insert(items, 0, more...)
		} else {
			items = append(items, more...)
		}
	case "RemovePosition":
		n, ok := operand.data.(*big.Rat)
		if !ok || !n.IsInt() {
			return target, fmt.Errorf("invalid operand for %s", op)
		}
		if n.Sign() <= 0 || !n.Num().IsInt64() || n.Num().Int64() > int64(len(items)) {
			return target, fmt.Errorf("position outside collection")
		}
		{
			i := int(n.Num().Int64()) - 1
			items = slices.Delete(items, i, i+1)
		}
	case "RemoveAll", "RemoveUncommon":
		if op == "RemoveAll" && elem.accepts(operand.typ) {
			items = slices.DeleteFunc(items, func(v Value) bool { return equal(v, operand) })
			break
		}
		if !target.typ.accepts(operand.typ) {
			return target, fmt.Errorf("invalid operand for %s", op)
		}
		items = slices.DeleteFunc(items, func(v Value) bool { return (index(operand.items(), v) < 0) == (op == "RemoveUncommon") })
	case "RemoveFirst", "RemoveAfterFirst", "RemoveBeforeFirst":
		if !elem.accepts(operand.typ) {
			return target, fmt.Errorf("invalid operand for %s", op)
		}
		i := index(items, operand)
		if i >= 0 {
			switch op {
			case "RemoveFirst":
				items = slices.Delete(items, i, i+1)
			case "RemoveAfterFirst":
				items = items[:i+1]
			case "RemoveBeforeFirst":
				items = items[i:]
			}
		}
	default:
		return target, fmt.Errorf("unsupported collection assignment %q", op)
	}
	return Value{target.typ, items}, nil
}
