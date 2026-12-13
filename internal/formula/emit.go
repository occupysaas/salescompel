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

// SQL returns one PostgreSQL expression with value and error attributes.
func (c *Checked) SQL(r Resolver) (string, error) {
	return emit(c.root, c.Type, c.blanks, r)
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
	case *String:
		v = r.Arg(x.Value) + "::text"
	case *Bool:
		v = r.Arg(x.Value) + "::boolean"
	case *Null:
		v = r.Arg(nil) + "::" + scalarTypes[typ]
	case *Ref:
		col, err := r.Column(n.ref.Path, n.ref.Field)
		if err != nil {
			return "", err
		}
		v = col
		if n.ref.Field.Kind() == fieldtype.Percent {
			v = "(" + v + " * 0.01::numeric)"
		}
		if typ == TNumber && blanks == BlankAsZero {
			v = "COALESCE(" + v + ",0)"
		}
	default:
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
			f := functions[x.Name]
			if f.sql == nil {
				return "", fmt.Errorf("SQL generation for function %s is not implemented", x.Name)
			}
			v, e = f.sql(vs, es, r)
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
		return "", fmt.Errorf("%s: generated formula SQL exceeds %d bytes", CodeTooComplex, maxSQLBytes)
	}
	return sql, nil
}

// Supply a concrete SQL type to contextual NULLs without mutating the checked tree.
func operandType(n *typedNode, i int, result Type) Type {
	switch x := n.node.(type) {
	case *Call:
		switch x.Name {
		case "IF":
			if i == 0 {
				return TBool
			}
			return result
		case "ISPICKVAL", "ISBLANK":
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
		op = " AND "
	case "||":
		op = " OR "
	case "&", "+":
		if n.typ == TText {
			return "COALESCE(" + a + ",'') || COALESCE(" + b + ",'')", failed
		}
	case "/":
		// PostgreSQL division preserves the input scale. Add guard digits for
		// every integer digit of the divisor, even when the quotient is tiny.
		return "(" + a + "*round(1::numeric,40+length(trunc(" + b + ")::text)))/NULLIF(" + b + ",0)", failed + " OR COALESCE(" + b + "=0,false)"
	case "^":
		domain := "(" + a + "=0 AND " + b + "<0 OR " + a + "<0 AND trunc(" + b + ")<>" + b + ")"
		return "power(" + a + "*round(1::numeric,40)," + b + ")", failed + " OR COALESCE(" + domain + ",false)"
	}
	if n.typ == TDate {
		return a + op + "trunc(" + b + ")::integer", failed
	}
	if n.typ == TDateTime {
		return a + op + "((" + b + "*86400)::text || ' seconds')::interval", failed
	}
	if op == "-" && n.children[0].typ == TDateTime {
		return "extract(epoch FROM (" + a + "-" + b + "))*round(1::numeric,40)/86400", failed
	}
	return a + op + b, failed
}
