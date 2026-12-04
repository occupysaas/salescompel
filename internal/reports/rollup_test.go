package reports

import (
	"encoding/json"
	"fmt"
	"math/big"
	"testing"
)

func number(s string) any { return json.Number(s) }
func wantMeasure(t *testing.T, got *string, want string) {
	t.Helper()
	if got == nil {
		t.Fatalf("nil, want %s", want)
	}
	a, ok := new(big.Rat).SetString(*got)
	b, _ := new(big.Rat).SetString(want)
	if !ok || a.Cmp(b) != 0 {
		t.Fatalf("got %s want %s", *got, want)
	}
}

// spec: rpt-04
func TestRollupExactDecimals(t *testing.T) {
	d := summary()
	d.Groupings = d.Groupings[:1]
	d.Measures = d.Measures[:1]
	rows := make([]map[string]any, 10000)
	for i := range rows {
		rows[i] = map[string]any{"StageName": fmt.Sprint(i), "n": int64(1), "m0": number("0.10")}
	}
	r, e := rollup(runCatalog(), d, rows)
	if e != nil {
		t.Fatal(e)
	}
	wantMeasure(t, r.Total.Measures[0], "1000.00")
	if r.Total.Count != 10000 {
		t.Fatal(r.Total)
	}
}

// spec: rpt-04
func TestRollupAverage(t *testing.T) {
	d := summary()
	d.Groupings = d.Groupings[:1]
	d.Measures = []Measure{{"AVG", "Amount"}}
	r, e := rollup(runCatalog(), d, []map[string]any{{"StageName": "A", "n": int64(2), "m0": number("1"), "c0": int64(1)}, {"StageName": "B", "n": int64(2), "m0": number("4"), "c0": int64(2)}})
	if e != nil {
		t.Fatal(e)
	}
	// The exact rational remains available; no per-group average is rounded.
	wantMeasure(t, r.Total.Measures[0], "1.66666666666666666666666666666667")
	r, e = rollup(runCatalog(), d, nil)
	if e != nil || r.Total.Measures[0] != nil {
		t.Fatal(r, e)
	}
}

// spec: rpt-04
func TestRollupMinMax(t *testing.T) {
	d := summary()
	d.Groupings = d.Groupings[:1]
	d.Measures = []Measure{{"MIN", "Amount"}, {"MAX", "Amount"}, {"MIN", "Name"}}
	r, e := rollup(runCatalog(), d, []map[string]any{{"StageName": "A", "n": int64(1), "m0": number("10"), "m1": number("10"), "m2": "Zulu"}, {"StageName": "B", "n": int64(1), "m0": number("2"), "m1": number("2"), "m2": "Alpha"}})
	if e != nil {
		t.Fatal(e)
	}
	wantMeasure(t, r.Total.Measures[0], "2")
	wantMeasure(t, r.Total.Measures[1], "10")
	if *r.Total.Measures[2] != "Alpha" {
		t.Fatal(r)
	}
}

// spec: rpt-05
func TestRollupBlankGroupLast(t *testing.T) {
	for _, order := range []string{"ASC", "DESC"} {
		d := summary()
		d.Groupings = []Grouping{{"StageName", order, ""}}
		d.Measures = nil
		r, e := rollup(runCatalog(), d, []map[string]any{{"StageName": nil, "n": int64(1)}, {"StageName": "B", "n": int64(1)}, {"StageName": "A", "n": int64(1)}})
		if e != nil {
			t.Fatal(e)
		}
		if r.Groups[2].Key[0] != "" || r.Groups[2].Label[0] != "(blank)" {
			t.Fatal(r)
		}
		want := "A"
		if order == "DESC" {
			want = "B"
		}
		if r.Groups[0].Key[0] != want {
			t.Fatal(r)
		}
	}
}

// spec: rpt-04, rpt-05
func TestRollupNestedAverages(t *testing.T) {
	d := summary()
	rows := []map[string]any{{"StageName": "A", "g1_0": int32(2026), "g1_1": int32(12), "n": int64(2), "m0": number("1"), "c1": int64(1)}, {"StageName": "A", "g1_0": int32(2027), "g1_1": int32(1), "n": int64(2), "m0": number("4"), "c1": int64(2)}}
	r, e := rollup(runCatalog(), d, rows)
	if e != nil {
		t.Fatal(e)
	}
	if len(r.Groups) != 1 || len(r.Groups[0].Groups) != 2 || r.Groups[0].Count != 4 {
		t.Fatal(r)
	}
	wantMeasure(t, r.Groups[0].Measures[0], "5")
	wantMeasure(t, r.Groups[0].Measures[1], "1.66666666666666666666666666666667")
	a, e := readTotal(runCatalog(), d, rows[0])
	if e != nil {
		t.Fatal(e)
	}
	b, e := readTotal(runCatalog(), d, rows[1])
	if e != nil {
		t.Fatal(e)
	}
	a.add(b, d)
	if new(big.Rat).Quo(a.measures[1].value, new(big.Rat).SetInt64(a.measures[1].count)).Cmp(big.NewRat(5, 3)) != 0 {
		t.Fatal("average lost exact precision before serialization")
	}
}

// spec: rpt-04
func TestRollupRejectsFloat(t *testing.T) {
	d := summary()
	d.Groupings = d.Groupings[:1]
	_, e := rollup(runCatalog(), d, []map[string]any{{"StageName": "A", "n": int64(1), "m0": 0.1, "c1": int64(1)}})
	if e == nil {
		t.Fatal("float64 aggregate accepted")
	}
}

// spec: rpt-05
func TestRollupNumericGroupOrder(t *testing.T) {
	d := summary()
	d.Groupings = []Grouping{{"Amount", "ASC", ""}}
	d.Measures = nil
	r, e := rollup(runCatalog(), d, []map[string]any{{"Amount": number("10"), "n": int64(1)}, {"Amount": number("2"), "n": int64(1)}})
	if e != nil {
		t.Fatal(e)
	}
	if r.Groups[0].Key[0] != "2" {
		t.Fatal(r.Groups)
	}
}

// spec: rpt-04
func TestDecimalStringPreservesFinitePrecision(t *testing.T) {
	const text = "0.000000000000000000000000000000000000001"
	r, _ := new(big.Rat).SetString(text)
	if got := decimalString(r); got != text {
		t.Fatalf("got %s want %s", got, text)
	}
}

// spec: rpt-04
func TestAverageNullCountKeepsRecordCountStrict(t *testing.T) {
	d := summary()
	d.Measures = []Measure{{Function: "AVG", Path: "Amount"}}
	total, e := readTotal(runCatalog(), d, map[string]any{"n": int64(1), "c0": nil})
	if e != nil || total.count != 1 || total.totals(d).Measures[0] != nil {
		t.Fatal(total, e)
	}
	if _, e := readTotal(runCatalog(), d, map[string]any{"n": nil, "c0": nil}); e == nil {
		t.Fatal("missing record count accepted")
	}
	if _, e := readTotal(runCatalog(), d, map[string]any{"n": int64(1), "c0": "bad"}); e == nil {
		t.Fatal("invalid non-null average count accepted")
	}
}
