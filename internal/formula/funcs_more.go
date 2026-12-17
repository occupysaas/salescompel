package formula

import (
	"fmt"
	"strings"

	"salescompel/internal/fieldtype"
)

func init() {
	functions["INCLUDES"] = fn{[][]Type{{TPicklist}, textInput}, includesArgs, includesSQL}
	functions["REGEX"] = fn{[][]Type{textInput, textInput}, rangeArgs("REGEX", TBool, 2, textInput, textInput), regexSQL}
	functions["HYPERLINK"] = fn{[][]Type{textInput, textInput, textInput}, rangeArgs("HYPERLINK", TText, 2, textInput, textInput, textInput), hyperlinkSQL}
	functions["IMAGE"] = fn{[][]Type{textInput, textInput, numberInput, numberInput}, rangeArgs("IMAGE", TText, 2, textInput, textInput, numberInput, numberInput), imageSQL}
	// The second input is the constant a single-currency tenant reads (literalArgs).
	functions["CURRENCYRATE"] = fn{[][]Type{textInput, numberInput}, rangeArgs("CURRENCYRATE", TNumber, 1, textInput), currencyRateSQL}
}

// rangeArgs checks the count and the type of each argument.
func rangeArgs(name string, result Type, minimum int, inputs ...[]Type) func([]Type) (Type, error) {
	return func(args []Type) (Type, error) {
		if len(args) < minimum || len(args) > len(inputs) {
			var count any = minimum
			switch len(inputs) - minimum {
			case 0:
			case 1:
				count = fmt.Sprintf("%d or %d", minimum, len(inputs))
			default:
				count = fmt.Sprintf("%d to %d", minimum, len(inputs))
			}
			return TAny, countError(name, count, len(args))
		}
		for i := range args {
			if err := requireType(name, args, i, inputs[i]...); err != nil {
				return TAny, err
			}
		}
		return result, nil
	}
}

func includesArgs(a []Type) (Type, error) {
	if len(a) != 2 {
		return TAny, countError("INCLUDES", 2, len(a))
	}
	if !matches(a[0], TPicklist) {
		return TAny, &argError{CodeWrongArgType, "Incorrect parameter type for function 'INCLUDES()'. Expected Multi-Select Picklist, received " + a[0].String(), 0}
	}
	return TBool, requireType("INCLUDES", a, 1, TText)
}

// multiArg is the field reference INCLUDES's first argument may bind as a
// multi-select picklist: the argument itself, or the field of PRIORVALUE.
func multiArg(n Node) *Ref {
	if c, ok := n.(*Call); ok && c.Name == "PRIORVALUE" && len(c.Args) == 1 {
		n = c.Args[0]
	}
	r, _ := n.(*Ref)
	return r
}

// isMultiField reports whether a checked argument reads a multi-select
// picklist field, directly or through PRIORVALUE.
func isMultiField(n *typedNode) bool {
	if c, ok := n.node.(*Call); ok && c.Name == "PRIORVALUE" && len(n.children) == 1 {
		n = n.children[0]
	}
	return n.ref != nil && n.definition == nil && n.ref.Field.Kind() == fieldtype.MultiselectPicklist
}

// literalArgs applies the rules that need an argument's syntax, not only its
// type, after fn.args accepted the call, and gives CURRENCYRATE the snapshot's
// currency mode. It reports whether the call passed.
func (f *frame) literalArgs(x *Call, t *typedNode) bool {
	switch x.Name {
	case "INCLUDES":
		if !isMultiField(t.children[0]) {
			f.fail(x.Args[0].Pos(), CodeWrongArgType, "Incorrect parameter type for function 'INCLUDES()'. Expected Multi-Select Picklist, received %s", t.children[0].typ)
			return false
		}
		if s, ok := x.Args[1].(*String); !ok || s.Value == "" {
			f.fail(x.Args[1].Pos(), CodeWrongArgType, "Incorrect parameter type for function 'INCLUDES()'. Expected a non-empty text literal")
			return false
		}
	case "REGEX":
		s, ok := x.Args[1].(*String)
		if !ok {
			f.fail(x.Args[1].Pos(), CodeWrongArgType, "Incorrect parameter type for function 'REGEX()'. Expected a text literal")
			return false
		}
		if err := checkRegex(s.Value); err != nil {
			f.fail(x.Args[1].Pos(), CodeWrongArgType, "%s", err)
			return false
		}
	case "CURRENCYRATE":
		if !f.snap.MultiCurrency {
			// Every code converts at 1 in a single-currency tenant. The
			// constant rides as a second operand, so the code's own error
			// still propagates.
			one := &typedNode{node: &Number{location{x.Pos()}, "1"}, typ: TNumber}
			t.children = append(t.children, one)
		}
	}
	return true
}

