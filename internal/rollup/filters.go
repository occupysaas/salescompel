package rollup

import (
	"fmt"
	"regexp"
	"strings"

	"salescompel/internal/fieldtype"
	"salescompel/internal/listviews"
	"salescompel/internal/metadata"
	"salescompel/internal/records"
	"salescompel/internal/soql"
)

// dateLiteral is the shape of a relative date value such as TODAY or
// LAST_N_DAYS:5, the same shape list-view filters accept.
var dateLiteral = regexp.MustCompile(`^[A-Z_]+(:[0-9]+)?$`)

// FieldRef resolves a detail field reference, written either bare
// ("Field__c") or qualified with the detail object ("Detail__c.Field__c"),
// to the bare field name (G63-18). An empty reference stays empty.
func FieldRef(detail, ref string) (string, error) {
	if ref == "" {
		return "", nil
	}
	if !strings.Contains(ref, ".") {
		return ref, nil
	}
	parts := strings.Split(ref, ".")
	if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
		return "", fmt.Errorf("field reference %q is not valid", ref)
	}
	if !strings.EqualFold(parts[0], detail) {
		return "", fmt.Errorf("field %s belongs to another object, not %s", ref, detail)
	}
	return parts[1], nil
}

// CheckFilters checks a roll-up's filter items against the detail object.
// It returns a reason when an item is valid in form but a live roll-up
// cannot calculate it, and an error when an item is not valid. Every item is
// checked for a reason first, so a reason wins over an invalid item.
func CheckFilters(detail metadata.Object, filters []metadata.SummaryFilter) (string, error) {
	for _, item := range filters {
		if item.ValueField != "" {
			return "a filter compares with another field", nil
		}
		name, err := FieldRef(detail.Name, item.Field)
		if err != nil {
			continue
		}
		f, ok := listviews.Field(detail, name)
		if !ok {
			continue
		}
		if k := f.Kind(); (k == fieldtype.Date || k == fieldtype.DateTime) && relativeDate(item.Value) {
			return "a filter uses a relative date", nil
		}
	}
	for _, item := range filters {
		name, err := FieldRef(detail.Name, item.Field)
		if err != nil {
			return "", err
		}
		f, ok := listviews.Field(detail, name)
		if !ok {
			return "", fmt.Errorf("filter field %s is not a field of %s", name, detail.Name)
		}
		if !listviews.ValidFilter(f, item.Operation, item.Value) {
			return "", fmt.Errorf("filter on %s: operation %q with value %q is not valid", f.Name, item.Operation, item.Value)
		}
		// ValidFilter takes some values the calculation refuses (an Id of
		// another object, a number past the field's precision, a date out of
		// range, other date-time forms); such a live roll-up would fail
		// every detail write, so the calculation's own check decides.
		typed := metadata.SummaryFilter{Field: f.Name, Operation: item.Operation, Value: item.Value}
		if err := records.CheckRollupFilter(detail, typed); err != nil {
			return "", fmt.Errorf("filter on %s: operation %q with value %q is not valid: %v", f.Name, item.Operation, item.Value, err)
		}
	}
	return "", nil
}

// relativeDate reports whether v is a relative date value, one whose rows
// change with the calendar rather than with a write (D63-07, G63-09).
func relativeDate(v string) bool {
	if !dateLiteral.MatchString(v) {
		return false
	}
	q, err := soql.Parse("SELECT Id FROM X WHERE D = " + v)
	if err != nil {
		return false
	}
	cmp, ok := q.Where.(*soql.Compare)
	return ok && cmp.Right.Kind == soql.LitDateLiteral
}
