package openapi

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestYAMLAliasBomb(t *testing.T) {
	t.Parallel()

	t.Run("billion laughs", func(t *testing.T) {
		t.Parallel()
		// Counting in document order, a node before its children and a key
		// before its value: the root is 1, lol0 ends at 3, lol1 at 15, lol2 at
		// 127, lol3 at 1239; lol4's list is 1241 and each of its items (a copy
		// of lol3) is 1111 nodes. Item 7 starts at 9019, its item 8 at 9908,
		// that one's item 8 at 9997, whose strings are 9998 to 10007: the
		// 10001st node is /lol4/7/8/8/3.
		lim := limits(64, 10_000)
		wantError(t, lolDocument(9), lim, CodeNodes, "/lol4/7/8/8/3")
	})

	// The anchored map is 5 nodes (the map, two keys, two values). The root
	// is 1, base is its key and the map (6), and each of one, two and three
	// is a key and a copy of 5 (18): 25 in all. The 25th is /three/y.
	const modest = "base: &b\n  x: 1\n  y: two\none: *b\ntwo: *b\nthree: *b\n"

	t.Run("modest alias use", func(t *testing.T) {
		t.Parallel()
		root := decodeOK(t, modest, limits(64, 25))
		checkTree(t, root, "")
		if got := countTree(root); got != 25 {
			t.Errorf("tree holds %d nodes and keys, want 25", got)
		}
		if want := []string{"base", "one", "two", "three"}; !slices.Equal(root.Keys, want) {
			t.Fatalf("keys %q, want %q", root.Keys, want)
		}
		seen := map[*Node]bool{}
		for _, name := range root.Keys {
			m := child(t, root, name)
			if m.Kind != KindMap || !slices.Equal(m.Keys, []string{"x", "y"}) {
				t.Fatalf("/%s: %s with keys %q, want map with keys [x y]", name, m.Kind, m.Keys)
			}
			wantScalar(t, m.Values[0], KindNumber, "1", 2)
			wantScalar(t, m.Values[1], KindString, "two", 3)
			for _, n := range []*Node{m, m.Values[0], m.Values[1]} {
				if seen[n] {
					t.Errorf("%q shares a node with another copy", n.Pointer())
				}
				seen[n] = true
			}
		}
	})

	t.Run("modest alias use one node over", func(t *testing.T) {
		t.Parallel()
		wantError(t, modest, limits(64, 24), CodeNodes, "/three/y")
	})

	for _, src := range []string{
		"a: &x [*x]\n",
		"a: &x {b: *x}\n",
		"a: &x [*x, *x, *x]\n",
	} {
		t.Run("self reference "+strings.TrimSpace(src), func(t *testing.T) {
			t.Parallel()
			err := decodeWithin(t, src, DefaultLimits())
			var e *Error
			if !errors.As(err, &e) {
				t.Fatalf("got %v, want *Error with depth or nodes", err)
			}
			if e.Code != CodeDepth && e.Code != CodeNodes {
				t.Errorf("got %q, want depth or nodes", e.Code)
			}
		})
	}
}

func TestYAMLDuplicateKey(t *testing.T) {
	t.Parallel()
	refused := []struct{ name, src, pointer string }{
		{"plain", "a: 1\na: 2\n", "/a"},
		{"number and quoted", "200: x\n\"200\": y\n", "/200"},
		{"bool and quoted", "true: x\n\"true\": y\n", "/true"},
		{"escaped key", "\"a/b~c\": 1\n\"a/b~c\": 2\n", "/a~1b~0c"},
		{"nested", "x:\n  y:\n    k: 1\n    k: 2\n", "/x/y/k"},
		{"in an array", "- k: 1\n  k: 2\n", "/0/k"},
		{"alias key", "a: &k a\n*k : 2\n", "/a"},
	}
	for _, tc := range refused {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			wantError(t, tc.src, DefaultLimits(), CodeDuplicateKey, tc.pointer)
		})
	}

	t.Run("same key in two maps", func(t *testing.T) {
		t.Parallel()
		root := decodeOK(t, "a: {k: 1}\nb:\n  k: 2\n", DefaultLimits())
		wantScalar(t, child(t, root, "a", "k"), KindNumber, "1", 1)
		wantScalar(t, child(t, root, "b", "k"), KindNumber, "2", 3)
	})

	t.Run("alias key to a scalar", func(t *testing.T) {
		t.Parallel()
		root := decodeOK(t, "a: &k name\n*k : 2\n", DefaultLimits())
		if !slices.Equal(root.Keys, []string{"a", "name"}) {
			t.Errorf("keys %q, want [a name]", root.Keys)
		}
	})
}

// nestedMaps is n maps, each the value of key "a" in the one before.
func nestedMaps(n int) string {
	var b strings.Builder
	for i := 0; i < n-1; i++ {
		b.WriteString(strings.Repeat("  ", i) + "a:\n")
	}
	b.WriteString(strings.Repeat("  ", n-1) + "a: 1\n")
	return b.String()
}

// nestedArrays is n flow arrays, each the only item of the one before.
func nestedArrays(n int) string {
	return strings.Repeat("[", n) + "1" + strings.Repeat("]", n) + "\n"
}

