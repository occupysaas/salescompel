package records

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/fieldtype"
	"salescompel/internal/metadata"
	"salescompel/internal/recordid"
)

// The roll-up filter builder gives a stored filter the meaning the same
// filter has in a list view (G63-01): listviews turns it into SOQL and the
// SOQL compiler turns that into SQL. internal/records cannot import
// internal/listviews, so the rules are written here once more, and
// TestRollupFilterMatchesListView (internal/rollup) compares each operation
// and value form with the same filter run as a list view.

// rollupDateLiteral is the shape of a relative date value such as TODAY or
// LAST_N_DAYS:5. A live roll-up never carries one (D63-07).
var rollupDateLiteral = regexp.MustCompile(`^[A-Z_]+(:[0-9]+)?$`)

// rollupDateTime is the date-time form the SOQL lexer reads: whole
// seconds, an optional fraction, then Z or an offset with a colon.
var rollupDateTime = regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}T[0-9]{2}:[0-9]{2}:[0-9]{2}(\.[0-9]+)?(Z|[+-][0-9]{2}:[0-9]{2})$`)

// rollupNumber is the number form a list view accepts.
var rollupNumber = regexp.MustCompile(`^[+-]?[0-9]+(\.[0-9]+)?$`)

// rollupCompare maps a filter operation to its SQL comparison.
var rollupCompare = map[string]string{"equals": "=", "notEqual": "!=", "lessThan": "<", "greaterThan": ">", "lessOrEqual": "<=", "greaterOrEqual": ">="}

// rollupLikeEscape escapes the LIKE wildcards and the escape character.
var rollupLikeEscape = strings.NewReplacer(`\`, `\\`, "%", `\%`, "_", `\_`)

// rollupFilterSQL returns a boolean SQL expression over alias for filters,
// with values appended to args as bind parameters. Identifiers come from
// Field.Column through pgx.Identifier.Sanitize; values are never inlined.
// Each filter is parenthesized and the filters are joined with AND; no
// filters give "". Placeholders continue the numbering of args.
func rollupFilterSQL(detail Object, alias string, filters []metadata.SummaryFilter, args []any) (string, []any, error) {
	parts := make([]string, 0, len(filters))
	for _, filter := range filters {
		if filter.ValueField != "" {
			return "", nil, fmt.Errorf("roll-up filter on %s compares with another field", filter.Field)
		}
		f, ok := rollupDetailField(detail, filter.Field)
		if !ok {
			return "", nil, fmt.Errorf("roll-up filter field %q is not a field of %s", filter.Field, detail.Name)
		}
		col := alias + "." + pgx.Identifier{f.Column}.Sanitize()
		pred, next, err := rollupPredicate(detail, f, col, filter, args)
		if err != nil {
			return "", nil, err
		}
		args = next
		parts = append(parts, "("+pred+")")
	}
	return strings.Join(parts, " AND "), args, nil
}

// CheckRollupFilter reports whether the calculation can build filter's SQL
// over detail: an error here would fail every write under the roll-up's
// masters. filter.Field is the bare field name. The definition checks in
// internal/rollup call it, so a deploy refuses what the calculation would.
// An Id filter on an object without a key prefix yet (one the same deploy
// creates) is refused: its value cannot be checked against the prefix.
func CheckRollupFilter(detail Object, filter metadata.SummaryFilter) error {
	if f, ok := rollupDetailField(detail, filter.Field); ok && f.Kind() == fieldtype.Id && detail.Prefix == "" {
		return fmt.Errorf("roll-up filter on %s needs %s to exist first", f.Name, detail.Name)
	}
	_, _, err := rollupFilterSQL(detail, "d", []metadata.SummaryFilter{filter}, nil)
	return err
}

// rollupDetailField finds the field of o named name, case-insensitively.
func rollupDetailField(o Object, name string) (Field, bool) {
	for _, f := range o.Fields {
		if strings.EqualFold(f.Name, name) {
			return f, true
		}
	}
	return Field{}, false
}

// rollupOperationAllowed is the list view's rule for which operations a
// field kind takes. Multi-select picklists are refused by the caller.
func rollupOperationAllowed(f Field, op string) bool {
	if !f.Filterable {
		return false
	}
	k := f.Kind()
	switch op {
	case "equals", "notEqual":
		return true
	case "lessThan", "greaterThan", "lessOrEqual", "greaterOrEqual":
		return k != fieldtype.TextArea && k != fieldtype.Checkbox && k != fieldtype.Picklist
	case "contains", "notContain", "startsWith":
		return rollupTextKind(k) || k == fieldtype.TextArea
	}
	return false
}

// rollupTextKind lists the kinds that take contains and startsWith, apart
// from TextArea.
func rollupTextKind(k fieldtype.Kind) bool {
	switch k {
	case fieldtype.Text, fieldtype.PersonName, fieldtype.Email, fieldtype.Phone, fieldtype.Url, fieldtype.AutoNumber:
		return true
	}
	return false
}

// rollupCaseInsensitive lists the kinds SOQL compares for equality without
// case. A picklist filter becomes IN, which compares with case.
func rollupCaseInsensitive(k fieldtype.Kind) bool {
	return rollupTextKind(k) || k == fieldtype.TextArea
}

// rollupPredicate renders one filter over col.
func rollupPredicate(detail Object, f Field, col string, filter metadata.SummaryFilter, args []any) (string, []any, error) {
	k, op, v := f.Kind(), filter.Operation, filter.Value
	if k == fieldtype.MultiselectPicklist {
		return "", nil, fmt.Errorf("roll-up filter field %s is a multi-select picklist", f.Name)
	}
	if !rollupOperationAllowed(f, op) {
		return "", nil, fmt.Errorf("roll-up filter operation %q does not apply to %s", op, f.Name)
	}
	param := func(x any) string {
		args = append(args, x)
		return "$" + strconv.Itoa(len(args))
	}
	// A negated comparison also matches a null value, as SOQL's does.
	nilWrap := func(x string) string {
		if f.Nillable {
			return "(" + col + " IS NULL OR " + x + ")"
		}
		return x
	}
	switch {
	case k == fieldtype.Picklist:
		values := strings.Split(v, ",")
		params := make([]string, 0, len(values))
		for _, value := range values {
			params = append(params, param(strings.TrimSpace(value)))
		}
		list := "(" + strings.Join(params, ",") + ")"
		if op == "equals" {
			return col + " IN " + list, args, nil
		}
		return nilWrap(col + " NOT IN " + list), args, nil
	case op == "contains" || op == "notContain" || op == "startsWith":
		pattern := rollupLikeEscape.Replace(v) + "%"
		if op != "startsWith" {
			pattern = "%" + pattern
		}
		like := "(" + col + " COLLATE pg_c_utf8) ILIKE " + param(pattern) + ` ESCAPE '\'`
		if op == "notContain" {
			return nilWrap("NOT (" + like + ")"), args, nil
		}
		return like, args, nil
	case (op == "equals" || op == "notEqual") && rollupCaseInsensitive(k):
		cmp := "="
		if op == "notEqual" {
			cmp = "!="
		}
		pred := "lower(" + col + " COLLATE pg_c_utf8) " + cmp + " lower(" + param(v) + " COLLATE pg_c_utf8)"
		if op == "notEqual" {
			pred = nilWrap(pred)
		}
		return pred, args, nil
	}
	value, cast, err := rollupFilterValue(detail, f, v)
	if err != nil {
		return "", nil, err
	}
	pred := col + " " + rollupCompare[op] + " " + param(value) + cast
	if op == "notEqual" {
		pred = nilWrap(pred)
	}
	return pred, args, nil
}

