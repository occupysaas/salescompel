package openapi

import (
	"errors"
	"strings"
	"testing"
)

// TestTreeDecodeJSON checks that DecodeJSON keeps document order, checks no
// version or reference, and refuses what decodeJSON refuses.
func TestTreeDecodeJSON(t *testing.T) {
	t.Parallel()
	src := `{"z":1,"a":{"$ref":"#/missing"},"m":[true,null,"s"]}`
	root, err := DecodeJSON([]byte(src), DefaultLimits())
	if err != nil {
		t.Fatalf("DecodeJSON: %v", err)
	}
	if root.Kind != KindMap || strings.Join(root.Keys, ",") != "z,a,m" {
		t.Fatalf("root %v keys %q, want a map z,a,m", root.Kind, root.Keys)
	}
	if got := root.Values[2].Items[2].Pointer(); got != "/m/2" {
		t.Errorf("pointer %q, want /m/2", got)
	}
	for _, c := range []struct {
		src  string
		lim  Limits
		code Code
	}{
		{`{"a":1,"a":2}`, DefaultLimits(), CodeDuplicateKey},
		{`{"a":`, DefaultLimits(), CodeSyntax},
		{`{} {}`, DefaultLimits(), CodeSyntax},
		{`{"a":{"b":{}}}`, Limits{JSONChars: 100, YAMLChars: 100, Depth: 2, Nodes: 100}, CodeDepth},
	} {
		_, err := DecodeJSON([]byte(c.src), c.lim)
		var e *Error
		if !errors.As(err, &e) || e.Code != c.code {
			t.Errorf("DecodeJSON(%q) = %v, want code %s", c.src, err, c.code)
		}
	}
}

// TestTreeLookup checks Lookup on maps, other kinds and nil.
func TestTreeLookup(t *testing.T) {
	t.Parallel()
	root, err := DecodeJSON([]byte(`{"a":"x","b":[1]}`), DefaultLimits())
	if err != nil {
		t.Fatalf("DecodeJSON: %v", err)
	}
	if v := Lookup(root, "a"); v == nil || v.Text != "x" {
		t.Errorf("Lookup a = %+v, want x", v)
	}
	for _, c := range []struct {
		name string
		m    *Node
		key  string
	}{
		{"missing key", root, "c"},
		{"array", Lookup(root, "b"), "0"},
		{"string", Lookup(root, "a"), "a"},
		{"nil", nil, "a"},
	} {
		if v := Lookup(c.m, c.key); v != nil {
			t.Errorf("%s: Lookup = %+v, want nil", c.name, v)
		}
	}
}

// TestTreeResolve checks Resolve and a Resolver: local pointers with escapes,
// percent-encoding and array indexes; nil for a missing target, a bad index
// and a reference that is not local.
func TestTreeResolve(t *testing.T) {
	t.Parallel()
	src := `{"components":{"schemas":{"A":{"type":"string"},"a/b":{"type":"integer"},"t~n":{"type":"boolean"},"c d":{"type":"number"}}},"l":["x","y"]}`
	root, err := DecodeJSON([]byte(src), DefaultLimits())
	if err != nil {
		t.Fatalf("DecodeJSON: %v", err)
	}
	r := NewResolver(root)
	for _, c := range []struct{ ref, want string }{
		{"#/components/schemas/A", "/components/schemas/A"},
		{"#/components/schemas/a~1b", "/components/schemas/a~1b"},
		{"#/components/schemas/t~0n", "/components/schemas/t~0n"},
		{"#/components/schemas/c%20d", "/components/schemas/c d"},
		{"#/l/1", "/l/1"},
		{"#", ""},
	} {
		for _, got := range []*Node{r.Resolve(c.ref), Resolve(root, c.ref)} {
			if got == nil || got.Pointer() != c.want {
				t.Errorf("Resolve(%q) = %v, want the node at %q", c.ref, got, c.want)
			}
		}
	}
	for _, ref := range []string{
		"#/components/schemas/B", "#/l/2", "#/l/01", "#/l/-1", "other.yaml#/A",
		"https://example.invalid/x#/A", "#components", "#/components/schemas/%zz",
	} {
		if got := r.Resolve(ref); got != nil {
			t.Errorf("Resolve(%q) = %v, want nil", ref, got)
		}
		if got := Resolve(root, ref); got != nil {
			t.Errorf("Resolve(root, %q) = %v, want nil", ref, got)
		}
	}
}

// TestTreeClipPointer checks that ClipPointer keeps a pointer of up to 1024
// bytes and cuts a longer one at a character boundary.
func TestTreeClipPointer(t *testing.T) {
	t.Parallel()
	short := "/" + strings.Repeat("a", 1023)
	if got := ClipPointer(short); got != short {
		t.Errorf("a 1024-byte pointer was changed")
	}
	long := "/" + strings.Repeat("a", 1024)
	if got := ClipPointer(long); got != long[:1024]+"…" {
		t.Errorf("a 1025-byte pointer: got %d bytes", len(got))
	}
	// "é" is two bytes; one starts at byte 1023, so the cut falls before it.
	multi := "/" + strings.Repeat("a", 1022) + strings.Repeat("é", 4)
	if got, want := ClipPointer(multi), multi[:1023]+"…"; got != want {
		t.Errorf("a multi-byte pointer: got %q, want %q", got[1000:], want[1000:])
	}
}
