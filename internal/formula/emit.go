package formula

import (
	"fmt"
	"strconv"
	"strings"

	"salescompel/internal/fieldtype"
)

const maxSQLBytes = 256 << 10

var composites = [...]string{"num", "txt", "bool", "date", "ts", "txt", "txt"}
var scalarTypes = [...]string{"numeric", "text", "boolean", "date", "timestamptz", "text", "text"}

// resolverFault is a resolver that records configuration errors (a
// TableResolver, also embedded) instead of returning them from each method.
type resolverFault interface{ fault() error }

// SQL returns one PostgreSQL expression with value and error attributes.
func (c *Checked) SQL(r Resolver) (string, error) {
	rf, records := r.(resolverFault)
	if records && rf.fault() != nil {
		return "", rf.fault()
	}
	sql, err := emit(c.root, c.Type, c.blanks, r)
	if err != nil {
		return "", err
	}
	// Emitting can record one, e.g. a user global with no user bound.
	if records && rf.fault() != nil {
		return "", rf.fault()
	}
	return sql, nil
}

func emit(n *typedNode, want Type, blanks Blanks, r Resolver) (string, error) {
	typ := unified(n.typ, want)
	if n.definition != nil {
		return emit(n.children[0], typ, n.definition.Blanks, r)
	}
	var v, e, from string
	e = "false"
	switch x := n.node.(type) {
	case *Number:
		v = r.Arg(x.Text) + "::numeric"
		integer, _, _ := strings.Cut(x.Text, ".")
		if len(strings.TrimLeft(integer, "0")) > 1000 {
			e = "true"
		}
	case *String:
		v = r.Arg(x.Value) + "::text"
	case *Bool:
		v = r.Arg(x.Value) + "::boolean"
	case *Null:
		v = r.Arg(nil) + "::" + scalarTypes[typ]
	case *mergeField:
		v = flowParamColumn(n.paramIndex)
	case *Ref:
		col, err := r.Column(n.ref.Path, n.ref.Field)
		if err != nil {
			return "", err
		}
		v, e = fieldValue(col, n.ref.Field.Kind(), typ, blanks)
	case *Global:
		v, e = fieldValue(n.global.sql(r), n.global.field.Kind(), typ, blanks)
	default:
		if x, ok := n.node.(*Call); ok && isWriteFunction(x.Name) {
			var isNew, current, old string
			var kind fieldtype.Kind
			if p := n.flowWrite; p != nil {
				isNew = flowParamColumn(p.isNew)
				current = flowParamColumn(p.current)
				old = flowParamColumn(p.prior)
			} else {
				w, ok := r.(writeResolver)
				if !ok {
					return "", fmt.Errorf("%s requires a write row", x.Name)
				}
				isNew = w.IsNewColumn()
				if x.Name != "ISNEW" {
					field := n.children[0].ref.Field
					kind = field.Kind()
					var err error
					old, err = w.PriorColumn(nil, field)
					if err != nil {
						return "", err
					}
					current, err = r.Column(nil, field)
					if err != nil {
						return "", err
					}
				}
			}
			if x.Name == "ISNEW" {
				v = isNew
				break
			}
			if x.Name == "ISCHANGED" {
				if t := n.children[0].typ; t == TText || t == TPicklist {
					current = "NULLIF(" + current + ",'')"
					old = "NULLIF(" + old + ",'')"
				}
				v = "(NOT " + isNew + " AND " + current + " IS DISTINCT FROM " + old + ")"
				break
			}
			v = "(CASE WHEN " + isNew + " THEN " + current + " ELSE " + old + " END)"
			v, e = fieldValue(v, kind, typ, blanks)
			break
		}

		var children, vs, es []string
		for i, child := range n.children {
			sql, err := emit(child, operandType(n, i, typ), blanks, r)
			if err != nil {
				return "", err
			}
			alias := "a" + strconv.Itoa(i)
			children = append(children, sql+" AS "+alias)
			vs = append(vs, "("+alias+").v")
			es = append(es, "("+alias+").e")
		}
		switch x := n.node.(type) {
		case *Unary:
			op := x.Op
			if op == "!" {
				op = "NOT "
			}
			v, e = op+vs[0], es[0]
		case *Binary:
			v, e = binarySQL(n, x.Op, vs, es)
		case *Call:
			if n.lookup != nil {
				v, e = n.lookup.sql(vs[0], es[0], r, typ, blanks)
				break
			}
			f := functions[x.Name]
			if f.sql == nil {
				return "", fmt.Errorf("SQL generation for function %s is not implemented", x.Name)
			}
			ctx := callContext{Resolver: r}
			if len(vs) > 0 {
				ctx.first = unified(n.children[0].typ, operandType(n, 0, typ))
			}
			v, e = f.sql(vs, es, ctx)
		}
		if len(children) > 0 {
			// Preserve the child projections during planning, too. Flattening them
			// would duplicate each subquery at every attribute reference.
			from = " FROM (SELECT " + strings.Join(children, ",") + " OFFSET 0) s"
		}
	}
	if typ == TText || typ == TPicklist {
		v = "NULLIF(" + v + ",'')"
	}
	if e != "false" {
		v = "CASE WHEN " + e + " THEN NULL ELSE " + v + " END"
	}
	sql := "ROW(" + v + "," + e + ")::sc_formula." + composites[typ]
	switch n.node.(type) {
	case *Call, *Unary, *Binary:
		sql = "(SELECT " + sql + from + ")"
	}
	if len(sql) > maxSQLBytes {
		return "", sqlSizeProblem(n)
	}
	return sql, nil
}

