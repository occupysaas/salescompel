package value

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

var nodeType = Type{Kind: KApex, Object: "Node"}

var nodeClass = &ApexClass{Name: "Node", Fields: []ApexField{
	{Name: "name", Wire: "name", Type: Type{Kind: KString}},
	{Name: "next", Wire: "next", Type: nodeType},
	{Name: "kids", Wire: "kids", Type: Type{Kind: KApex, Object: "Node", Collection: true}},
}}

func nodeLookup(name string) (*ApexClass, bool) { return nodeClass, name == "Node" }

// nodeChain returns a Node whose next fields nest depth levels in all.
func nodeChain(t *testing.T, depth int) Value {
	t.Helper()
	v, err := NewApex(nodeClass)
	if err != nil {
		t.Fatal(err)
	}
	for range depth - 1 {
		outer, _ := NewApex(nodeClass)
		if v, err = outer.WithMember("next", v); err != nil {
			t.Fatal(err)
		}
	}
	return v
}

// A self-referencing class can't build a value deeper than MaxApexDepth on
// any path: setting a field, reading the wire and decoding saved state.
func TestApexDepthLimit(t *testing.T) {
	t.Parallel()
	deepest := nodeChain(t, MaxApexDepth)
	outer, _ := NewApex(nodeClass)
	t.Run("field", func(t *testing.T) {
		t.Parallel()
		if _, err := outer.WithMember("next", deepest); err == nil {
			t.Fatal("a value one level too deep was built")
		}
		// Replacing the deep field with a shallow one is fine again.
		if _, err := nodeChain(t, 2).WithMember("next", outer); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("collection field", func(t *testing.T) {
		t.Parallel()
		kids := List(nodeType, []Value{outer, deepest})
		if _, err := outer.WithMember("kids", kids); err == nil {
			t.Fatal("a value one level too deep was built through a list")
		}
	})
	t.Run("wire", func(t *testing.T) {
		t.Parallel()
		doc := func(depth int) string {
			return strings.Repeat(`{"next":`, depth-1) + `{}` + strings.Repeat(`}`, depth-1)
		}
		if _, err := FromWire(nodeType, nodeLookup, json.RawMessage(doc(MaxApexDepth))); err != nil {
			t.Fatal(err)
		}
		_, err := FromWire(nodeType, nodeLookup, json.RawMessage(doc(MaxApexDepth+1)))
		// A WireError, so a callout faults with CALLOUT_INVALID_RESPONSE.
		var wire *WireError
		if !errors.As(err, &wire) || !strings.Contains(err.Error(), "nested over 64 levels") {
			t.Fatalf("a wire value one level too deep: %v", err)
		}
	})
	t.Run("decode", func(t *testing.T) {
		t.Parallel()
		raw, err := deepest.Encode()
		if err != nil {
			t.Fatal(err)
		}
		if _, err := Decode(raw); err != nil {
			t.Fatal(err)
		}
		head, _, _ := strings.Cut(string(raw), `"Data":`)
		wrapped := head + `"Data":[{"Name":"next","Wire":"next","Value":` + string(raw) + `}]}`
		if _, err := Decode([]byte(wrapped)); err == nil {
			t.Fatal("a stored value one level too deep was decoded")
		}
	})
}