// rollupFilterValue types a comparison value as the SOQL binder does
// (typeLiteral in internal/soql): numbers rounded to the field's scale and
// refused past its precision, dates and date-times through the fieldtype
// parsers (whole seconds, range checked), an Id with the detail's prefix. It
// returns the parameter's cast suffix. A kind it does not type is refused.
func rollupFilterValue(detail Object, f Field, v string) (any, string, error) {
	k := f.Kind()
	bad := func() (any, string, error) {
		return nil, "", fmt.Errorf("roll-up filter value %q does not fit %s", v, f.Name)
	}
	if k.Numeric() {
		if !rollupNumber.MatchString(v) {
			return bad()
		}
		prec, scale := f.NumericBounds()
		n, err := fieldtype.Decimal(json.Number(strings.TrimPrefix(v, "+")), prec, scale)
		if err != nil {
			return bad()
		}
		return n, "::numeric", nil
	}
	switch k {
	case fieldtype.Checkbox:
		if v != "true" && v != "false" {
			return bad()
		}
		return v == "true", "::bool", nil
	case fieldtype.Date, fieldtype.DateTime:
		if rollupDateLiteral.MatchString(v) {
			return nil, "", fmt.Errorf("roll-up filter on %s uses a relative date", f.Name)
		}
		if k == fieldtype.Date {
			d, err := fieldtype.ParseDate(v)
			if err != nil {
				return bad()
			}
			return d, "::date", nil
		}
		// The form the SOQL lexer reads a list view's value in; ParseDateTime
		// takes more, so it only truncates and checks the range here.
		if !rollupDateTime.MatchString(v) {
			return bad()
		}
		t, err := fieldtype.ParseDateTime(v)
		if err != nil {
			return bad()
		}
		return t, "::timestamptz", nil
	case fieldtype.Id:
		id, err := recordid.Normalize(detail.Prefix, v)
		if err != nil {
			return bad()
		}
		return id, "", nil
	}
	if rollupCaseInsensitive(k) {
		return v, "", nil
	}
	return nil, "", fmt.Errorf("roll-up filter field %s of kind %s cannot be compared", f.Name, k)
}
