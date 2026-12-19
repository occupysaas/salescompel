package soql

import (
	"strings"
	"time"

	"salescompel/internal/fieldtype"
)

// dateRangeCast is the SQL type a date-literal range compares as. A date field
// and a DAY_ONLY result are calendar dates, so the range stays a date and is
// independent of the PostgreSQL session TimeZone. MIN/MAX over date-time and
// plain date-time fields remain instants.
// spec: soql-04
func dateRangeCast(left BoundValue) string {
	if left.Field.Kind() == fieldtype.Date || left.Func == "DAY_ONLY" {
		return "date"
	}
	return "timestamptz"
}

// dayStart is midnight of t's calendar day in t's location.
func dayStart(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, t.Location())
}

// calendarDate is the UTC midnight of t's calendar day in t's location, the
// form date-typed parameters take.
func calendarDate(t time.Time) time.Time {
	y, m, d := t.Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
}

func addDays(t time.Time, n int) time.Time { return t.AddDate(0, 0, n) }

// weekStart is the Sunday on or before t (en_US default). spec: soql-04
func weekStart(t time.Time) time.Time {
	d := dayStart(t)
	// time.Weekday: Sunday=0
	return addDays(d, -int(d.Weekday()))
}

func monthStart(t time.Time) time.Time {
	y, m, _ := t.Date()
	return time.Date(y, m, 1, 0, 0, 0, 0, t.Location())
}

func addMonths(t time.Time, n int) time.Time {
	y, m, _ := t.Date()
	// Callers pass month starts, so add whole months from the first.
	return time.Date(y, m, 1, 0, 0, 0, 0, t.Location()).AddDate(0, n, 0)
}

func quarterStart(t time.Time) time.Time {
	y, m, _ := t.Date()
	q := time.Month((int(m)-1)/3*3 + 1)
	return time.Date(y, q, 1, 0, 0, 0, 0, t.Location())
}

func addQuarters(t time.Time, n int) time.Time { return addMonths(t, 3*n) }

func yearStart(t time.Time) time.Time {
	y, _, _ := t.Date()
	return time.Date(y, 1, 1, 0, 0, 0, 0, t.Location())
}

func addYears(t time.Time, n int) time.Time { return addMonths(t, 12*n) }

// dateFuncSQL renders a documented date function in UTC. Fiscal periods are
// calendar periods until Plan 33. spec: soql-04, soql-05
func dateFuncSQL(fn, col string) string {
	return dateFuncExpr(fn, col, col+` AT TIME ZONE 'UTC'`)
}

// dateFuncSQLDate renders a date function on a Date value. A Date is already
// a calendar day, so it must not round-trip through a timestamptz: the session
// TimeZone would shift its day, month or year. The cast to a timestamp without
// a time zone keeps HOUR_IN_DAY working (it is 0): PostgreSQL has no hour of a
// date.
func dateFuncSQLDate(fn, col string) string {
	if fn == "DAY_ONLY" {
		return col
	}
	return dateFuncExpr(fn, col, "CAST("+col+" AS timestamp)")
}

// dateFuncExpr renders fn over at, the expression it reads, keeping col as
// the fallback for a name that is not a documented date function.
func dateFuncExpr(fn, col, at string) string {
	switch fn {
	case "DAY_ONLY":
		return "(" + at + ")::date"
	case "CALENDAR_YEAR", "FISCAL_YEAR":
		return "EXTRACT(YEAR FROM " + at + ")::int"
	case "CALENDAR_QUARTER", "FISCAL_QUARTER":
		return "EXTRACT(QUARTER FROM " + at + ")::int"
	case "CALENDAR_MONTH", "FISCAL_MONTH":
		return "EXTRACT(MONTH FROM " + at + ")::int"
	case "DAY_IN_MONTH":
		return "EXTRACT(DAY FROM " + at + ")::int"
	case "DAY_IN_WEEK":
		return "EXTRACT(DOW FROM " + at + ")::int"
	case "DAY_IN_YEAR":
		return "EXTRACT(DOY FROM " + at + ")::int"
	case "HOUR_IN_DAY":
		return "EXTRACT(HOUR FROM " + at + ")::int"
	case "WEEK_IN_MONTH", "WEEK_IN_YEAR":
		return "EXTRACT(WEEK FROM " + at + ")::int"
	}
	return col
}

