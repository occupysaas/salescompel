package records

import (
	"testing"

	"salescompel/internal/fieldtype"
	"salescompel/internal/metadata"
)

// M2-1: keys that match the same row take the same lock.
func TestUpsertKeyLockName(t *testing.T) {
	number := Field{Name: "Num__c", Type: "double", Precision: 18, Scale: 2, Options: metadata.Options{Kind: fieldtype.Number}}
	text := Field{Name: "Key__c", Type: "string", Options: metadata.Options{Kind: fieldtype.Text}}
	lock := func(f Field, v string) string {
		n, ok := keyLockName("t1", "Keyed__c", f, v)
		if !ok {
			t.Fatalf("no lock for %s %q", f.Name, v)
		}
		return n
	}
	if lock(number, "10") != lock(number, "10.0") || lock(number, "10") != lock(number, "10.00") {
		t.Fatal("10 and 10.0 take different number key locks")
	}
	if lock(number, "10") == lock(number, "11") {
		t.Fatal("10 and 11 share a lock")
	}
	if lock(text, "Abc") != lock(text, "aBC ") {
		t.Fatal("text keys that match fold to different locks")
	}
	if lock(text, "10") == lock(text, "10.0") {
		t.Fatal("text keys 10 and 10.0 do not match each other")
	}
	if _, ok := keyLockName("t1", "Keyed__c", number, ""); ok {
		t.Fatal("a blank key takes a lock")
	}
}
