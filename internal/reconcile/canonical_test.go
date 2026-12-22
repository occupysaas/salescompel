package reconcile

import (
	"crypto/sha256"
	"fmt"
	"slices"
	"testing"
)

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
