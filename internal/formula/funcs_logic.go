package formula

import "strings"

// Negative counts specify the minimum for a variadic function.
func sameArgs(name string, count int, operand, result Type) func([]Type) (Type, error) {
	return func(args []Type) (Type, error) {
		if count < 0 && len(args) < -count {
			return TAny, countError(name, "at least 1", len(args))
		}
		if count >= 0 && len(args) != count {
			return TAny, countError(name, count, len(args))
		}
		for i := range args {
			if err := requireType(name, args, i, operand); err != nil {
				return TAny, err
			}
		}
		return result, nil
	}
}
func init() {
	for _, name := range []string{"AND", "OR", "NOT", "ISNUMBER", "ISNULL", "NULLVALUE", "BLANKVALUE"} {
		count, operand := -1, TBool
		switch name {
		case "NOT":
			count = 1
		case "ISNUMBER":
			count, operand = 1, TText
		case "ISNULL":
			count, operand = 1, TAny
		}
		args := sameArgs(name, count, operand, TBool)
		if name == "NULLVALUE" || name == "BLANKVALUE" {
			args = func(a []Type) (Type, error) {
				if len(a) != 2 {
					return TAny, countError(name, 2, len(a))
				}
				return unified(a[0], a[1]), requireType(name, a, 1, a[0])
			}
		}
		functions[name] = fn{name, args, func(v, e []string, _ Resolver) (string, string) {
			failed := strings.Join(e, " OR ")
			switch name {
			case "AND", "OR":
				return strings.Join(v, " "+name+" "), failed
			case "NOT":
				return "NOT " + v[0], failed
			case "ISNUMBER":
				return "COALESCE(" + v[0] + " ~ '^[+-]?([0-9]+([.][0-9]*)?|[.][0-9]+)([eE][+-]?[0-9]+)?$',false)", failed
			case "ISNULL":
				return v[0] + " IS NULL AND pg_typeof(" + v[0] + ") <> 'text'::regtype", failed
			case "NULLVALUE":
				return "CASE WHEN pg_typeof(" + v[0] + ") = 'text'::regtype THEN " + v[0] + " ELSE COALESCE(" + strings.Join(v, ",") + ") END", failed
			default:
				return "COALESCE(" + strings.Join(v, ",") + ")", failed
			}
		}}
	}
}

func caseSQL(v, e []string, _ Resolver) (string, string) {
	var value, failed strings.Builder
	value.WriteString("CASE")
	failed.WriteString(e[0] + " OR CASE")
	for i := 1; i+1 < len(v); i += 2 {
		match := v[0] + " = " + v[i] + " OR (pg_typeof(" + v[0] + ") = 'text'::regtype AND " + v[0] + " IS NULL AND " + v[i] + " IS NULL)"
		value.WriteString(" WHEN " + match + " THEN " + v[i+1])
		failed.WriteString(" WHEN " + e[i] + " THEN true WHEN " + match + " THEN " + e[i+1])
	}
	if len(v)%2 == 0 {
		value.WriteString(" ELSE " + v[len(v)-1])
		failed.WriteString(" ELSE " + e[len(e)-1])
	} else {
		failed.WriteString(" ELSE false")
	}
	return value.String() + " END", failed.String() + " END"
}
