package formula

import (
	"fmt"
	"strings"
)

type arity struct {
	count    int
	variadic bool
}

func exact(n int) arity   { return arity{count: n} }
func atLeast(n int) arity { return arity{count: n, variadic: true} }

func sameArgs(name string, count arity, operand, result Type) func([]Type) (Type, error) {
	return func(args []Type) (Type, error) {
		if count.variadic && len(args) < count.count {
			return TAny, countError(name, fmt.Sprintf("at least %d", count.count), len(args))
		}
		if !count.variadic && len(args) != count.count {
			return TAny, countError(name, count.count, len(args))
		}
		for i := range args {
			if err := requireType(name, args, i, operand); err != nil {
				return TAny, err
			}
		}
		return result, nil
	}
}

func replacementArgs(name string) func([]Type) (Type, error) {
	return func(a []Type) (Type, error) {
		if len(a) != 2 {
			return TAny, countError(name, 2, len(a))
		}
		return unified(a[0], a[1]), requireType(name, a, 1, a[0])
	}
}

func booleanEmitter(name string) func([]string, []string, callContext) (string, string) {
	return func(v, e []string, _ callContext) (string, string) { return logicalSQL(name, v, e) }
}

func notSQL(v, e []string, _ callContext) (string, string) {
	return "NOT " + v[0], strings.Join(e, " OR ")
}

func isNumberSQL(v, e []string, _ callContext) (string, string) {
	return "COALESCE(" + v[0] + " ~ '^[+-]?([0-9]+([.][0-9]*)?|[.][0-9]+)([eE][+-]?[0-9]+)?$',false)", strings.Join(e, " OR ")
}

func isNullSQL(v, e []string, _ callContext) (string, string) {
	return v[0] + " IS NULL AND pg_typeof(" + v[0] + ") <> 'text'::regtype", strings.Join(e, " OR ")
}

func nullValueSQL(v, e []string, _ callContext) (string, string) {
	return "CASE WHEN pg_typeof(" + v[0] + ") = 'text'::regtype THEN " + v[0] + " ELSE COALESCE(" + strings.Join(v, ",") + ") END", strings.Join(e, " OR ")
}

func blankValueSQL(v, e []string, _ callContext) (string, string) {
	return "COALESCE(" + strings.Join(v, ",") + ")", strings.Join(e, " OR ")
}

func logicalSQL(name string, v, e []string) (string, string) {
	value := strings.Join(v, " "+name+" ")
	if len(v) == 1 {
		return value, e[0]
	}
	decided := " IS FALSE"
	if name == "OR" {
		decided = " IS TRUE"
	}
	var failed strings.Builder
	failed.WriteString("CASE")
	for i := 0; i < len(v)-1; i++ {
		failed.WriteString(" WHEN " + e[i] + " THEN true WHEN " + v[i] + decided + " THEN false")
	}
	failed.WriteString(" ELSE " + e[len(e)-1] + " END")
	return value, failed.String()
}

func caseSQL(v, e []string, _ callContext) (string, string) {
	var value, failed strings.Builder
	value.WriteString("CASE")
	failed.WriteString(e[0])
	if len(v)%2 == 0 {
		failed.WriteString(" OR " + e[len(e)-1])
	}
	// We assume errors in untaken WHEN results are ignored; the corpus only pins the default.
	failed.WriteString(" OR CASE")
	for i := 1; i+1 < len(v); i += 2 {
		match := v[0] + " = " + v[i]
		value.WriteString(" WHEN " + match + " THEN " + v[i+1])
		failed.WriteString(" WHEN " + e[i] + " THEN true WHEN " + match + " THEN " + e[i+1])
	}
	if len(v)%2 == 0 {
		value.WriteString(" ELSE " + v[len(v)-1])
	}
	return value.String() + " END", failed.String() + " ELSE false END"
}
