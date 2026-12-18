package value

import (
	"fmt"
	"math/big"
	"reflect"
	"slices"
	"strings"
	"time"
)

func comparisonText(a, b string) (string, string) {
	return strings.ToLower(a), strings.ToLower(b)
}

// ItemsWalked measures collection work in entries or candidate record pairs.
type ItemsWalked int64

func (w *ItemsWalked) equal(l, r Value) bool {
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
	case collection:
		return slices.EqualFunc(x.items(), r.items(), func(a, b Value) bool { *w++; return w.equal(a, b) })
	case time.Time:
		return x.Equal(r.data.(time.Time))
	default:
		return reflect.DeepEqual(x, r.data)
	}
}
func (w *ItemsWalked) index(items []Value, v Value) int {
	return slices.IndexFunc(items, func(item Value) bool { *w++; return w.equal(item, v) })
}
func (v Value) items() []Value { c, _ := v.data.(collection); return c.items() }
func Compare(op string, l, r Value) (bool, error) {
	var w ItemsWalked
	return w.Compare(op, l, r)
}

// IsChanged compares a trigger field with its prior value against the Boolean operand.
func (w *ItemsWalked) IsChanged(current, prior, operand Value, isNew bool) (bool, error) {
	expected, ok := operand.data.(bool)
	if !ok {
		return false, fmt.Errorf("IsChanged requires a Boolean operand")
	}
	return (!isNew && !w.equal(current, prior)) == expected, nil
}