func TestYAMLDepthLimit(t *testing.T) {
	t.Parallel()
	lim := limits(64, 1_000_000)
	cases := []struct {
		name    string
		build   func(int) string
		step    string
		leafKey string
	}{
		{"maps", nestedMaps, "/a", "a"},
		{"arrays", nestedArrays, "/0", "0"},
	}
	for _, tc := range cases {
		t.Run(tc.name+" 64 accepted", func(t *testing.T) {
			t.Parallel()
			root := decodeOK(t, tc.build(64), lim)
			path := make([]string, 64)
			for i := range path {
				path[i] = tc.leafKey
			}
			wantScalar(t, child(t, root, path...), KindNumber, "1", 0)
		})
		t.Run(tc.name+" 65 refused", func(t *testing.T) {
			t.Parallel()
			// The 65th container is the 64th step below the root.
			wantError(t, tc.build(65), lim, CodeDepth, strings.Repeat(tc.step, 64))
		})
	}

	t.Run("lowered depth", func(t *testing.T) {
		t.Parallel()
		lim := limits(2, 1_000_000)
		decodeOK(t, "a: [1, 2]\n", lim)
		wantError(t, "a: [1, {b: 2}]\n", lim, CodeDepth, "/a/1")
	})

	t.Run("scalars add no depth", func(t *testing.T) {
		t.Parallel()
		root := decodeOK(t, "plain\n", limits(0, 1))
		wantScalar(t, root, KindString, "plain", 1)
	})
}

func TestYAMLKeyOrder(t *testing.T) {
	t.Parallel()
	const src = `z: 1
a: 2
m: 3
10: 4
2: 5
paths:
  /pets:
    get:
      parameters:
        - name: limit
          in: query
        - name: offset
          in: query
      responses:
        "500": x
        "200": y
        default: z
list: [c, b, a]
`
	root := decodeOK(t, src, DefaultLimits())
	checkTree(t, root, "")
	if want := []string{"z", "a", "m", "10", "2", "paths", "list"}; !slices.Equal(root.Keys, want) {
		t.Errorf("root keys %q, want %q", root.Keys, want)
	}
	get := child(t, root, "paths", "/pets", "get")
	if want := []string{"parameters", "responses"}; !slices.Equal(get.Keys, want) {
		t.Errorf("get keys %q, want %q", get.Keys, want)
	}
	responses := child(t, get, "responses")
	if want := []string{"500", "200", "default"}; !slices.Equal(responses.Keys, want) {
		t.Errorf("responses keys %q, want %q", responses.Keys, want)
	}
	list := child(t, root, "list")
	if list.Kind != KindArray || len(list.Items) != 3 {
		t.Fatalf("/list: %s with %d items, want array of 3", list.Kind, len(list.Items))
	}
	for i, want := range []string{"c", "b", "a"} {
		wantScalar(t, list.Items[i], KindString, want, 18)
	}

	wantScalar(t, child(t, root, "z"), KindNumber, "1", 1)
	wantScalar(t, child(t, root, "10"), KindNumber, "4", 4)
	wantScalar(t, child(t, root, "2"), KindNumber, "5", 5)
	wantScalar(t, child(t, responses, "default"), KindString, "z", 17)

	param := child(t, get, "parameters", "0")
	if param.Pointer() != "/paths/~1pets/get/parameters/0" {
		t.Errorf("parameter Pointer %q", param.Pointer())
	}
	if param.Kind != KindMap || param.Line != 10 {
		t.Errorf("parameter: %s at line %d, want map at line 10", param.Kind, param.Line)
	}
	name := child(t, get, "parameters", "1", "name")
	wantScalar(t, name, KindString, "offset", 12)
	if name.Pointer() != "/paths/~1pets/get/parameters/1/name" {
		t.Errorf("name Pointer %q", name.Pointer())
	}
	if root.Line != 1 {
		t.Errorf("root Line %d, want 1", root.Line)
	}
}

func TestYAMLSyntax(t *testing.T) {
	t.Parallel()
	const marker = "SECRETMARKER"
	cases := []struct{ name, src, pointer string }{
		{"unclosed flow", marker + ": [1, 2\n", ""},
		{"bad indentation", "a: 1\n b: " + marker + "\n", ""},
		{"empty", "", ""},
		{"blank lines", "\n\n", ""},
		{"two documents", "a: " + marker + "\n---\nb: 2\n", ""},
		{"two explicit documents", "--- " + marker + "\n--- b\n", ""},
		{"undefined alias", "a: *" + marker + "\n", ""},
		{"array key", "? [" + marker + ", b]\n: 1\n", ""},
		{"map key nested", "x:\n  ? {a: " + marker + "}\n  : 2\n", "/x"},
		{"alias key to a map", "a: &m {x: " + marker + "}\n*m : 2\n", ""},
		{"infinity", "v: 999\nw: .inf\n", "/w"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, err := decodeYAML([]byte(tc.src), DefaultLimits())
			if err != nil && strings.Contains(err.Error(), marker) {
				t.Errorf("error quotes the document: %q", err.Error())
			}
			wantError(t, tc.src, DefaultLimits(), CodeSyntax, tc.pointer)
		})
	}
}

func TestNodeTypes(t *testing.T) {
	t.Parallel()
	if got, want := DefaultLimits(), (Limits{JSONChars: 10_000_000, YAMLChars: 3_000_000, Depth: 64, Nodes: 1_000_000}); got != want {
		t.Errorf("DefaultLimits() = %+v, want %+v", got, want)
	}
	for k, want := range map[Kind]string{
		KindNull: "null", KindBool: "bool", KindNumber: "number",
		KindString: "string", KindArray: "array", KindMap: "map",
	} {
		if got := k.String(); got != want {
			t.Errorf("Kind(%d).String() = %q, want %q", k, got, want)
		}
	}
	if got := (&Error{Code: CodeSyntax}).Error(); got != "openapi: syntax" {
		t.Errorf("root error %q", got)
	}
	if got := (&Error{Code: CodeDepth, Pointer: "/a~1b"}).Error(); got != "openapi: depth at /a~1b" {
		t.Errorf("error with pointer %q", got)
	}
}
