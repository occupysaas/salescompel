package formula

import (
	"fmt"
	"strings"
)

func registerScalar(name string, result Type, minimum int, emit func([]string, []string, callContext) (string, string), inputs ...[]Type) {
	functions[name] = fn{inputs, name, func(args []Type) (Type, error) {
		if len(args) < minimum || len(args) > len(inputs) {
			var count any = minimum
			if minimum != len(inputs) {
				count = fmt.Sprintf("%d or %d", minimum, len(inputs))
			}
			return TAny, countError(name, count, len(args))
		}
		for i := range args {
			if err := requireType(name, args, i, inputs[i]...); err != nil {
				return TAny, err
			}
		}
		return result, nil
	}, emit}
}

var textInput = []Type{TText}
var numberInput = []Type{TNumber}
var dateInput = []Type{TDate}

func init() {
	registerScalar("BEGINS", TBool, 2, textSQL("BEGINS"), textInput, textInput)
	registerScalar("CONTAINS", TBool, 2, textSQL("CONTAINS"), textInput, textInput)
	registerScalar("FIND", TNumber, 2, textSQL("FIND"), textInput, textInput, numberInput)
	registerScalar("LEFT", TText, 2, textSQL("LEFT"), textInput, numberInput)
	registerScalar("RIGHT", TText, 2, textSQL("RIGHT"), textInput, numberInput)
	registerScalar("MID", TText, 3, textSQL("MID"), textInput, numberInput, numberInput)
	registerScalar("LEN", TNumber, 1, textSQL("LEN"), textInput)
	registerScalar("LOWER", TText, 1, textSQL("LOWER"), textInput)
	registerScalar("UPPER", TText, 1, textSQL("UPPER"), textInput)
	registerScalar("LPAD", TText, 2, textSQL("LPAD"), textInput, numberInput, textInput)
	registerScalar("RPAD", TText, 2, textSQL("RPAD"), textInput, numberInput, textInput)
	registerScalar("TRIM", TText, 1, textSQL("TRIM"), textInput)
	registerScalar("SUBSTITUTE", TText, 3, textSQL("SUBSTITUTE"), textInput, textInput, textInput)
	registerScalar("TEXT", TText, 1, textSQL("TEXT"), []Type{TNumber, TDate, TDateTime, TPicklist})
	registerScalar("VALUE", TNumber, 1, textSQL("VALUE"), textInput)
	registerScalar("CASESAFEID", TText, 1, textSQL("CASESAFEID"), textInput)
	registerScalar("BR", TText, 0, textSQL("BR"))
}

func textSQL(name string) func([]string, []string, callContext) (string, string) {
	return func(v, e []string, r callContext) (string, string) {
		if name == "BR" {
			return r.Arg("<br>") + "::text", "false"
		}
		a := v[0]
		failed := strings.Join(e, " OR ")
		empty := func(s string) string { return "coalesce(" + s + ",'')" }
		index := func(s string) string { return "least(2147483646,greatest(0,trunc(" + s + ")))::int" }
		switch name {
		case "LEN":
			return "length(" + empty(a) + ")", failed
		case "BEGINS":
			return "starts_with(" + empty(a) + "," + empty(v[1]) + ")", failed
		case "CONTAINS":
			return "strpos(" + empty(a) + "," + empty(v[1]) + ")>0", failed
		case "FIND":
			// Empty search returns start (unobserved).
			start := "1"
			if len(v) == 3 {
				start = "greatest(1," + index(v[2]) + ")"
			}
			pos := "strpos(substr(" + empty(v[1]) + "," + start + ")," + empty(a) + ")"
			return "coalesce(nullif(" + pos + ",0)::numeric+" + start + "-1,0)", failed
		case "LEFT", "RIGHT":
			return name + "(" + a + "," + index(v[1]) + ")", failed
		case "MID":
			return "left(substr(" + a + ",greatest(1," + index(v[1]) + "))," + index(v[2]) + ")", failed
		case "LPAD", "RPAD":
			pad := "''"
			if len(v) == 3 {
				pad = empty(v[2])
			}
			// Bound padding before PostgreSQL allocates the result.
			width := index(v[1])
			value := "CASE WHEN " + pad + "='' THEN left(" + empty(a) + "," + width + ") ELSE " + name + "(" + empty(a) + "," + width + "," + pad + ") END"
			return value, textLengthGuard(failed, width)
		case "TRIM":
			return "btrim(" + a + ", E' \t\r\n')", failed
		case "LOWER", "UPPER":
			convert := func(input string) string { return name + "(" + input + " COLLATE \"und-x-icu\")" }
			// Unicode case mappings expand a character to at most three. For long
			// inputs, measure bounded chunks before converting the full string.
			size := "length(" + a + ")"
			chunk := "substr(" + a + ",i,32768)"
			length := "CASE WHEN " + size + "<=43690 THEN 0 ELSE (SELECT sum(length(" + convert(chunk) + ")) FROM generate_series(1," + size + ",32768) i) END"
			return convert(a), textLengthGuard(failed, length)
		case "SUBSTITUTE":
			old, replacement := empty(v[1]), empty(v[2])
			size := "length(" + a + ")"
			// Count non-overlapping matches by removing them. A blank search has zero matches.
			matches := "coalesce((" + size + "-length(replace(" + a + "," + old + ",'')))/nullif(length(" + old + "),0),0)"
			length := size + "+" + matches + "::bigint*(length(" + replacement + ")-length(" + old + "))"
			return "replace(" + a + "," + old + "," + replacement + ")", textLengthGuard(failed, length)
		case "VALUE":
			valid, _ := isNumberSQL(v, e, r)
			bad := "CASE WHEN " + a + " IS NULL THEN false WHEN NOT (" + valid + ") OR NOT pg_input_is_valid(" + a + ",'numeric') THEN true ELSE abs(" + a + "::numeric)>=1e1000 END"
			return floorUnderflow(a + "::numeric"), guarded(failed, bad)
		case "TEXT":
			switch r.first {
			case TNumber:
				// Drop guard digits from fractional arithmetic when formatting TEXT.
				scale := "greatest(0,39-floor(log(nullif(abs(" + a + "),0)))::int)"
				num := "trim_scale(round(" + a + "," + scale + "))::text"
				return "regexp_replace(" + num + ",'^(-?)0[.]',E'\\\\1.')", failed
			case TDate:
				return "to_char(" + a + ",'YYYY-MM-DD')", failed
			case TDateTime:
				return "to_char(" + a + " AT TIME ZONE 'UTC','YYYY-MM-DD HH24:MI:SS\"Z\"')", failed
			default:
				return a, failed
			}
		case "CASESAFEID":
			var suffix []string
			for group := 0; group < 3; group++ {
				var bits []string
				for j := 0; j < 5; j++ {
					bits = append(bits, fmt.Sprintf("(substr(%s,%d,1) COLLATE \"C\" ~ '^[A-Z]$')::int*%d", a, group*5+j+1, 1<<j))
				}
				suffix = append(suffix, "substr('ABCDEFGHIJKLMNOPQRSTUVWXYZ012345',1+"+strings.Join(bits, "+")+",1)")
			}
			return "CASE WHEN length(" + a + ")=15 THEN " + a + "||" + strings.Join(suffix, "||") + " ELSE " + a + " END", failed
		}
		panic(name)
	}
}
