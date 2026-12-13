package formula

import "testing"

func TestDateEdges(t *testing.T) {
	testFunctionCorpus(t, "date", "*")
	checkDBValues(t, []emitCase{
		{"ADDMONTHS(NULL,10^100)", TDate, BlankAsBlank, "NULL", false},
		{"DATEVALUE('2024-01-01 24:00:00')", TDate, BlankAsBlank, "NULL", true},
		{"DATETIMEVALUE('2024-01-01 24:00:00')", TDateTime, BlankAsBlank, "NULL", true},
		{"UNIXTIMESTAMP(FROMUNIXTIME(1))", TNumber, BlankAsBlank, "1", false},
		{"DATE(2023,2,29)", TDate, BlankAsBlank, "NULL", true},
		{"FROMUNIXTIME(10^100)", TDateTime, BlankAsBlank, "NULL", true},
		{"ADDMONTHS(DATE(4000,12,31),1)", TDate, BlankAsBlank, "NULL", true},
	})
}
func TestTodayNow(t *testing.T) {
	tx, _, snap := newProbeTenant(t)
	for src, want := range map[string]string{"TEXT(TODAY())": "2026-03-08", "TEXT(NOW())": "2026-03-08 09:30:00Z", "TEXT(DATEVALUE(DATETIMEVALUE('2024-01-01 07:30:00')))": "2023-12-31"} {
		c, p := Compile(snap, probeObject, src, Options{Type: TText})
		if len(p) > 0 {
			t.Fatal(p)
		}
		r := &functionResolver{c: functionCase{TZ: "America/Los_Angeles"}}
		sql, err := c.SQL(r)
		if err != nil {
			t.Fatal(err)
		}
		var got string
		if err := tx.QueryRow(t.Context(), "SELECT ("+sql+").v", r.args...).Scan(&got); err != nil || got != want {
			t.Fatal(src, got, err)
		}
	}
}
