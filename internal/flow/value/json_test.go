package value

import (
	"encoding/json"
	"testing"

	"salescompel/internal/metadata"
)

func TestFieldRoundTrip(t *testing.T) {
	for _, tc := range []struct {
		kind      string
		raw, want any
	}{
		{"currency", "1234567890123456.785", json.Number("1234567890123456.79")},
		{"int", int64(7), json.Number("7")}, {"boolean", false, false}, {"date", "2024-02-29", "2024-02-29"},
		{"datetime", "2024-02-29T10:15:00+01:00", "2024-02-29T09:15:00.000+0000"},
		{"picklist", "Closed", "Closed"}, {"multipicklist", "A;B", "A;B"}, {"string", nil, nil},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			f := metadata.Field{Type: tc.kind, Scale: 2}
			v, err := FromField(f, tc.raw)
			if err != nil {
				t.Fatal(err)
			}
			got := v.Field(f)
			if got != tc.want {
				t.Fatalf("got %v (%T), want %v (%T)", got, got, tc.want, tc.want)
			}
		})
	}
}
func TestJSONRecordCollection(t *testing.T) {
	typ := Type{Kind: KRecord, Collection: true, Object: "Account"}
	v, err := FromJSON(typ, "accounts", json.RawMessage(`[{"Balance":1234567890123456.78},null]`))
	if err != nil {
		t.Fatal(err)
	}
	rows := v.Wire(typ).([]any)
	rows[0].(map[string]any)["Balance"] = 0
	raw, e := json.Marshal(v.Wire(typ))
	if e != nil || string(raw) != `[{"Balance":1234567890123456.78},null]` {
		t.Fatal(string(raw), e)
	}
	if _, err := FromJSON(typ, "accounts", json.RawMessage(`[{},1]`)); err == nil || err.Message != `The input parameter "accounts" can't accept values of type Number.` {
		t.Fatal(err)
	}
}

func TestAdditionalOperandTypes(t *testing.T) {
	checkCompare(t, "Contains", Text("MixedCase"), Text("EDca"), true)
	d, err := Assign("Subtract", Date("2024-03-01"), Num("1"))
	if err != nil {
		t.Fatal(err)
	}
	checkCompare(t, "EqualTo", d, Date("2024-02-29"), true)
	f := metadata.Field{Type: "multipicklist"}
	blue, err := FromField(f, "Blue")
	if err != nil {
		t.Fatal(err)
	}
	m, err := Assign("AddItem", blue, Text("Red"))
	if err != nil || m.Field(f) != "Blue; Red" {
		t.Fatal(m, err)
	}
	base := words("a", "b", "c")
	got, err := Assign("RemoveAll", base, words("c", "a"))
	if err != nil {
		t.Fatal(err)
	}
	checkCompare(t, "EqualTo", got, words("b"), true)
	checkCompare(t, "EqualTo", base, words("a", "b", "c"), true)
	if _, err := Assign("RemovePosition", base, Num("4")); err == nil {
		t.Fatal("out-of-range position")
	}
}

func TestFromFieldMismatch(t *testing.T) {
	for _, tc := range []struct{ kind, raw string }{
		{"boolean", "true"}, {"date", "2024-02-30"}, {"currency", "invalid"},
	} {
		t.Run(tc.kind, func(t *testing.T) {
			if _, err := FromField(metadata.Field{Name: "Example", Type: tc.kind}, tc.raw); err == nil {
				t.Fatalf("accepted %q for %s", tc.raw, tc.kind)
			}
		})
	}
}

func TestCaseInsensitiveTextComparison(t *testing.T) {
	word := Text("MixedCaseWord12")
	checkCompare(t, "EqualTo", word, Text("mixedcaseword12"), true)
	checkCompare(t, "Contains", word, Text("CASE"), true)
	checkCompare(t, "StartsWith", word, Text("mixed"), true)
	checkCompare(t, "EndsWith", word, Text("WORD12"), true)
	checkCompare(t, "LessThan", Text("apple"), word, true)
}
