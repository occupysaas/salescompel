package openapi

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// jsonOK decodes src as JSON and fails the test on any error.
func jsonOK(t *testing.T, src string, lim Limits) *Node {
	t.Helper()
	n, err := decodeJSON([]byte(src), lim)
	if err != nil {
		t.Fatalf("decodeJSON: unexpected error %v", err)
	}
	if n == nil {
		t.Fatal("decodeJSON: nil node without an error")
	}
	return n
}

// wantJSONError checks that decodeJSON refuses src with exactly code at
// pointer.
func wantJSONError(t *testing.T, src string, lim Limits, code Code, pointer string) {
	t.Helper()
	n, err := decodeJSON([]byte(src), lim)
	if n != nil && err != nil {
		t.Error("decodeJSON: returned a node together with an error")
	}
	e := asError(t, err)
	if e.Code != code || e.Pointer != pointer {
		t.Errorf("got %q at %q, want %q at %q", e.Code, e.Pointer, code, pointer)
	}
}

// nestedJSONMaps is n maps, each the value of key "a" in the one before.
func nestedJSONMaps(n int) string {
	return strings.Repeat(`{"a":`, n) + "1" + strings.Repeat("}", n)
}

func TestJSONDepthLimit(t *testing.T) {
	t.Parallel()
	lim := DefaultLimits()
	cases := []struct {
		name    string
		build   func(int) string
		step    string
		leafKey string
	}{
		{"maps", nestedJSONMaps, "/a", "a"},
		// nestedArrays writes "[[1]]\n", which is JSON as well.
		{"arrays", nestedArrays, "/0", "0"},
	}
	for _, tc := range cases {
		t.Run(tc.name+" 64 accepted", func(t *testing.T) {
			t.Parallel()
			root := jsonOK(t, tc.build(64), lim)
			path := make([]string, 64)
			for i := range path {
				path[i] = tc.leafKey
			}
			wantScalar(t, child(t, root, path...), KindNumber, "1", 1)
		})
		t.Run(tc.name+" 65 refused", func(t *testing.T) {
			t.Parallel()
			// The 65th container is the 64th step below the root.
			wantJSONError(t, tc.build(65), lim, CodeDepth, strings.Repeat(tc.step, 64))
		})
	}

	t.Run("deep unclosed input stops at the limit", func(t *testing.T) {
		t.Parallel()
		// The depth is refused before the reader reaches the missing ends.
		wantJSONError(t, strings.Repeat("[", 100_000), lim, CodeDepth, strings.Repeat("/0", 64))
	})

	t.Run("lowered depth", func(t *testing.T) {
		t.Parallel()
		lim := limits(2, 1_000_000)
		jsonOK(t, `{"a":[1,2]}`, lim)
		wantJSONError(t, `{"a":[1,{"b":2}]}`, lim, CodeDepth, "/a/1")
	})

	t.Run("scalars add no depth", func(t *testing.T) {
		t.Parallel()
		root := jsonOK(t, `"plain"`, limits(0, 1))
		wantScalar(t, root, KindString, "plain", 1)
	})
}

func TestJSONDuplicateKey(t *testing.T) {
	t.Parallel()
	refused := []struct{ name, src, pointer string }{
		{"plain", `{"a":1,"a":2}`, "/a"},
		{"escaped the second time", `{"a":1,"\u0061":2}`, "/a"},
		{"escaped the first time", `{"\u0061":1,"a":2}`, "/a"},
		{"escaped key", `{"a/b~c":1,"a/b~c":2}`, "/a~1b~0c"},
		{"nested", `{"x":{"y":{"k":1,"k":2}}}`, "/x/y/k"},
		{"in an array", `[{"k":1,"k":2}]`, "/0/k"},
		{"after a container value", `{"k":{"z":[1]},"k":2}`, "/k"},
	}
	for _, tc := range refused {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			wantJSONError(t, tc.src, DefaultLimits(), CodeDuplicateKey, tc.pointer)
		})
	}

	t.Run("same key in two maps", func(t *testing.T) {
		t.Parallel()
		root := jsonOK(t, "{\"a\":{\"k\":1},\n\"b\":{\"k\":2}}", DefaultLimits())
		wantScalar(t, child(t, root, "a", "k"), KindNumber, "1", 1)
		wantScalar(t, child(t, root, "b", "k"), KindNumber, "2", 2)
	})

	t.Run("keys differing in case", func(t *testing.T) {
		t.Parallel()
		root := jsonOK(t, `{"a":1,"A":2}`, DefaultLimits())
		if !slices.Equal(root.Keys, []string{"a", "A"}) {
			t.Errorf("keys %q, want [a A]", root.Keys)
		}
	})
}

