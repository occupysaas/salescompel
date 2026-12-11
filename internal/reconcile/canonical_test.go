package reconcile

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"testing"

	"salescompel/internal/metadata"
)

func TestCanonicalByType(t *testing.T) {
	for _, tc := range []struct {
		typ   string
		value any
		want  string
	}{
		{"string", "  a  ", "  a  "},
		{"textarea", "a\r\nb", "a\nb"},
		{"multipicklist", "b;a", "a;b"},
		{"currency", 1000, "1000"},
		{"currency", "1000.0", "1000"},
		{"currency", "1000.00", "1000"},
		{"currency", "1E3", "1000"},
		{"currency", "-0", "0"},
		{"currency", "12.50", "12.5"},
		{"double", json.Number("9007199254740993.01"), "9007199254740993.01"},
		{"percent", "-0.005", "-0.01"},
		{"boolean", true, "true"},
		{"boolean", "TRUE", "true"},
		{"boolean", "1", "true"},
		{"boolean", "0", "false"},
		{"date", "2021-01-05", "2021-01-05"},
		{"datetime", "2021-01-05T09:30:01.000+0000", "2021-01-05T09:30:01.000Z"},
		{"datetime", "2021-01-05T10:30:01+01:00", "2021-01-05T09:30:01.000Z"},
		{"datetime", "2021-01-05T09:30:01Z", "2021-01-05T09:30:01.000Z"},
		{"datetime", "2021-01-05T09:30:01.123456Z", "2021-01-05T09:30:01.123Z"},
		{"id", "001AC0000000001", "001AC0000000001YAA"},
		{"reference", "001AC0000000001YAA", "001AC0000000001YAA"},
		{"currency", nil, ""},
		{"date", "", ""},
	} {
		got, err := Canonical(metadata.Field{Type: tc.typ, Scale: 2}, tc.value)
		if err != nil || got != tc.want {
			t.Errorf("%s %v: got %q, %v; want %q", tc.typ, tc.value, got, err, tc.want)
		}
	}
}

func TestCanonicalInvalid(t *testing.T) {
	for typ, value := range map[string]string{"id": "short", "currency": "1/2", "boolean": "yes", "date": "2021-02-30", "datetime": "yesterday"} {
		if _, err := Canonical(metadata.Field{Type: typ}, value); err == nil {
			t.Errorf("%s accepted invalid input", typ)
		}
	}
}

func TestRecordHashOrderFree(t *testing.T) {
	a := map[string]string{"B": "second", "A": "first"}
	b := map[string]string{"A": "first", "B": "second"}
	want := fmt.Sprintf("%x", sha256.Sum256([]byte("A\x1ffirst\x1eB\x1fsecond\x1e")))
	if RecordHash(a) != want || RecordHash(b) != want {
		t.Fatal("unexpected record hash")
	}
	b["A"] = "changed"
	if RecordHash(b) == want {
		t.Fatal("changed field retained hash")
	}
}

func TestDigestSorted(t *testing.T) {
	hashes := []string{"b", "a", "a"}
	want := fmt.Sprintf("%x", sha256.Sum256([]byte("a\na\nb")))
	if Digest(hashes) != want || !slices.Equal(hashes, []string{"b", "a", "a"}) {
		t.Fatal("wrong digest or mutated input")
	}
	if Digest(nil) != fmt.Sprintf("%x", sha256.Sum256(nil)) {
		t.Fatal("unexpected empty digest")
	}
}
