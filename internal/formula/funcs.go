package formula

import (
	"fmt"
	"strings"
)

type fn struct {
	name string
	args func([]Type) (Type, error)
	sql  func(vs, es []string, r Resolver) (v, e string)
}

func noArgs(name string, result Type) fn {
	return fn{name: name, args: func(args []Type) (Type, error) {
		if len(args) != 0 {
			return TAny, countError(name, 0, len(args))
		}
		return result, nil
	}}
}

var functions = map[string]fn{
	"ABS":        numericFunction("ABS", exact(1)),
	"CEILING":    numericFunction("CEILING", exact(1)),
	"FLOOR":      numericFunction("FLOOR", exact(1)),
	"ROUND":      numericFunction("ROUND", exact(2)),
	"TRUNC":      numericFunction("TRUNC", exact(2)),
	"MOD":        numericFunction("MOD", exact(2)),
	"MAX":        numericFunction("MAX", atLeast(1)),
	"MIN":        numericFunction("MIN", atLeast(1)),
	"SQRT":       numericFunction("SQRT", exact(1)),
	"EXP":        numericFunction("EXP", exact(1)),
	"LN":         numericFunction("LN", exact(1)),
	"LOG":        numericFunction("LOG", exact(1)),
	"MCEILING":   numericFunction("MCEILING", exact(1)),
	"MFLOOR":     numericFunction("MFLOOR", exact(1)),
	"AND":        {"AND", sameArgs("AND", atLeast(1), TBool, TBool), booleanEmitter("AND")},
	"OR":         {"OR", sameArgs("OR", atLeast(1), TBool, TBool), booleanEmitter("OR")},
	"NOT":        {"NOT", sameArgs("NOT", exact(1), TBool, TBool), notSQL},
	"ISNUMBER":   {"ISNUMBER", sameArgs("ISNUMBER", exact(1), TText, TBool), isNumberSQL},
	"ISNULL":     {"ISNULL", sameArgs("ISNULL", exact(1), TAny, TBool), isNullSQL},
	"NULLVALUE":  {"NULLVALUE", replacementArgs("NULLVALUE"), nullValueSQL},
	"BLANKVALUE": {"BLANKVALUE", replacementArgs("BLANKVALUE"), blankValueSQL},
	"ISBLANK":    {name: "ISBLANK", args: blankArgs, sql: blankSQL},
	"TODAY":      noArgs("TODAY", TDate),
	"NOW":        noArgs("NOW", TDateTime),
	"IF":         {name: "IF", args: ifArgs, sql: ifSQL},
	"CASE":       {name: "CASE", args: caseArgs, sql: caseSQL},
	"TEXT":       {name: "TEXT", args: textArgs},
	"ISPICKVAL":  {name: "ISPICKVAL", args: pickArgs, sql: pickSQL},
}
var unsupported = map[string]bool{"VLOOKUP": true, "REGEX": true, "INCLUDES": true, "HYPERLINK": true, "IMAGE": true, "GEOLOCATION": true, "DISTANCE": true, "CURRENCYRATE": true, "TIMEVALUE": true, "PRIORVALUE": true, "ISCHANGED": true, "ISNEW": true, "GETSESSIONID": true}

type argError struct {
	code, msg string
	index     int
}

func (e *argError) Error() string { return e.msg }
func countError(name string, want any, got int) error {
	return &argError{CodeWrongArgCount, fmt.Sprintf("Incorrect number of parameters for function '%s()'. Expected %v, received %d", name, want, got), -1}
}
func requireType(name string, args []Type, index int, allowed ...Type) error {
	var names []string
	for _, typ := range allowed {
		if matches(args[index], typ) {
			return nil
		}
		names = append(names, typ.String())
	}
	return &argError{CodeWrongArgType, fmt.Sprintf("Incorrect parameter type for function '%s()'. Expected %s, received %s", name, strings.Join(names, ", "), args[index]), index}
}
func ifArgs(a []Type) (Type, error) {
	if len(a) != 3 {
		return TAny, countError("IF", 3, len(a))
	}
	if err := requireType("IF", a, 0, TBool); err != nil {
		return TAny, err
	}
	return unified(a[1], a[2]), requireType("IF", a, 2, a[1])
}
func caseArgs(a []Type) (Type, error) {
	if len(a) < 3 {
		return TAny, countError("CASE", "at least 3", len(a))
	}
	key, result := a[0], TAny
	if key == TPicklist {
		key = TText
	}
	for i := 1; i < len(a)-1; i += 2 {
		if err := requireType("CASE", a, i, key); err != nil {
			return TAny, err
		}
		key = unified(key, a[i])
		if err := requireType("CASE", a, i+1, result); err != nil {
			return TAny, err
		}
		result = unified(result, a[i+1])
	}
	if len(a)%2 == 1 {
		return result, nil
	}
	last := len(a) - 1
	return unified(result, a[last]), requireType("CASE", a, last, result)
}
func textArgs(a []Type) (Type, error) {
	if len(a) != 1 {
		return TAny, countError("TEXT", 1, len(a))
	}
	return TText, requireType("TEXT", a, 0, TNumber, TDate, TDateTime, TPicklist)
}
func pickArgs(a []Type) (Type, error) {
	if len(a) != 2 {
		return TAny, countError("ISPICKVAL", 2, len(a))
	}
	if err := requireType("ISPICKVAL", a, 0, TPicklist); err != nil {
		return TAny, err
	}
	return TBool, requireType("ISPICKVAL", a, 1, TText)
}

func blankArgs(args []Type) (Type, error) {
	if len(args) != 1 {
		return TAny, countError("ISBLANK", 1, len(args))
	}
	return TBool, requireType("ISBLANK", args, 0, TNumber, TText, TDate, TDateTime, TBool)
}
func ifSQL(v, e []string, _ Resolver) (string, string) {
	choose := func(a, b string) string { return "CASE WHEN " + v[0] + " THEN " + a + " ELSE " + b + " END" }
	return choose(v[1], v[2]), e[0] + " OR " + choose(e[1], e[2])
}
func blankSQL(v, e []string, _ Resolver) (string, string) { return v[0] + " IS NULL", e[0] }
func pickSQL(v, e []string, _ Resolver) (string, string) {
	return textCompare("=", v[0], v[1]), strings.Join(e, " OR ")
}
