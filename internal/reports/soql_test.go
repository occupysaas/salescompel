package reports

import (
	"strings"
	"testing"

	"salescompel/internal/fieldtype"
	"salescompel/internal/listviews"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
)

func runCatalog() metadata.Snapshot {
	s := catalog()
	s.Objects[0].Fields = append(s.Objects[0].Fields, metadata.Complete(metadata.Field{Name: "StageName", Options: metadata.Options{Kind: fieldtype.Picklist}}))
	return s
}
func summary() Definition {
	d := definition()
	d.Format = "Summary"
	d.Groupings = []Grouping{{"StageName", "ASC", ""}, {"CloseDate", "DESC", "Month"}}
	d.Measures = []Measure{{"SUM", "Amount"}, {"AVG", "Amount"}}
	return d
}

// spec: rpt-04, rpt-05
func TestTotalsSOQL(t *testing.T) {
	d := summary()
	d.Scope = "Mine"
	d.Filters = []listviews.Filter{{Field: "Name", Operation: "equals", Value: "O'Brien"}, {Field: "Amount", Operation: "greaterThan", Value: "0"}}
	q, e := totalsSOQL(runCatalog(), d, "005000000000001AAA")
	if e != nil {
		t.Fatal(e)
	}
	for _, part := range []string{"COUNT(Id)", "SUM(Amount)", "COUNT(Amount)", "GROUP BY StageName, CALENDAR_YEAR(CloseDate), CALENDAR_MONTH(CloseDate)", `Name = 'O\'Brien' AND Amount > 0 AND OwnerId = '005000000000001AAA'`} {
		if !strings.Contains(q, part) {
			t.Errorf("missing %s in %s", part, q)
		}
	}
	if strings.Count(q, "SUM(Amount)") != 1 {
		t.Fatal("duplicate SUM", q)
	}
	d.Format = "Tabular"
	d.Groupings = nil
	q, e = totalsSOQL(runCatalog(), d, "x")
	if e != nil || strings.Contains(q, "GROUP BY") {
		t.Fatal(q, e)
	}
}

// spec: rpt-06
func TestDetailSOQL(t *testing.T) {
	d := summary()
	d.SortPath = "Name"
	d.SortDirection = "DESC"
	q, e := detailSOQL(runCatalog(), d, "x", 20)
	if e != nil {
		t.Fatal(e)
	}
	if !strings.Contains(q, "SELECT Name, StageName, CloseDate FROM Opportunity") || !strings.Contains(q, "ORDER BY StageName ASC NULLS LAST, CloseDate DESC NULLS LAST, Name DESC NULLS LAST") || !strings.HasSuffix(q, "LIMIT 21") {
		t.Fatal(q)
	}
}

// spec: rpt-02, rpt-05
func TestGeneratedLookupPathAtHopLimit(t *testing.T) {
	s := runCatalog()
	for i := range s.Objects {
		s.Objects[i].Fields = append(s.Objects[i].Fields, metadata.Complete(metadata.Field{Name: "Id", Options: metadata.Options{Kind: fieldtype.Id}}))
	}
	d := summary()
	g := Grouping{Path: "Owner.Manager.ManagerId", Order: "ASC"}
	exprs := groupExpressions(s, d, g)
	p := resolved(s, d, exprs[1])
	if p.Field.Name != "Name" || p.SOQL != "Owner.Manager.Manager.Name" || len(p.Hops) != 3 {
		t.Fatalf("%+v", p)
	}
	// The stored definition still has the public two-hop limit.
	if _, e := ResolvePath(s, s.Objects[0], exprs[1]); e == nil {
		t.Fatal("public path limit widened")
	}
}

// spec: rpt-01
func TestReportFilterErrorMessage(t *testing.T) {
	d := summary()
	d.Filters = []listviews.Filter{{Field: "Amount", Operation: "equals", Value: "secret-filter-value"}}
	for _, build := range []func() (string, error){func() (string, error) { return totalsSOQL(runCatalog(), d, "user") }, func() (string, error) { return detailSOQL(runCatalog(), d, "user", 20) }} {
		_, e := build()
		if e == nil || e.Error() != "FIELD_INTEGRITY_EXCEPTION: Invalid report filter" {
			t.Fatalf("%v", e)
		}
	}
}

// spec: rpt-03, rpt-06
func TestDetailReferenceRequiresTargetAccess(t *testing.T) {
	s := runCatalog()
	d := definition()
	d.Columns = []string{"AccountId"}
	perms := policy.Union(policy.PermissionSet{Objects: map[string]policy.ObjectAccess{"Opportunity": {Read: true}}})
	_, cols, hidden, e := checkAccess(s, d, perms)
	if e != nil || len(cols) != 0 || len(hidden) != 1 || hidden[0] != "AccountId" {
		t.Fatal(cols, hidden, e)
	}
}
