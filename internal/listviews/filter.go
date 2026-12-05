// Package listviews owns saved list definitions and reusable typed filters.
package listviews

import (
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"salescompel/internal/contract"
	"salescompel/internal/fieldtype"
	"salescompel/internal/metadata"
	"salescompel/internal/recordid"
	"salescompel/internal/soql"
)

type Filter struct {
	Field     string `json:"field"`
	Operation string `json:"operation"`
	Value     string `json:"value"`
}
type View struct {
	ID            string   `json:"id"`
	Object        string   `json:"object"`
	DeveloperName string   `json:"developerName"`
	Label         string   `json:"label"`
	OwnerID       string   `json:"ownerID"`
	Visibility    string   `json:"visibility"`
	Builtin       string   `json:"builtin"`
	FilterScope   string   `json:"filterScope"`
	Filters       []Filter `json:"filters"`
	Columns       []string `json:"columns"`
	SortField     string   `json:"sortField"`
	SortDirection string   `json:"sortDirection"`
	// RecentIDs is populated by the store for this caller, never accepted on writes.
	RecentIDs []string `json:"-"`
}
type Sort struct{ Field, Direction string }

var identifier = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
var numeric = regexp.MustCompile(`^[+-]?[0-9]+(\.[0-9]+)?$`)
var dateLiteral = regexp.MustCompile(`^[A-Z_]+(:[0-9]+)?$`)

