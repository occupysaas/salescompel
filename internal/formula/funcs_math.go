package formula

import "strings"

func numericFunction(name string, count arity) fn {
	return fn{nil, name, sameArgs(name, count, TNumber, TNumber), func(v, e []string, _ callContext) (string, string) {
		return mathSQL(name, v, strings.Join(e, " OR "))
	}}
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
		guard := a + "<=0"
		if name == "SQRT" {
			guard = a + "<0"
		}
		// Extra fractional places retain precision for tiny roots and logs near one.
		expr := name + "(" + a + "*round(1::numeric,40))"
		return "trim_scale(" + expr + ")", guarded(failed, guard)
	case "EXP":
		// Outside this band exp is either beyond the magnitude limit or below
		// the underflow floor used by the power operator.
		// log10(e) converts the exponent to an approximate decimal magnitude.
		// Only small results need additional fractional places.
		scale := "greatest(0,40-floor(" + a + "*0.434294481903252)::integer)"
		expr := "exp(" + a + "*round(1::numeric," + scale + "))"
		// PostgreSQL caps exp's fractional scale at 1000. Square a half
		// exponent to retain guard digits around the underflow boundary.
		half := "exp(" + a + "*0.5*round(1::numeric,550))"
		return "CASE WHEN " + a + " < -2303 THEN 0 WHEN " + a + " < -2100 THEN " + floorUnderflow(half+"*"+half) + " ELSE trim_scale(" + expr + ") END", guarded(failed, "CASE WHEN "+a+">2303 THEN true WHEN "+a+">2302 THEN exp("+a+")>=1e1000 ELSE false END")
	default:
		return call(name), failed
	}
}