func sqlSizeProblem(n *typedNode) *Problem {
	return &Problem{Code: CodeTooComplex, Message: fmt.Sprintf("generated formula SQL exceeds %d bytes", maxSQLBytes), Pos: n.node.Pos()}
}

// Supply a concrete SQL type to contextual NULLs without mutating the checked tree.
func operandType(n *typedNode, i int, result Type) Type {
	switch x := n.node.(type) {
	case *Call:
		// The first allowed argument type supplies the SQL type of a literal NULL.
		if sig := functions[x.Name].inputs; len(sig) > 0 {
			return sig[i][0]
		}
		switch x.Name {
		case "IF":
			if i == 0 {
				return TBool
			}
			return result
		case "CASE":
			if i == 0 || i%2 == 1 && i+1 < len(n.children) {
				key := n.children[0].typ
				for j := 1; j+1 < len(n.children) && key == TAny; j += 2 {
					key = n.children[j].typ
				}
				return unified(key, TText)
			}
		case "ISNULL":
			return TNumber
		case "VLOOKUP":
			return TText
		case "ISPICKVAL", "ISBLANK", "ISNUMBER":
			return TText
		}
	case *Binary:
		switch x.Op {
		case "=", "!=", "<", "<=", ">", ">=":
			return unified(n.children[0].typ, n.children[1].typ)
		}
		if result == TDate || result == TDateTime {
			return TNumber
		}
	}
	return result
}

func textCompare(op, a, b string) string {
	return "COALESCE(" + a + ",'') COLLATE pg_c_utf8 " + op + " COALESCE(" + b + ",'')"
}

// Guard the predicted character count before evaluating the text expression.
func textLengthGuard(failed, length string) string {
	return guarded(failed, "("+length+")>131072")
}

func binarySQL(n *typedNode, op string, v, e []string) (string, string) {
	a, b := v[0], v[1]
	failed := strings.Join(e, " OR ")
	switch op {
	case "=", "!=", "<", "<=", ">", ">=":
		if operandType(n, 0, n.typ) == TText {
			return textCompare(op, a, b), failed
		}
		return "COALESCE(" + a + op + b + ",false)", failed
	case "&&":
		return logicalSQL("AND", v, e)
	case "||":
		return logicalSQL("OR", v, e)
	case "&", "+":
		if n.typ == TText {
			length := "coalesce(length(" + a + "),0)+coalesce(length(" + b + "),0)"
			return "COALESCE(" + a + ",'') || COALESCE(" + b + ",'')", textLengthGuard(failed, length)
		}
	case "/":
		// PostgreSQL division preserves the input scale. Include guard digits for
		// every integer digit of the divisor, even when the quotient is tiny.
		// A divisor that underflows numeric is reported as division by zero.
		return "(" + a + "*round(1::numeric,40+length(trunc(" + b + ")::text)))/NULLIF(" + b + ",0)", failed + " OR COALESCE(" + b + "=0 OR abs(" + a + ")>=1e1000*abs(" + b + "),false)"
	case "^":
		return powerSQL(a, b, failed)
	}
	if n.typ == TDate || n.typ == TDateTime {
		return offsetSQL(n.typ, op, a, b, failed)
	}
	if n.typ == TNumber && n.children[0].typ != TDate && n.children[0].typ != TDateTime {
		var guard string
		switch op {
		case "+", "-":
			// Compare the second operand with the remaining headroom.
			delta := b
			if op == "-" {
				delta = "(-" + b + ")"
			}
			guard = delta + ">=1e1000-" + a + " OR " + delta + "<= -1e1000-" + a
		case "*":
			// More than 1000 combined integer digits can only fit at the
			// borderline (1001 digits). There the trial product is PG-safe.
			digits := "length(trunc(abs(" + a + "))::text)+length(trunc(abs(" + b + "))::text)"
			guard = "CASE WHEN abs(" + a + ")<1 OR abs(" + b + ")<1 THEN false WHEN " + digits + ">1001 THEN true WHEN " + digits + "=1001 THEN abs(" + a + "*" + b + ")>=1e1000 ELSE false END"
		}
		if guard != "" {
			failed = guarded(failed, guard)
			if op == "*" {
				// Bound accumulated fractional scale while retaining at least 80
				// significant digits for small products and every integer digit.
				product := "(" + a + "*" + b + ")"
				scale := "80+greatest(0,-floor(log(NULLIF(abs(" + product + "),0)))::integer)"
				return "CASE WHEN scale(" + product + ")>80 THEN trim_scale(round(" + product + "," + scale + ")) ELSE " + product + " END", failed
			}
		}
	}
	if op == "-" && n.children[0].typ == TDateTime {
		return "extract(epoch FROM (" + a + "-" + b + "))*round(1::numeric,40)/86400", failed
	}
	return a + op + b, failed
}

