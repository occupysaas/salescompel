package reports

import "testing"

// spec: rpt-06
func TestDetailMissingGroup(t *testing.T) {
	for _, levels := range []int{1, 2} {
		t.Run(string(rune('0'+levels)), func(t *testing.T) {
			d := summary()
			d.Groupings = d.Groupings[:levels]
			record := map[string]any{"Name": "new row", "StageName": "New", "CloseDate": "2026-12-31"}
			totals := []map[string]any{{"StageName": "Existing", "g1_0": int32(2026), "g1_1": int32(12), "n": int64(1), "m0": number("1"), "c1": int64(1)}}
			r, e := rollup(runCatalog(), d, totals)
			if e != nil {
				t.Fatal(e)
			}
			attachDetails(&r, runCatalog(), d, []map[string]any{record, {"Name": "existing row", "StageName": "Existing", "CloseDate": "2026-12-31"}})
			leaf := r.Groups[0]
			if levels == 2 {
				leaf = leaf.Groups[0]
			}
			if len(leaf.Rows) != 1 || leaf.Rows[0][0] != "existing row" || r.Total.Count != 1 {
				t.Fatalf("%+v", r)
			}
		})
	}
}
