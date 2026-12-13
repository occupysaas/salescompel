package formula

import "strings"

func init() {
	registerScalar("DATE", TDate, 3, dateSQL("DATE"), numberInput, numberInput, numberInput)
	registerScalar("DATEVALUE", TDate, 1, dateSQL("DATEVALUE"), []Type{TText, TDateTime})
	registerScalar("DATETIMEVALUE", TDateTime, 1, dateSQL("DATETIMEVALUE"), []Type{TText, TDate})
	for _, name := range []string{"DAY", "MONTH", "YEAR", "WEEKDAY", "DAYOFYEAR", "ISOWEEK", "ISOYEAR"} {
		registerScalar(name, TNumber, 1, dateSQL(name), dateInput)
	}
	registerScalar("ADDMONTHS", TDate, 2, dateSQL("ADDMONTHS"), dateInput, numberInput)
	registerScalar("TODAY", TDate, 0, dateSQL("TODAY"))
	registerScalar("NOW", TDateTime, 0, dateSQL("NOW"))
	registerScalar("UNIXTIMESTAMP", TNumber, 1, dateSQL("UNIXTIMESTAMP"), []Type{TDate, TDateTime})
	registerScalar("FROMUNIXTIME", TDateTime, 1, dateSQL("FROMUNIXTIME"), numberInput)
}

func boundedDate(value, failed string, typ Type) (string, string) {
	lo, hi := dateLimits(typ)
	return value, guarded(failed, "("+value+")<"+lo+" OR ("+value+")>="+hi)
}
func dateSQL(name string) func([]string, []string, callContext) (string, string) {
	return func(v, e []string, r callContext) (string, string) {
		if name == "NOW" {
			return boundedDate(r.Now(), "false", TDateTime)
		}
		if name == "TODAY" {
			return boundedDate("("+r.Now()+" AT TIME ZONE "+r.Zone()+")::date", "false", TDate)
		}
		a := v[0]
		failed := strings.Join(e, " OR ")
		switch name {
		case "DATE":
			year, month, day := "trunc("+a+")", "trunc("+v[1]+")", "trunc("+v[2]+")"
			first := "make_date(" + year + "::int," + month + "::int,1)"
			invalid := year + " NOT BETWEEN 1700 AND 4000 OR " + month + " NOT BETWEEN 1 AND 12 OR " + day + " NOT BETWEEN 1 AND 31"
			guard := "CASE WHEN " + invalid + " THEN true ELSE " + day + ">extract(day from " + first + "+interval '1 month -1 day') END"
			return first + "+(" + day + "::int-1)", guarded(failed, guard)
		case "DATEVALUE", "DATETIMEVALUE":
			if r.first == TDateTime {
				return boundedDate("("+a+" AT TIME ZONE "+r.Zone()+")::date", failed, TDate)
			}
			if r.first == TDate {
				return a + "::timestamp AT TIME ZONE 'UTC'", failed
			}
			pattern := "'^[0-9]{4}-[0-9]{2}-[0-9]{2}( ([01][0-9]|2[0-3]):[0-9]{2}:[0-9]{2})?$'"
			if name == "DATETIMEVALUE" {
				pattern = "'^[0-9]{4}-[0-9]{2}-[0-9]{2} ([01][0-9]|2[0-3]):[0-9]{2}:[0-9]{2}$'"
			}
			bad := a + " !~ " + pattern + " OR NOT pg_input_is_valid(" + a + ",'timestamp')"
			ts := "(" + a + "::timestamp)"
			lo, hi := dateLimits(TDate)
			bad = "CASE WHEN " + bad + " THEN true ELSE " + ts + "<" + lo + " OR " + ts + ">=" + hi + " END"
			if name == "DATEVALUE" {
				return ts + "::date", guarded(failed, bad)
			}
			return ts + " AT TIME ZONE 'UTC'", guarded(failed, bad)
		case "ADDMONTHS":
			m := "trunc(" + v[1] + ")"
			delta := "make_interval(months=>" + m + "::int)"
			shifted := "(" + a + "+" + delta + ")"
			end := "date_trunc('month'," + a + "::timestamp)+interval '1 month -1 day'"
			value := "(CASE WHEN " + a + "=" + end + " THEN date_trunc('month'," + shifted + ")+interval '1 month -1 day' ELSE " + shifted + " END)::date"
			lo, hi := dateLimits(TDate)
			value = "CASE WHEN " + a + " IS NULL THEN NULL ELSE " + value + " END"
			guard := "CASE WHEN " + a + " IS NULL THEN false WHEN abs(" + m + ")>27612 THEN true ELSE " + value + "<" + lo + " OR " + value + ">=" + hi + " END"
			return value, guarded(failed, guard)
		case "FROMUNIXTIME":
			lo, hi := dateLimits(TDateTime)
			sec := "round(" + a + ",6)"
			// Keep the whole days separate so fractional seconds retain microsecond precision.
			value := "((date '1970-01-01'+div(" + sec + ",86400)::int)::timestamp + (mod(" + sec + ",86400)::text || ' seconds')::interval) AT TIME ZONE 'UTC'"
			return value, guarded(failed, sec+"<extract(epoch from "+lo+") OR "+sec+">=extract(epoch from "+hi+")")
		case "UNIXTIMESTAMP":
			return "trim_scale(extract(epoch from " + a + "))", failed
		case "WEEKDAY":
			return "extract(dow from " + a + ")+1", failed
		case "DAYOFYEAR":
			return "extract(doy from " + a + ")", failed
		case "ISOWEEK":
			return "extract(week from " + a + ")", failed
		default:
			return "extract(" + name + " from " + a + ")", failed
		}
	}
}
