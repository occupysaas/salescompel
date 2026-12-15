package rollup_test

import (
	"strings"
	"testing"

	"salescompel/internal/fieldtype"
	"salescompel/internal/listviews"
	"salescompel/internal/rollup"
)

// TestRollupClassifyFilterValues pins that a filter value the list-view
// check accepts but the calculation cannot type is invalid, so no live
// roll-up fails every write under its masters.
func TestRollupClassifyFilterValues(t *testing.T) {
	s := classifySnapshot()
	item := mustObject(t, s, "Item__c")
	item.Prefix = "a01"
	item.Fields[0] = plainField("Id", fieldtype.Id)
	s = withObject(s, item)
	cases := []struct{ name, field, value string }{
		{"Id of another object", "Id", "a02000000000001"},
		{"number past the precision", "Qty__c", "12345678901"},
		{"date before 1700", "Due__c", "1600-01-02"},
		{"date after 4000", "Due__c", "4001-01-02"},
		{"date-time with a comma", "Done__c", "2026-01-02T03:04:05,5Z"},
		{"date-time with a one-digit hour", "Done__c", "2026-01-02T3:04:05Z"},
	}
	for _, c := range cases {
		f, ok := listviews.Field(item, c.field)
		if !ok {
			t.Fatalf("no field %s", c.field)
		}
		if !listviews.ValidFilter(f, "equals", c.value) {
			t.Errorf("%s: the list-view check refuses %q; the case no longer tests the calculation's check", c.name, c.value)
		}
		v, reason, err := rollup.Classify(s, nil, classifyInput("count", "", filterOn(c.field, "equals", c.value)))
		if v != rollup.Invalid || reason != "" || err == nil || !strings.Contains(err.Error(), "is not valid") {
			t.Errorf("%s: verdict %d, reason %q, error %v; want invalid", c.name, v, reason, err)
		}
	}
	// An object the same deploy creates has no prefix yet: an Id filter on it
	// cannot be checked and is refused.
	noPrefix := item
	noPrefix.Prefix = ""
	if v, _, err := rollup.Classify(withObject(s, noPrefix), nil, classifyInput("count", "", filterOn("Id", "equals", "a01000000000001"))); v != rollup.Invalid || err == nil || !strings.Contains(err.Error(), "to exist first") {
		t.Errorf("Id filter without a prefix: verdict %d, error %v; want invalid", v, err)
	}
	for _, kv := range []struct{ field, value string }{
		{"Id", "a01000000000001"}, {"Qty__c", "1234567.125"}, {"Due__c", "1700-01-01"}, {"Done__c", "2026-01-02T03:04:05.5+01:00"},
	} {
		v, reason, err := rollup.Classify(s, nil, classifyInput("count", "", filterOn(kv.field, "equals", kv.value)))
		if v != rollup.Supported || reason != "" || err != nil {
			t.Errorf("%s equals %q: verdict %d, reason %q, error %v; want supported", kv.field, kv.value, v, reason, err)
		}
	}
}
