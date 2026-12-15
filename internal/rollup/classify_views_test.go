package rollup_test

import (
	"strings"
	"testing"

	"salescompel/internal/metadata"
	"salescompel/internal/rollup"
)

// The catalog adds the per-user view dates to every searchable object and
// the RecentlyViewed view (Plan 58). No detail column holds a view date and
// RecentlyViewed has no table to alter, so a deploy never makes either live.
func TestRollupClassifyViewDates(t *testing.T) {
	s := classifySnapshot()
	item := mustObject(t, s, "Item__c")
	item.Fields = append(append([]metadata.Field{}, item.Fields...), metadata.ViewDateFields()...)
	s = withObject(s, item)
	s.Objects = append(s.Objects, metadata.Object{Name: metadata.RecentlyViewedObject, Label: "Recently Viewed", Standard: true,
		Schema: "sc_ui", Table: "recent_views", Fields: metadata.RecentlyViewedFields()})
	recent := classifyInput("count", "")
	recent.Object = metadata.RecentlyViewedObject
	invalid := []struct {
		name string
		in   metadata.FieldInput
		want string
	}{
		{"max of LastViewedDate", classifyInput("max", "LastViewedDate"), "summarized field LastViewedDate is a per-user view date"},
		{"qualified max of LastReferencedDate", classifyInput("max", "Item__c.LastReferencedDate"), "summarized field LastReferencedDate is a per-user view date"},
		{"filter on LastViewedDate", classifyInput("count", "", filterOn("LastViewedDate", "equals", "2026-01-02T03:04:05Z")), "filter field LastViewedDate is a per-user view date"},
		{"RecentlyViewed master", recent, "RecentlyViewed cannot carry a roll-up summary field"},
	}
	for _, c := range invalid {
		v, reason, err := rollup.Classify(s, nil, c.in)
		if v != rollup.Invalid || reason != "" || err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: verdict %d, reason %q, error %v; want %q", c.name, v, reason, err, c.want)
		}
	}
	// A relative date is a reason before any field check, as for the audit
	// dates: such a definition stays stored and is never calculated.
	for _, field := range []string{"LastViewedDate", "CreatedDate"} {
		in := classifyInput("count", "", filterOn(field, "equals", "TODAY"))
		sAudit := s
		if field == "CreatedDate" {
			audited := mustObject(t, s, "Item__c")
			audited.Fields = append(append([]metadata.Field{}, audited.Fields...), metadata.AuditFields()...)
			sAudit = withObject(s, audited)
		}
		if v, reason, err := rollup.Classify(sAudit, nil, in); v != rollup.Unsupported || reason != "a filter uses a relative date" || err != nil {
			t.Errorf("relative date on %s: verdict %d, reason %q, error %v", field, v, reason, err)
		}
	}
}