func (w *ItemsWalked) Compare(op string, l, r Value) (bool, error) {
	switch op {
	case "EqualTo":
		return w.equal(l, r), nil
	case "NotEqualTo":
		return !w.equal(l, r), nil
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
		return (w.index(r.items(), l) >= 0) == (op == "In"), nil
	case "StartsWith", "EndsWith", "Contains":
		if op == "Contains" && l.typ.Collection && l.typ.element().accepts(r.typ) {
			return w.index(l.items(), r) >= 0, nil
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
		// Numeric ordering treats an unset counter as zero (P67_Probe, observation 5).
		if l.typ.numeric() && r.typ.numeric() {
			if l.IsNull() {
				l = Num("0")
			}
			if r.IsNull() {
				r = Num("0")
			}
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
	if c, ok := target.data.(collection); ok && op != "Assign" {
		c.buffer = slices.Clone(c.items())
		c.front = 0
		target.data = c
	}
	return AssignOwned(op, target, operand)
}

// AssignOwned may reuse the target collection storage. The caller must own it.
func AssignOwned(op string, target, operand Value) (Value, error) {
	var w ItemsWalked
	return w.AssignOwned(op, target, operand)
}

func (w *ItemsWalked) AssignOwned(op string, target, operand Value) (Value, error) {
	typ := target.typ
	switch {
	case op == "Assign" && typ.accepts(operand.typ):
		if c, ok := operand.data.(collection); ok {
			*w += ItemsWalked(len(c.items()))
			c.buffer = slices.Clone(c.items())
			c.front = 0
			return Value{typ, c}, nil
		}
		return Value{typ, operand.data}, nil
	case op == "AssignCount" && typ.numeric() && !typ.Collection && operand.typ.Collection:
		return Value{typ, new(big.Rat).SetInt64(int64(len(operand.items())))}, nil
	case typ.Collection:
		return w.assignList(op, target, operand)
	case typ.textual() && (op == "Add" || op == "Assign" || op == "AddItem" && typ.Kind == KMultipicklist):
		s := operand.Text(operand.typ)
		if op != "Assign" {
			prefix := target.Text(typ)
			if op == "AddItem" && prefix != "" {
				prefix += "; "
			}
			s = prefix + s
			// Concatenation copies the whole text, so it is charged like a walk over its characters.
			*w += ItemsWalked(len(s))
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

// MembershipWork is the full charge to reserve before filtering two collections.
func MembershipWork(op string, target, operand Value) ItemsWalked {
	if (op != "RemoveAll" && op != "RemoveUncommon") || !target.typ.Collection || !target.typ.accepts(operand.typ) {
		return 0
	}
	n, m := ItemsWalked(target.Len()), ItemsWalked(operand.Len())
	if target.typ.Kind == KRecord {
		return n * m
	}
	return n + m
}

// Scalar keys are compared only within compatible element types.
func membershipKey(v Value) any {
	switch x := v.data.(type) {
	case string:
		return strings.ToLower(x)
	case *big.Rat:
		return x.RatString()
	case time.Time:
		return x.UTC()
	default:
		return x // bool or nil
	}
}

func collectionMembership(operand Value) func(Value) bool {
	if operand.typ.Kind == KRecord {
		return func(v Value) bool {
			var w ItemsWalked
			return w.index(operand.items(), v) >= 0
		}
	}
	keys := make(map[any]struct{})
	for _, v := range operand.items() {
		keys[membershipKey(v)] = struct{}{}
	}
	return func(v Value) bool {
		_, found := keys[membershipKey(v)]
		return found
	}
}

func (w *ItemsWalked) assignList(op string, target, operand Value) (Value, error) {
	c, _ := target.data.(collection)
	items := c.items()
	elem := target.typ.element()
	switch op {
	case "Add", "AddItem", "AddAtStart":
		more := []Value{operand}
		if operand.typ.Collection && target.typ.accepts(operand.typ) {
			more = operand.items()
			*w += ItemsWalked(len(more))
		} else if !elem.accepts(operand.typ) {
			return target, fmt.Errorf("invalid operand for %s", op)
		}
		// The interview's heap guard stops far below this; the bound keeps the
		// buffer arithmetic below from ever overflowing.
		if len(items) > maxItems || len(more) > maxItems {
			return target, fmt.Errorf("collection too large for %s", op)
		}
		if operand.typ.Collection {
			c.size += operand.Size() - valueSlotSize
		} else {
			c.size += operand.Size()
		}
		if op == "AddAtStart" {
			if c.front < len(more) {
				front := max(len(items), len(more))
				buf := make([]Value, front+len(more)+len(items))
				copy(buf[front+len(more):], items)
				c.front = front + len(more)
				c.buffer = buf
			}
			c.front -= len(more)
			copy(c.buffer[c.front:], more)
		} else {
			// Drop unused prefix capacity when a moving window fills the tail.
			if len(more) > cap(c.buffer)-len(c.buffer) && c.front >= len(items) && c.front > 0 {
				buf := make([]Value, len(items), len(items)+max(len(items), len(more)))
				copy(buf, items)
				c.buffer, c.front = buf, 0
			}
			c.buffer = append(c.buffer, more...)
		}
		return Value{target.typ, c}, nil
	case "RemovePosition":
		n, ok := operand.data.(*big.Rat)
		if !ok || !n.IsInt() {
			return target, fmt.Errorf("invalid operand for %s", op)
		}
		if n.Sign() <= 0 || !n.Num().IsInt64() || n.Num().Int64() > int64(len(items)) {
			return target, fmt.Errorf("position outside collection")
		}
		items = c.removeAt(w, int(n.Num().Int64())-1)
	case "RemoveAll", "RemoveUncommon":
		if op == "RemoveAll" && elem.accepts(operand.typ) {
			items = slices.DeleteFunc(items, func(v Value) bool {
				*w++
				drop := w.equal(v, operand)
				if drop {
					c.size -= v.Size()
				}
				return drop
			})
			break
		}
		if !target.typ.accepts(operand.typ) {
			return target, fmt.Errorf("invalid operand for %s", op)
		}
		*w += MembershipWork(op, target, operand)
		contains := collectionMembership(operand)
		items = slices.DeleteFunc(items, func(v Value) bool {
			drop := contains(v) == (op == "RemoveAll")
			if drop {
				c.size -= v.Size()
			}
			return drop
		})
	case "RemoveFirst", "RemoveAfterFirst", "RemoveBeforeFirst":
		if !elem.accepts(operand.typ) {
			return target, fmt.Errorf("invalid operand for %s", op)
		}
		i := w.index(items, operand)
		if i >= 0 {
			switch op {
			case "RemoveFirst":
				items = c.removeAt(w, i)
			case "RemoveAfterFirst":
				*w += ItemsWalked(len(items) - i - 1)
				for _, v := range items[i+1:] {
					c.size -= v.Size()
				}
				clear(items[i+1:])
				items = items[:i+1]
			case "RemoveBeforeFirst":
				*w += ItemsWalked(i)
				for _, v := range items[:i] {
					c.size -= v.Size()
				}
				clear(items[:i])
				c.front += i
				items = items[i:]
			}
		}
	default:
		return target, fmt.Errorf("unsupported collection assignment %q", op)
	}
	c.buffer = c.buffer[:c.front+len(items)]
	return Value{target.typ, c}, nil
}

// removeAt shifts the shorter side, so removal at either end is constant time.
func (c *collection) removeAt(w *ItemsWalked, i int) []Value {
	items := c.items()
	*w += ItemsWalked(1 + min(i, len(items)-1-i))
	c.size -= items[i].Size()
	if i < len(items)/2 {
		copy(items[1:i+1], items[:i])
		items[0] = Value{}
		c.front++
		return items[1:]
	}
	return slices.Delete(items, i, i+1)
}