// DateLiteralRange returns the half-open range a date literal covers at now,
// with day boundaries at midnight in loc (the user's time zone; nil is UTC).
// Weeks start on Sunday; fiscal periods equal calendar periods. Relative N
// is 1–1000 for every unit. spec: soql-04
func DateLiteralRange(lit Literal, now time.Time, loc *time.Location) (start, end time.Time, err error) {
	if lit.Kind != LitDateLiteral {
		return time.Time{}, time.Time{}, malformed("expected date literal")
	}
	name := strings.ToUpper(lit.Text)
	n := lit.N
	if loc == nil {
		loc = time.UTC
	}
	today := dayStart(now.In(loc))

	// Relative-period N bounds (days documented as 1–1000; applied uniformly).
	// LAST_N_*/NEXT_N_* contain _N_; N_*_AGO start with N_.
	if strings.Contains(name, "_N_") || strings.HasPrefix(name, "N_") {
		if n < 1 || n > 1000 {
			return time.Time{}, time.Time{}, malformed("date literal N out of range")
		}
	}

	switch name {
	// Single days.
	case "YESTERDAY":
		return addDays(today, -1), today, nil
	case "TODAY":
		return today, addDays(today, 1), nil
	case "TOMORROW":
		return addDays(today, 1), addDays(today, 2), nil

	// Days windows: LAST includes today; NEXT is the mirror including today.
	case "LAST_90_DAYS":
		return addDays(today, -90), addDays(today, 1), nil
	case "NEXT_90_DAYS":
		return today, addDays(today, 91), nil
	case "LAST_N_DAYS":
		return addDays(today, -n), addDays(today, 1), nil
	case "NEXT_N_DAYS":
		return today, addDays(today, n+1), nil
	case "N_DAYS_AGO":
		d := addDays(today, -n)
		return d, addDays(d, 1), nil

	// Weeks (Sunday start). Period family excludes the current period for
	// LAST_N_* and takes n periods after current for NEXT_N_*.
	case "LAST_WEEK":
		return addDays(weekStart(today), -7), weekStart(today), nil
	case "THIS_WEEK":
		return weekStart(today), addDays(weekStart(today), 7), nil
	case "NEXT_WEEK":
		return addDays(weekStart(today), 7), addDays(weekStart(today), 14), nil
	case "LAST_N_WEEKS":
		return addDays(weekStart(today), -7*n), weekStart(today), nil
	case "NEXT_N_WEEKS":
		return addDays(weekStart(today), 7), addDays(weekStart(today), 7*(n+1)), nil
	case "N_WEEKS_AGO":
		return addDays(weekStart(today), -7*n), addDays(weekStart(today), -7*(n-1)), nil

	// Months.
	case "LAST_MONTH":
		return addMonths(monthStart(today), -1), monthStart(today), nil
	case "THIS_MONTH":
		return monthStart(today), addMonths(monthStart(today), 1), nil
	case "NEXT_MONTH":
		return addMonths(monthStart(today), 1), addMonths(monthStart(today), 2), nil
	case "LAST_N_MONTHS":
		return addMonths(monthStart(today), -n), monthStart(today), nil
	case "NEXT_N_MONTHS":
		return addMonths(monthStart(today), 1), addMonths(monthStart(today), n+1), nil
	case "N_MONTHS_AGO":
		return addMonths(monthStart(today), -n), addMonths(monthStart(today), -n+1), nil

	// Quarters (calendar == fiscal).
	case "LAST_QUARTER", "LAST_FISCAL_QUARTER":
		return addQuarters(quarterStart(today), -1), quarterStart(today), nil
	case "THIS_QUARTER", "THIS_FISCAL_QUARTER":
		return quarterStart(today), addQuarters(quarterStart(today), 1), nil
	case "NEXT_QUARTER", "NEXT_FISCAL_QUARTER":
		return addQuarters(quarterStart(today), 1), addQuarters(quarterStart(today), 2), nil
	case "LAST_N_QUARTERS", "LAST_N_FISCAL_QUARTERS":
		return addQuarters(quarterStart(today), -n), quarterStart(today), nil
	case "NEXT_N_QUARTERS", "NEXT_N_FISCAL_QUARTERS":
		return addQuarters(quarterStart(today), 1), addQuarters(quarterStart(today), n+1), nil
	case "N_QUARTERS_AGO", "N_FISCAL_QUARTERS_AGO":
		return addQuarters(quarterStart(today), -n), addQuarters(quarterStart(today), -n+1), nil

	// Years (calendar == fiscal).
	case "LAST_YEAR", "LAST_FISCAL_YEAR":
		return addYears(yearStart(today), -1), yearStart(today), nil
	case "THIS_YEAR", "THIS_FISCAL_YEAR":
		return yearStart(today), addYears(yearStart(today), 1), nil
	case "NEXT_YEAR", "NEXT_FISCAL_YEAR":
		return addYears(yearStart(today), 1), addYears(yearStart(today), 2), nil
	case "LAST_N_YEARS", "LAST_N_FISCAL_YEARS":
		return addYears(yearStart(today), -n), yearStart(today), nil
	case "NEXT_N_YEARS", "NEXT_N_FISCAL_YEARS":
		return addYears(yearStart(today), 1), addYears(yearStart(today), n+1), nil
	case "N_YEARS_AGO", "N_FISCAL_YEARS_AGO":
		return addYears(yearStart(today), -n), addYears(yearStart(today), -n+1), nil
	}
	return time.Time{}, time.Time{}, malformed("unknown date literal")
}

// dateRange is DateLiteralRange in the caller's time zone. Date-typed
// comparisons take the local calendar dates. spec: soql-04
func (b *binder) dateRange(lit Literal, cast string) (time.Time, time.Time, error) {
	start, end, err := DateLiteralRange(lit, b.now(), b.p.Location)
	if err != nil || cast != "date" {
		return start.UTC(), end.UTC(), err
	}
	return calendarDate(start), calendarDate(end), nil
}
