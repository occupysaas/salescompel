package openapi

import (
	"testing"
)

// parse decodes a YAML test document with the default limits.
func parse(t *testing.T, src string) *Node {
	t.Helper()
	return decodeOK(t, src, DefaultLimits())
}

// refsOK checks that checkRefs accepts src.
func refsOK(t *testing.T, src string) {
	t.Helper()
	if err := checkRefs(parse(t, src)); err != nil {
		t.Errorf("checkRefs: unexpected error %v", err)
	}
}

// wantRefError checks that checkRefs refuses src with exactly code at pointer.
func wantRefError(t *testing.T, src string, code Code, pointer string) {
	t.Helper()
	e := asError(t, checkRefs(parse(t, src)))
	if e.Code != code || e.Pointer != pointer {
		t.Errorf("got %q at %q, want %q at %q", e.Code, e.Pointer, code, pointer)
	}
}

// refCase is a document and what checkRefs makes of it: accepted when code
// is "", else refused with code at pointer.
type refCase struct {
	name, src string
	code      Code
	pointer   string
}

func runRefCases(t *testing.T, cases []refCase) {
	t.Helper()
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if tc.code == "" {
				refsOK(t, tc.src)
				return
			}
			wantRefError(t, tc.src, tc.code, tc.pointer)
		})
	}
}

// The schema of a response of /a and of /b, each with a property that refers
// to the other's schema: a loop through no named schema.
const pathsCycle = `openapi: 3.0.3
paths:
  /a:
    get:
      responses:
        "200":
          description: ok
          content:
            application/json:
              schema:
                type: object
                properties:
                  next:
                    $ref: '#/paths/~1b/get/responses/200/content/application~1json/schema'
  /b:
    get:
      responses:
        "200":
          description: ok
          content:
            application/json:
              schema:
                type: object
                properties:
                  next:
                    $ref: '#/paths/~1a/get/responses/200/content/application~1json/schema'
`

func TestRefCycles(t *testing.T) {
	t.Parallel()
	runRefCases(t, []refCase{
		{"self-recursive named schema", `openapi: 3.0.3
components:
  schemas:
    Node:
      type: object
      properties:
        next:
          $ref: '#/components/schemas/Node'
`, "", ""},
		{"self-recursive definition in 2.0", `swagger: '2.0'
definitions:
  Node:
    type: object
    properties:
      children:
        type: array
        items:
          $ref: '#/definitions/Node'
`, "", ""},
		{"mutual recursion of named schemas", `components:
  schemas:
    A:
      properties:
        b: {$ref: '#/components/schemas/B'}
    B:
      properties:
        a: {$ref: '#/components/schemas/A'}
`, "", ""},
		{"loop through a named and a non-named schema", `paths:
  /x:
    schema:
      properties:
        a: {$ref: '#/components/schemas/A'}
components:
  schemas:
    A:
      properties:
        b: {$ref: '#/paths/~1x/schema'}
`, "", ""},
		// A is only a reference to B, but B is a schema that refers to A.
		{"alias into a recursive named schema", `components:
  schemas:
    A: {$ref: '#/components/schemas/B'}
    B:
      properties:
        a: {$ref: '#/components/schemas/A'}
`, "", ""},
		{"chains without a loop", `paths:
  /x:
    schema: {$ref: '#/components/schemas/A'}
components:
  schemas:
    A: {$ref: '#/components/schemas/B'}
    B: {$ref: '#/components/schemas/C'}
    C: {type: string}
x: {$ref: '#/y'}
y: {$ref: '#/z'}
z: {type: string}
`, "", ""},
		{"array item target", `x:
  items:
    - type: string
    - type: integer
y: {$ref: '#/x/items/1'}
`, "", ""},
		{"property refers to itself", `components:
  schemas:
    A:
      properties:
        x:
          $ref: '#/components/schemas/A/properties/x'
`, CodeRefCycle, "/components/schemas/A/properties/x/$ref"},
		{"non-named schema refers to itself", `x:
  - properties:
      a: {$ref: '#/x/0'}
`, CodeRefCycle, "/x/0/properties/a/$ref"},
		{"loop between two non-named schemas", pathsCycle, CodeRefCycle,
			"/paths/~1a/get/responses/200/content/application~1json/schema/properties/next/$ref"},
		// Both are named, but neither is ever a schema.
		{"alias loop of named schemas", `components:
  schemas:
    A: {$ref: '#/components/schemas/B'}
    B: {$ref: '#/components/schemas/A'}
`, CodeRefCycle, "/components/schemas/A/$ref"},
		{"named schema is a reference to itself", `components:
  schemas:
    A: {$ref: '#/components/schemas/A'}
`, CodeRefCycle, "/components/schemas/A/$ref"},
		// /a only leads into the loop of /b and /c; the first reference of
		// the loop is named.
		{"reference into a loop", `a: {$ref: '#/b'}
b: {$ref: '#/c'}
c: {$ref: '#/b'}
`, CodeRefCycle, "/b/$ref"},
		// The whole root is the target: every reference lies inside it.
		{"reference to the root", "x: {$ref: '#'}\n", CodeRefCycle, "/x/$ref"},
		// /q/properties/z leads out of the loop of /q and /r and comes first
		// in document order; the error names a reference of the loop.
		{"reference out of a loop comes first", `q:
  properties:
    z: {$ref: '#/d'}
    w: {$ref: '#/r'}
r:
  properties:
    w: {$ref: '#/q'}
d: {type: string}
`, CodeRefCycle, "/q/properties/w/$ref"},
		// Within one map, document order puts an earlier entry's reference
		// before the map's own "$ref".
		{"document order inside one map", `a:
  x: {$ref: '#/a/x'}
  $ref: '#/a'
`, CodeRefCycle, "/a/x/$ref"},
	})
}

