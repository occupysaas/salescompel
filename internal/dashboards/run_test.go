package dashboards

import (
	"fmt"
	"salescompel/internal/reports"
	"testing"
)

func str(s string) *string { return &s }

// spec: dsh-01
func TestComponentResults(t *testing.T) {
	r := reports.Result{Total: reports.Totals{Count: 42, Measures: []*string{nil}}}
	for i := 0; i < 23; i++ {
		r.Groups = append(r.Groups, reports.Group{Label: []string{fmt.Sprint(i)}, Totals: reports.Totals{Count: int64(i), Measures: []*string{str(fmt.Sprint(i))}}})
	}
	for _, tc := range []struct {
		kind, dir, first string
		n, more          int
	}{{"Table", "DESC", "22", 10, 13}, {"BarChart", "ASC", "0", 20, 3}, {"Table", "", "22", 10, 13}} {
		c := render(Component{Type: tc.kind, Measure: -1, SortDir: tc.dir}, r, true)
		if c.Status != "ok" || len(c.Rows) != tc.n || c.More != tc.more || c.Rows[0].Label != tc.first {
			t.Fatalf("%+v", c)
		}
	}
	if c := render(Component{Type: "Metric", Measure: -1}, r, true); c.Value == nil || *c.Value != "42" {
		t.Fatal(c)
	}
	if c := render(Component{Type: "Metric", Measure: 0}, r, true); c.Status != "ok" || c.Value != nil {
		t.Fatal(c)
	}
	if c := render(Component{Type: "Metric", Measure: 1}, r, true); c.Status != "error" {
		t.Fatal(c)
	}
	r.Groups = []reports.Group{
		{Label: []string{"smaller"}, Totals: reports.Totals{Measures: []*string{str("9007199254740992.01")}}},
		{Label: []string{"larger"}, Totals: reports.Totals{Measures: []*string{str("9007199254740992.02")}}},
		{Label: []string{"negative"}, Totals: reports.Totals{Measures: []*string{str("-1")}}},
		{Label: []string{"null"}, Totals: reports.Totals{Measures: []*string{nil}}},
	}
	for _, tc := range []struct{ dir, first string }{{"DESC", "larger"}, {"ASC", "negative"}} {
		c := render(Component{Type: "Table", Measure: 0, SortDir: tc.dir}, r, true)
		if c.Rows[0].Label != tc.first || c.Rows[3].Value != nil {
			t.Fatalf("%+v", c.Rows)
		}
	}
}
