package dryrun

import (
	"testing"

	"salescompel/internal/fieldtype"
)

func TestValueRules(t *testing.T) {
	picklist := &valueRule{kind: fieldtype.Picklist, values: map[string]bool{"A": true, "B": true}, restricted: true}
	open := &valueRule{kind: fieldtype.Picklist, values: map[string]bool{"A": true}}
	multi := &valueRule{kind: fieldtype.MultiselectPicklist, values: map[string]bool{"A": true, "B": true}, restricted: true}
	money := &valueRule{kind: fieldtype.Currency, precision: 5, scale: 2}
	whole := &valueRule{kind: fieldtype.Number, precision: 3}
	tests := []struct {
		name string
		rule *valueRule
		in   string
		want valueResult
	}{
		{"null passes", money, "", valueOK},
		{"id 15", &valueRule{kind: fieldtype.Id}, "001000000000001", valueOK},
		{"id 18", &valueRule{kind: fieldtype.Lookup}, "001000000000001AAA", valueOK},
		{"id 16", &valueRule{kind: fieldtype.Id}, "0010000000000011", valueRejected},
		{"id punctuation", &valueRule{kind: fieldtype.Id}, "00100000000000-", valueRejected},
		{"bool upper", &valueRule{kind: fieldtype.Checkbox}, "TRUE", valueOK},
		{"bool 0", &valueRule{kind: fieldtype.Checkbox}, "0", valueOK},
		{"bool yes", &valueRule{kind: fieldtype.Checkbox}, "yes", valueRejected},
		{"decimal", money, "123.45", valueOK},
		{"decimal rounds scale", money, "1.005", valueOK},
		{"decimal too big", money, "12345.00", valueRejected},
		{"decimal junk", money, "abc", valueRejected},
		{"integer", whole, "123", valueOK},
		{"integer too big", whole, "1234", valueRejected},
		{"date", &valueRule{kind: fieldtype.Date}, "2026-01-01", valueOK},
		{"date bad", &valueRule{kind: fieldtype.Date}, "2026-02-30", valueRejected},
		{"datetime bulk", &valueRule{kind: fieldtype.DateTime}, "2026-01-01T00:00:00.000Z", valueOK},
		{"datetime query", &valueRule{kind: fieldtype.DateTime}, "2026-01-01T00:00:00.000+0000", valueOK},
		{"datetime no ms", &valueRule{kind: fieldtype.DateTime}, "2026-01-01T00:00:00Z", valueOK},
		{"datetime bad", &valueRule{kind: fieldtype.DateTime}, "yesterday", valueRejected},
		{"picklist member", picklist, "A", valueOK},
		{"picklist outside", picklist, "Z", valueRejected},
		{"picklist unrestricted", open, "Z", valueUnlisted},
		{"multi ok", multi, "A;B", valueOK},
		{"multi bad part", multi, "A;Z", valueRejected},
		{"text fits", &valueRule{kind: fieldtype.Text, length: 3}, "äöü", valueOK},
		{"text long", &valueRule{kind: fieldtype.Text, length: 3}, "abcd", valueRejected},
	}
	for _, tt := range tests {
		if got := tt.rule.check(tt.in); got != tt.want {
			t.Errorf("%s: check(%q) = %v, want %v", tt.name, tt.in, got, tt.want)
		}
	}
}

func TestUnusableKindsAreNotChecked(t *testing.T) {
	for _, k := range []fieldtype.Kind{fieldtype.Address, fieldtype.Geolocation, fieldtype.EncryptedText, fieldtype.AutoNumber, fieldtype.Formula} {
		if (&valueRule{kind: k, length: 1, precision: 1}).usable() != nil {
			t.Errorf("%s is value-checked", k)
		}
	}
	if (&valueRule{kind: fieldtype.Text, length: 0}).usable() != nil {
		t.Error("text without a length is value-checked")
	}
}
