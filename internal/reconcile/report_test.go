package reconcile

import (
	"encoding/csv"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestReportArithmetic(t *testing.T) {
	r := Report{Objects: []ObjectResult{{Object: "Account", InputRows: 7, Differs: 6, Absent: 1}}}
	for i := int64(1); i <= 6; i++ {
		r.Add("Account", Difference{Row: i, Code: "typo"})
	}
	r.AddLoadOutcome("Account", Difference{Row: 7, Code: "typo"})
	o := r.Objects[0]
	if r.Explained != 1 || r.Unexplained != 6 || o.Codes["typo"] != 7 || !slices.Equal(o.FirstRows["typo"], []int64{1, 2, 3, 4, 5}) || o.Matched+o.Differs+o.Absent+o.NotCompared != o.InputRows {
		t.Fatalf("%+v", r)
	}
}
func TestExitCode(t *testing.T) {
	var r Report
	r.Add("Account", Difference{Code: "changed-after-load"})
	if r.ExitCode() != 0 || len(r.Changed) != 1 {
		t.Fatal(r)
	}
	r.Add("Account", Difference{Code: "record-missing"})
	if r.ExitCode() != 4 {
		t.Fatal(r)
	}
}
func TestMarkdownOrder(t *testing.T) {
	dir := t.TempDir()
	var r Report
	r.Add("Account", Difference{Code: "value-differs"})
	r.AddLoadOutcome("Account", Difference{Code: "load-failed"})
	if err := WriteReport(dir, r, false); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, "reconcile-report.md"))
	if err != nil {
		t.Fatal(err)
	}
	tail := string(data)
	for _, want := range []string{"## Unexplained", "value-differs", "## Changed", "## Explained", "load-failed", "## Counts"} {
		_, after, found := strings.Cut(tail, want)
		if !found {
			t.Fatal(tail, want)
		}
		tail = after
	}
	data, err = os.ReadFile(filepath.Join(dir, "reconcile-report.json"))
	if err != nil {
		t.Fatal(err)
	}
	var saved Report
	if err = json.Unmarshal(data, &saved); err != nil || saved.Format != "salescompel-reconcile-report" || saved.Version != 1 || saved.Unexplained != 1 {
		t.Fatal(saved, err)
	}
	if WriteReport(dir, r, false) == nil {
		t.Fatal("overwrote report")
	}
	if err := WriteReport(dir, r, true); err != nil {
		t.Fatal(err)
	}
}
func TestNoValuesWritten(t *testing.T) {
	dir := t.TempDir()
	w, err := NewDiffWriter(dir)
	if err != nil {
		t.Fatal(err)
	}
	d := Difference{Row: 1, SourceID: "s", TargetID: "t", Code: "unknown", Fields: []string{"Name", "OwnerId"}}
	if err = w.Write("Account", d); err != nil {
		t.Fatal(err)
	}
	if err = w.WriteLoadOutcome("Account", d); err != nil {
		t.Fatal(err)
	}
	if err = w.Close(); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(filepath.Join(dir, "differences", "Account.csv"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil || len(rows) != 3 || !slices.Equal(rows[0], []string{"Row", "SourceId", "TargetId", "Code", "Explained", "Fields"}) || !slices.Equal(rows[1], []string{"1", "s", "t", "unknown", "false", "Name;OwnerId"}) || rows[2][4] != "true" {
		t.Fatal(rows, err)
	}
}

func TestChangedRecordLimit(t *testing.T) {
	var r Report
	for i := int64(1); i <= 1001; i++ {
		for _, field := range []string{"Industry", "Name"} {
			r.Add("Account", Difference{Row: i, Code: CodeChangedAfterLoad, Fields: []string{field}})
		}
	}
	if r.ChangedTotal != 1001 || len(r.Changed) != 1000 || r.Explained != 2002 {
		t.Fatalf("total %d, listed %d, explained %d", r.ChangedTotal, len(r.Changed), r.Explained)
	}
	for i, d := range r.Changed {
		if d.Row != int64(i+1) || !slices.Equal(d.Fields, []string{"Industry", "Name"}) {
			t.Fatal(d)
		}
	}
	if !strings.Contains(markdown(r), "Showing the first 1000 of 1001 changed records") {
		t.Fatal("missing truncation notice")
	}
}