func TestJSONKeyOrder(t *testing.T) {
	t.Parallel()
	const src = `{
  "z": 1,
  "a": 2.0,
  "10": "x",
  "2": [true, false, null],
  "nums": [1.0, -0, 1E5, 12345678901234567890123],
  "k\u00e9y": "a\nb\u0021",
  "paths": {"/pets": {"get": {"parameters": [{"name": "limit"}, {"name": "offset"}]}}},
  "empty": {}
}`
	root := jsonOK(t, src, DefaultLimits())
	checkTree(t, root, "")
	if root.Kind != KindMap || root.Line != 1 {
		t.Fatalf("root: %s at line %d, want map at line 1", root.Kind, root.Line)
	}
	if want := []string{"z", "a", "10", "2", "nums", "kéy", "paths", "empty"}; !slices.Equal(root.Keys, want) {
		t.Errorf("root keys %q, want %q", root.Keys, want)
	}

	wantScalar(t, child(t, root, "z"), KindNumber, "1", 2)
	wantScalar(t, child(t, root, "a"), KindNumber, "2.0", 3)
	wantScalar(t, child(t, root, "10"), KindString, "x", 4)

	list := child(t, root, "2")
	if list.Kind != KindArray || len(list.Items) != 3 || list.Line != 5 {
		t.Fatalf("/2: %s with %d items at line %d, want array of 3 at line 5", list.Kind, len(list.Items), list.Line)
	}
	wantScalar(t, list.Items[0], KindBool, "true", 5)
	wantScalar(t, list.Items[1], KindBool, "false", 5)
	wantScalar(t, list.Items[2], KindNull, "", 5)

	nums := child(t, root, "nums")
	if nums.Kind != KindArray || len(nums.Items) != 4 {
		t.Fatalf("/nums: %s with %d items, want array of 4", nums.Kind, len(nums.Items))
	}
	for i, want := range []string{"1.0", "-0", "1E5", "12345678901234567890123"} {
		wantScalar(t, nums.Items[i], KindNumber, want, 6)
	}

	wantScalar(t, child(t, root, "kéy"), KindString, "a\nb!", 7)

	params := child(t, root, "paths", "/pets", "get", "parameters")
	if params.Kind != KindArray || len(params.Items) != 2 {
		t.Fatalf("parameters: %s with %d items, want array of 2", params.Kind, len(params.Items))
	}
	name := child(t, params, "1", "name")
	wantScalar(t, name, KindString, "offset", 8)
	if name.Pointer() != "/paths/~1pets/get/parameters/1/name" {
		t.Errorf("name Pointer %q", name.Pointer())
	}

	empty := child(t, root, "empty")
	if empty.Kind != KindMap || len(empty.Keys) != 0 || len(empty.Values) != 0 || empty.Line != 9 {
		t.Errorf("/empty: %s with %d keys at line %d, want empty map at line 9", empty.Kind, len(empty.Keys), empty.Line)
	}
}

func TestJSONSyntax(t *testing.T) {
	t.Parallel()
	const marker = "SECRETMARKER"
	cases := []string{
		"",
		"  ",
		"\n",
		"{",
		"[",
		"{} {}",
		"{}x",
		"[1] [2]",
		`{"a" 1}`,
		`[1,]`,
		`{"a":1,}`,
		`{"a":1}}`,
		`{'a':1}`,
		`{a:1}`,
		`{"a":tru}`,
		`{"a":NaN}`,
		`{"a":01}`,
		`{"a":"\x"}`,
		"{\"a\":\"\x01\"}",
		`{"a":"` + marker + `" x}`,
		`{"a":` + marker + `}`,
		`{"a":"x"} ` + marker,
		`[` + marker + `]`,
		`{"a":"` + marker,
	}
	for i, src := range cases {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			t.Parallel()
			_, err := decodeJSON([]byte(src), DefaultLimits())
			if err != nil && strings.Contains(err.Error(), marker) {
				t.Errorf("error quotes the document: %q", err.Error())
			}
			wantJSONError(t, src, DefaultLimits(), CodeSyntax, "")
		})
	}

	accepted := []struct {
		name, src string
		kind      Kind
	}{
		{"whitespace after the root", "{}\n\t \r\n", KindMap},
		{"empty array", "[]", KindArray},
		{"string root", `"x"`, KindString},
		{"number root", "1", KindNumber},
	}
	for _, tc := range accepted {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if root := jsonOK(t, tc.src, DefaultLimits()); root.Kind != tc.kind {
				t.Errorf("root %s, want %s", root.Kind, tc.kind)
			}
		})
	}
}

func TestJSONNodeBudget(t *testing.T) {
	t.Parallel()
	// Counting in document order, a node before its children and a key just
	// before its value: the root 1, key a 2, /a 3, /a/0 4, /a/1 5, key b 6,
	// /b 7, key c 8, /b/c 9. A key's pointer is that of its value.
	const src = `{"a":[1,2],"b":{"c":"x"}}`

	t.Run("at the budget", func(t *testing.T) {
		t.Parallel()
		root := jsonOK(t, src, limits(64, 9))
		checkTree(t, root, "")
		if got := countTree(root); got != 9 {
			t.Errorf("tree holds %d nodes and keys, want 9", got)
		}
	})

	for _, tc := range []struct {
		nodes   int
		pointer string
	}{
		{8, "/b/c"},
		{7, "/b/c"},
		{6, "/b"},
		{5, "/b"},
		{4, "/a/1"},
		{3, "/a/0"},
		{2, "/a"},
		{1, "/a"},
		{0, ""},
	} {
		t.Run(fmt.Sprint(tc.nodes), func(t *testing.T) {
			t.Parallel()
			wantJSONError(t, src, limits(64, tc.nodes), CodeNodes, tc.pointer)
		})
	}
}