func integrity(at string) error {
	return contract.Invalid("FIELD_INTEGRITY_EXCEPTION", "Invalid list view "+at)
}
func Field(o metadata.Object, name string) (metadata.Field, bool) {
	for _, f := range o.Fields {
		if strings.EqualFold(f.Name, name) {
			return f, true
		}
	}
	return metadata.Field{}, false
}
func Validate(o metadata.Object, v View) error {
	if !identifier.MatchString(o.Name) || len(v.Filters) > 10 {
		return integrity("filters")
	}
	if len(v.Columns) < 1 || len(v.Columns) > 15 {
		return integrity("columns")
	}
	seen := map[string]bool{}
	for _, name := range v.Columns {
		f, ok := Field(o, name)
		if !ok || seen[f.Name] || f.Type == "address" || f.Type == "location" {
			return integrity("columns")
		}
		seen[f.Name] = true
	}
	f, ok := Field(o, v.SortField)
	if !ok || !f.Sortable {
		return integrity("sort field")
	}
	if v.SortDirection != "ASC" && v.SortDirection != "DESC" {
		return integrity("sort direction")
	}
	if v.FilterScope != "Everything" && v.FilterScope != "Mine" {
		return integrity("scope")
	}
	if _, ok := Field(o, "OwnerId"); v.FilterScope == "Mine" && !ok {
		return integrity("scope")
	}
	for i, filter := range v.Filters {
		f, ok := Field(o, filter.Field)
		if !ok || !ValidFilter(f, filter.Operation, filter.Value) {
			return integrity(fmt.Sprintf("filter %d", i+1))
		}
	}
	return nil
}
func validOperation(f metadata.Field, op string) bool {
	k := f.Kind()
	if k == fieldtype.MultiselectPicklist {
		return op == "includes" || op == "excludes"
	}
	if !f.Filterable {
		return false
	}
	switch op {
	case "equals", "notEqual":
		return true
	case "lessThan", "greaterThan", "lessOrEqual", "greaterOrEqual":
		return k != fieldtype.TextArea && k != fieldtype.Checkbox && k != fieldtype.Picklist
	case "contains", "notContain", "startsWith":
		return k == fieldtype.Text || k == fieldtype.PersonName || k == fieldtype.TextArea || k == fieldtype.Email || k == fieldtype.Phone || k == fieldtype.Url || k == fieldtype.AutoNumber
	}
	return false
}
func validValue(f metadata.Field, v string) bool {
	if !utf8.ValidString(v) || strings.ContainsRune(v, 0) {
		return false
	}
	k := f.Kind()
	if k.Numeric() {
		return numeric.MatchString(v)
	}
	switch k {
	case fieldtype.Checkbox:
		return v == "true" || v == "false"
	case fieldtype.Lookup, fieldtype.MasterDetail, fieldtype.Id:
		if len(v) != 15 && len(v) != 18 {
			return false
		}
		_, e := recordid.Normalize(v[:3], v)
		return e == nil
	case fieldtype.Date, fieldtype.DateTime:
		format := "2006-01-02"
		if k == fieldtype.DateTime {
			format = time.RFC3339Nano
		}
		if _, e := time.Parse(format, v); e == nil {
			return true
		}
		if !dateLiteral.MatchString(v) {
			return false
		}
		q, e := soql.Parse("SELECT Id FROM X WHERE D = " + v)
		if e != nil {
			return false
		}
		cmp, ok := q.Where.(*soql.Compare)
		if !ok || cmp.Right.Kind != soql.LitDateLiteral {
			return false
		}
		_, _, e = soql.DateLiteralRange(cmp.Right, time.Now(), nil)
		return e == nil
	}
	return true
}
func quote(s string) string {
	return "'" + strings.NewReplacer(`\`, `\\`, "'", `\'`, "\n", `\n`, "\r", `\r`, "\t", `\t`).Replace(s) + "'"
}

// ValidFilter shares list-view operator and value rules with resolved report fields.
// spec: rpt-01, rpt-02
func ValidFilter(f metadata.Field, op, value string) bool {
	return validOperation(f, op) && validValue(f, value)
}

// FilterSOQL compiles a validated filter using its resolved field expression.
// spec: rpt-01, rpt-02
func FilterSOQL(fieldSOQL string, f metadata.Field, filter Filter) (string, error) {
	if !ValidFilter(f, filter.Operation, filter.Value) {
		return "", integrity("filter")
	}
	return filterExpression(fieldSOQL, f, filter), nil
}

func filterSQL(o metadata.Object, filter Filter) string {
	f, _ := Field(o, filter.Field)
	expr, _ := FilterSOQL(f.Name, f, filter)
	return expr
}

func filterExpression(fieldSOQL string, f metadata.Field, filter Filter) string {
	v := filter.Value
	if f.Kind().Numeric() {
		v = strings.TrimPrefix(v, "+")
	}
	op := map[string]string{"equals": "=", "notEqual": "!=", "lessThan": "<", "greaterThan": ">", "lessOrEqual": "<=", "greaterOrEqual": ">="}[filter.Operation]
	if f.Kind() == fieldtype.Picklist || f.Kind() == fieldtype.MultiselectPicklist {
		values := strings.Split(v, ",")
		for i := range values {
			values[i] = quote(strings.TrimSpace(values[i]))
		}
		op = map[string]string{"equals": "IN", "notEqual": "NOT IN", "includes": "INCLUDES", "excludes": "EXCLUDES"}[filter.Operation]
		return fieldSOQL + " " + op + " (" + strings.Join(values, ",") + ")"
	}
	if filter.Operation == "contains" || filter.Operation == "notContain" || filter.Operation == "startsWith" {
		v = quote(v)
		v = strings.NewReplacer("%", `\%`, "_", `\_`).Replace(v[1 : len(v)-1])
		if filter.Operation != "startsWith" {
			v = "%" + v
		}
		v += "%"
		expr := fieldSOQL + " LIKE '" + v + "'"
		if filter.Operation == "notContain" {
			return "(NOT " + expr + ")"
		}
		return expr
	}
	if !(f.Kind().Numeric() || f.Kind() == fieldtype.Checkbox || f.Kind() == fieldtype.Date || f.Kind() == fieldtype.DateTime) {
		v = quote(v)
	}
	return fieldSOQL + " " + op + " " + v
}
func Compile(o metadata.Object, v View, user string, override *Sort) (string, error) {
	if override != nil {
		v.SortField, v.SortDirection = override.Field, override.Direction
	}
	if e := Validate(o, v); e != nil {
		return "", e
	}
	cols := []string{}
	seen := map[string]bool{}
	for _, name := range append(append([]string{}, v.Columns...), "Id") {
		f, _ := Field(o, name)
		if !seen[f.Name] {
			cols = append(cols, f.Name)
			seen[f.Name] = true
		}
	}
	q := "SELECT " + strings.Join(cols, ", ") + " FROM " + o.Name
	conditions := []string{}
	for _, f := range v.Filters {
		conditions = append(conditions, filterSQL(o, f))
	}
	if v.FilterScope == "Mine" {
		conditions = append(conditions, "OwnerId = "+quote(user))
	}
	if v.Builtin == "Recent" {
		ids := []string{}
		for _, id := range v.RecentIDs {
			ids = append(ids, quote(id))
		}
		if len(ids) == 0 {
			conditions = append(conditions, "Id = null")
		} else {
			conditions = append(conditions, "Id IN ("+strings.Join(ids, ",")+")")
		}
	}
	if len(conditions) > 0 {
		q += " WHERE " + strings.Join(conditions, " AND ")
	}
	f, _ := Field(o, v.SortField)
	nulls := "FIRST"
	if v.SortDirection == "DESC" {
		nulls = "LAST"
	}
	// Recent membership is ordered by its caller-specific recency after SOQL
	// security filtering; SOQL has no ordering expression for an arbitrary ID list.
	q += " ORDER BY " + f.Name + " " + v.SortDirection + " NULLS " + nulls
	if f.Name != "Id" {
		q += ", Id ASC NULLS FIRST"
	}
	return q, nil
}
