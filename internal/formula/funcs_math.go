package formula

import "strings"

func init() {
	for _, name := range strings.Fields("ABS CEILING FLOOR ROUND TRUNC MOD MAX MIN SQRT EXP LN LOG MCEILING MFLOOR") {
		count := 1
		switch name {
		case "ROUND", "TRUNC", "MOD":
			count = 2
		case "MAX", "MIN":
			count = -1
		}
		functions[name] = fn{name, sameArgs(name, count, TNumber, TNumber), func(v, e []string, _ Resolver) (string, string) {
			return mathSQL(name, v, strings.Join(e, " OR "))
		}}
	}
}

func mathSQL(name string, v []string, failed string) (string, string) {
	a := v[0]
	call := func(f string) string { return f + "(" + strings.Join(v, ",") + ")" }
	switch name {
	case "CEILING":
		return "sign(" + a + ")*ceil(abs(" + a + "))", guarded(failed, "ceil(abs("+a+"))>=1e1000")
	case "FLOOR":
		return "trunc(" + a + ")", failed
	case "MCEILING", "MFLOOR":
		f := "ceil"
		if name == "MFLOOR" {
			f = "floor"
		}
		return call(f), guarded(failed, "abs("+call(f)+")>=1e1000")
	case "MAX", "MIN":
		f := "greatest"
		if name == "MIN" {
			f = "least"
		}
		return "CASE WHEN " + strings.Join(v, " IS NULL OR ") + " IS NULL THEN NULL ELSE " + call(f) + " END", failed
	case "ROUND", "TRUNC":
		digits := "trunc(" + v[1] + ")"
		expr := name + "(" + a + "," + digits + "::integer)"
		guard := "CASE WHEN abs(" + digits + ")>16383 THEN true"
		if name == "ROUND" {
			guard += " WHEN abs(" + expr + ")>=1e1000 THEN true"
		}
		return expr, guarded(failed, guard+" ELSE false END")
	case "MOD":
		return "CASE WHEN " + v[1] + "=0 THEN " + a + " ELSE " + call("mod") + " END", failed
	case "SQRT", "LN", "LOG":
		return call(name), guarded(failed, a+"<=0")
	case "EXP":
		// Outside this band exp is either beyond the magnitude limit or below
		// the underflow floor used by the power operator.
		expr := "exp(" + a + ")"
		return "CASE WHEN " + a + " < -2303 THEN 0 ELSE " + expr + " END", guarded(failed, "CASE WHEN "+a+">2303 THEN true WHEN "+a+">2302 THEN "+expr+">=1e1000 ELSE false END")
	default:
		return call(name), failed
	}
}
