package value

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

// A few bytes of a response can ask for an object of every declared field, so
// what FromWireWithin allocates is charged before it is allocated.
func TestFromWireWithinLimit(t *testing.T) {
	t.Parallel()
	wide := &ApexClass{Name: "Wide"}
	for i := range 200 {
		wide.Fields = append(wide.Fields, ApexField{Name: fmt.Sprintf("f%d", i), Type: Type{Kind: KString}})
	}
	lookup := func(string) (*ApexClass, bool) { return wide, true }
	const limit = 1 << 20
	for _, tc := range []struct {
		name string
		typ  Type
		item string
		n    int
		fits bool
	}{
		{"few objects", Type{Kind: KApex, Object: "Wide", Collection: true}, "{}", 10, true},
		{"empty objects", Type{Kind: KApex, Object: "Wide", Collection: true}, "{}", 1000, false},
		{"few numbers", Type{Kind: KNumber, Collection: true}, "1", 1000, true},
		{"numbers", Type{Kind: KNumber, Collection: true}, "1", 20_000, false},
		{"nulls", Type{Kind: KString, Collection: true}, "null", 50_000, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			raw := json.RawMessage("[" + strings.TrimSuffix(strings.Repeat(tc.item+",", tc.n), ",") + "]")
			v, err := FromWireWithin(tc.typ, lookup, raw, limit)
			if tc.fits && (err != nil || v.Len() != tc.n) {
				t.Fatalf("%d items, %v", v.Len(), err)
			}
			if !tc.fits && !errors.Is(err, ErrWireLimit) {
				t.Fatalf("error %v, want ErrWireLimit", err)
			}
		})
	}
}