func dateLimits(t Type) (string, string) {
	if t == TDate {
		return "date '1700-01-01'", "date '4001-01-01'"
	}
	return "timestamptz '1700-01-01 UTC'", "timestamptz '4001-01-01 UTC'"
}

func offsetSQL(t Type, op, a, b, failed string) (string, string) {
	lo, hi := dateLimits(t)
	delta := b
	if op == "-" {
		delta = "(-" + b + ")"
	}
	offset := "trunc(" + delta + ")"
	lower, upper := "("+lo+"-"+a+")", "("+hi+"-"+a+")"
	value := a + "+" + offset + "::integer"
	if t == TDateTime {
		// Compare in whole microseconds, the resolution of a stored timestamp.
		offset = "round(" + delta + "*86400000000)"
		lower = "extract(epoch FROM " + lower + ")*1000000"
		upper = "extract(epoch FROM " + upper + ")*1000000"
		value = a + "+((" + offset + ")::text || ' microseconds')::interval"
	}
	span := "(date '4000-12-31' - date '1700-01-01')"
	value = "CASE WHEN " + a + " IS NULL THEN NULL ELSE " + value + " END"
	return value, failed + " OR COALESCE(abs(" + b + ")>" + span + " OR " + offset + "<" + lower + " OR " + offset + ">=" + upper + ",false)"
}

func powerSQL(a, b, failed string) (string, string) {
	base := "abs(" + a + ")"
	domain := a + "=0 AND " + b + "<0 OR trunc(" + b + ")<>" + b
	// NULLIF keeps log in its domain even for a zero base.
	magnitude := b + "*log(NULLIF(" + base + ",0)*round(1::numeric,80))"
	// Use the logarithm for early rejection. Near either boundary use the
	// numeric result itself, since logarithms round even for exact powers.
	power := "power(" + a + "*round(1::numeric,1040)," + b + ")"
	guard := "CASE WHEN " + domain + " OR " + magnitude + ">1001 THEN true WHEN " + magnitude + ">=999 THEN abs(" + power + ")>=1e1000 ELSE false END"
	// Keep guard digits below the decimal point for small ordinary results.
	scale := "40+greatest(0,-floor(" + magnitude + ")::integer)"
	normal := "power(" + a + "*round(1::numeric," + scale + ")," + b + ")"
	value := "CASE WHEN " + magnitude + " < -1001 THEN 0 WHEN " + magnitude + " <= -999 THEN " + floorUnderflow(power) + " WHEN " + magnitude + ">=999 THEN trim_scale(" + power + ") ELSE trim_scale(" + normal + ") END"
	return value, failed + " OR " + guard
}

func guarded(failed, guard string) string {
	return failed + " OR COALESCE(" + guard + ",false)"
}

func floorUnderflow(expr string) string {
	return "CASE WHEN abs(" + expr + ")<1e-1000 THEN 0 ELSE trim_scale(" + expr + ") END"
}

func fieldValue(v string, kind fieldtype.Kind, typ Type, blanks Blanks) (string, string) {
	e := "false"
	if kind == fieldtype.Percent {
		v = "(" + v + " * 0.01::numeric)"
	}
	if typ == TDate || typ == TDateTime {
		lo, hi := dateLimits(typ)
		e = "COALESCE(" + v + " < " + lo + " OR " + v + " >= " + hi + ",false)"
	}
	if typ == TNumber && blanks == BlankAsZero {
		v = "COALESCE(" + v + ",0)"
	}
	return v, e
}