func includesSQL(v, e []string, _ callContext) (string, string) {
	// A multi-select value is stored as its selected values joined by ';'.
	return "coalesce(" + v[1] + "=ANY(string_to_array(" + v[0] + ",';')),false)", strings.Join(e, " OR ")
}

func regexSQL(v, e []string, _ callContext) (string, string) {
	// The pattern must match the whole text; a blank text never matches. The C
	// collation keeps \w, \d and \s to ASCII, as Java's classes are, whatever
	// the database's locale.
	match := "coalesce((" + v[0] + " COLLATE \"C\") ~ ('^(?:'||coalesce(" + v[1] + ",'')||')$'),false)"
	return "(coalesce(" + v[0] + ",'')<>'' AND " + match + ")", strings.Join(e, " OR ")
}

// htmlEntities are html.EscapeString's replacements as SQL literals, & first.
var htmlEntities = [][2]string{{"'&'", "'&amp;'"}, {"''''", "'&#39;'"}, {"'<'", "'&lt;'"}, {"'>'", "'&gt;'"}, {`'"'`, "'&#34;'"}}

// htmlEscapeSQL escapes text for an HTML attribute or element; NULL is empty.
func htmlEscapeSQL(v string) string {
	s := "coalesce(" + v + ",'')"
	for _, r := range htmlEntities {
		s = "replace(" + s + "," + r[0] + "," + r[1] + ")"
	}
	return s
}

// scriptURLSQL is true for a URL with a javascript scheme once every control
// character and space is removed (text can't hold NUL) and ASCII letters are
// lower-cased.
func scriptURLSQL(v string) string {
	return `starts_with(lower(regexp_replace(coalesce(` + v + `,''),E'[\\x01-\\x20]','','g') COLLATE "C"),'javascript:')`
}

// markupSQL finishes HYPERLINK and IMAGE: an error in any argument, a script
// URL or a result longer than any text value is an error.
func markupSQL(value, url string, e []string) (string, string) {
	failed := guarded(strings.Join(e, " OR "), scriptURLSQL(url))
	return value, textLengthGuard(failed, "length("+value+")")
}

func hyperlinkSQL(v, e []string, _ callContext) (string, string) {
	target := "'_blank'"
	if len(v) == 3 {
		target = htmlEscapeSQL(v[2])
	}
	value := `'<a href="'||` + htmlEscapeSQL(v[0]) + `||'" target="'||` + target + `||'">'||` + htmlEscapeSQL(v[1]) + `||'</a>'`
	return markupSQL(value, v[0], e)
}

func imageSQL(v, e []string, r callContext) (string, string) {
	value := `'<img src="'||` + htmlEscapeSQL(v[0]) + `||'" alt="'||` + htmlEscapeSQL(v[1]) + `||'"'`
	for i, name := range []string{"height", "width"} {
		if len(v) > i+2 {
			// Formatted as TEXT formats a number: a whole number has no decimals.
			n, _ := textSQL("TEXT")([]string{v[i+2]}, []string{"false"}, callContext{Resolver: r.Resolver, first: TNumber})
			value += `||' ` + name + `="'||coalesce(` + n + `,'')||'"'`
		}
	}
	return markupSQL(value+`||' border="0"/>'`, v[0], e)
}

// currencyRateSQL reads the code's conversion rate in the evaluating tenant,
// as SOQL's convertCurrency does (soql/currency.go); an unknown code reads 1.
// With a second operand the tenant has a single currency (literalArgs).
func currencyRateSQL(v, e []string, r callContext) (string, string) {
	failed := strings.Join(e, " OR ")
	if len(v) == 2 {
		return v[1], failed
	}
	rate := "(SELECT sc_cr.conversion_rate FROM sc_setup.currency_types sc_cr WHERE sc_cr.tenant_id=" + r.Tenant() + " AND sc_cr.iso_code=" + v[0] + ")"
	return "coalesce(" + rate + ",1::numeric)", failed
}
