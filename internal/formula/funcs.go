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
	"TODAY": noArgs("TODAY", TDate),
	"NOW":   noArgs("NOW", TDateTime),
	"IF":    {name: "IF", args: ifArgs}, "CASE": {name: "CASE", args: caseArgs}, "TEXT": {name: "TEXT", args: textArgs}, "ISPICKVAL": {name: "ISPICKVAL", args: pickArgs},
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
	if len(a) < 4 || len(a)%2 != 0 {
		return TAny, countError("CASE", "an even number of at least 4", len(a))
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