func TestRefErrorOrder(t *testing.T) {
	t.Parallel()
	runRefCases(t, []refCase{
		// Every reference is resolved before loops are looked for.
		{"external reference after a loop", `a: {$ref: '#/a'}
b: {$ref: 'other.yaml#/X'}
`, CodeExternalRef, "/b/$ref"},
		{"missing reference after a loop", `a: {$ref: '#/a'}
b: {$ref: '#/nope'}
`, CodeRefMissing, "/b/$ref"},
		{"missing before external", `a: {$ref: '#/nope'}
b: {$ref: 'other.yaml'}
`, CodeRefMissing, "/a/$ref"},
		{"external before missing", `a: {$ref: 'other.yaml'}
b: {$ref: '#/nope'}
`, CodeExternalRef, "/a/$ref"},
		{"nested reference before a later sibling", `a:
  b:
    c: {$ref: '#/nope'}
d: {$ref: 'other.yaml'}
`, CodeRefMissing, "/a/b/c/$ref"},
	})
}

// refDoc is a document with a few targets and a reference r to target.
func refDoc(target string) string {
	return `components:
  schemas:
    Node: {type: string}
    My Type: {type: string}
paths:
  /pets: {}
a~b: {type: string}
x: [a, b]
r: {$ref: '` + target + `'}
`
}

func TestExternalRefRefused(t *testing.T) {
	t.Parallel()
	var cases []refCase
	for _, target := range []string{
		"other.yaml#/X",
		"other.yaml",
		"https://example.com/s.json#/a",
		"//example.com/s.json#/a",
		"",
		"a#/b",
		"/components/schemas/Node",
		" #/x",
		// A plain-name fragment is not a JSON pointer.
		"#components",
		"#/a%zz",
		"#/a%",
	} {
		cases = append(cases, refCase{"refused " + target, refDoc(target), CodeExternalRef, "/r/$ref"})
	}
	for _, target := range []string{
		"#/components/schemas/My%20Type",
		"#/paths/~1pets",
		"#/paths/%7E1pets",
		"#/a~0b",
		"#/components/schemas/Node",
	} {
		cases = append(cases, refCase{"resolved " + target, refDoc(target), "", ""})
	}
	cases = append(cases,
		// Fail closed: a reference counts wherever it is.
		refCase{"inside an example", `components:
  schemas:
    A:
      type: object
      example:
        $ref: 'https://example.com/x'
`, CodeExternalRef, "/components/schemas/A/example/$ref"},
		refCase{"in an array item", "x:\n  - $ref: 'other.yaml#/X'\n", CodeExternalRef, "/x/0/$ref"},
	)
	runRefCases(t, cases)
}

func TestRefMissing(t *testing.T) {
	t.Parallel()
	var cases []refCase
	for _, target := range []string{
		"#/components/schemas/Nope",
		"#/components/schemas/node",
		"#/x/2",
		"#/x/5",
		"#/x/01",
		"#/x/-",
		"#/x/-1",
		"#/x/+1",
		"#/x/0/y",
		"#/",
		"#/components/schemas/Node/type/z",
	} {
		cases = append(cases, refCase{"missing " + target, refDoc(target), CodeRefMissing, "/r/$ref"})
	}
	for _, target := range []string{"#/x/0", "#/x/1", "#/x", "#/components/schemas"} {
		cases = append(cases, refCase{"found " + target, refDoc(target), "", ""})
	}
	cases = append(cases,
		refCase{"empty key", "\"\": {type: string}\nr: {$ref: '#/'}\n", "", ""},
		refCase{"inside an example", `components:
  schemas:
    A:
      example:
        $ref: '#/nope'
`, CodeRefMissing, "/components/schemas/A/example/$ref"},
	)
	runRefCases(t, cases)
}

func TestRefNotString(t *testing.T) {
	t.Parallel()
	// A "$ref" entry whose value is not a string is not a reference.
	refsOK(t, `components:
  schemas:
    A:
      type: object
      properties:
        $ref:
          type: string
    B:
      $ref: 5
    C:
      $ref: [a]
    D:
      $ref: ~
    E:
      $ref: true
`)
}
