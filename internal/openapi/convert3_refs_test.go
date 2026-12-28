package openapi

import (
	"strings"
	"testing"
)

// refPlaces adds, beside refComponents' targets, places a 3.x converter
// copies without walking them: an extension, an example and a schema's
// example, and a path item to refer to.
const refPlaces = refComponents + `  examples:
    E: {value: {type: string, format: binary}}
x-s: {type: string, format: binary, allOf: [{type: string}]}
x-pi: {get: {requestBody: {content: {application/octet-stream: {schema: {type: string}}}}}}
`

// TestConvert3RefTargets checks that a 3.x reference must name a place the
// converter walks as the kind the reference stands for: any other target is
// copied unchecked, so its reference is refused as ref-target and left out.
func TestConvert3RefTargets(t *testing.T) {
	t.Parallel()
	const x = "/components/schemas/X"
	rt := func(p string) []Blocker { return []Blocker{{Code: CodeRefTarget, Pointer: p}} }
	for _, c := range []converter{conv30, conv32} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			s := func(schema string) string {
				more := "    Y: {type: string}\n    X: " + schema + "\n    Z: {type: object, properties: {q: {type: array, items: {type: string}}}, example: {type: string}}\n"
				return c.doc("paths: {}\n" + strings.Replace(refPlaces, "    Y: {type: string}\n", more, 1))
			}
			op := func(method, spec string) string { return c.opDoc(refPlaces, method, spec) }
			runBlockers3(t, c, []blockerCase{
				{"schema to an extension", s(`{$ref: '#/x-s'}`), rt(x + "/$ref")},
				{"property to an example", s(`{type: object, properties: {p: {$ref: '#/components/examples/E/value'}}}`), rt(x + "/properties/p/$ref")},
				{"schema to a schema's example", s(`{$ref: '#/components/schemas/Z/example'}`), rt(x + "/$ref")},
				{"schema to the properties map", s(`{$ref: '#/components/schemas/Z/properties'}`), rt(x + "/$ref")},
				{"schema to a parameter", s(`{$ref: '#/components/parameters/P'}`), rt(x + "/$ref")},
				{"schema to an inline schema", op("get", `{responses: {"200": {description: ok, content: {application/json: {schema: {$ref: '#/paths/~1a/get/parameters/0/schema'}}}}}, parameters: [{name: p, in: query, schema: {type: string}}]}`),
					rt("/paths/~1a/get/responses/200/content/application~1json/schema/$ref")},
				{"parameter to a schema", op("get", `{parameters: [{$ref: '#/components/schemas/Y'}], `+okResponses+`}`), rt("/paths/~1a/get/parameters/0/$ref")},
				{"parameter below a parameter", op("get", `{parameters: [{$ref: '#/components/parameters/P/schema'}], `+okResponses+`}`), rt("/paths/~1a/get/parameters/0/$ref")},
				{"response to an extension", op("get", `{responses: {"200": {$ref: '#/x-s'}}}`), rt("/paths/~1a/get/responses/200/$ref")},
				{"request body to a response", op("post", `{requestBody: {$ref: '#/components/responses/R'}, `+okResponses+`}`), rt("/paths/~1a/post/requestBody/$ref")},
				{"header to a parameter", op("get", `{responses: {"200": {description: ok, headers: {X-A: {$ref: '#/components/parameters/P'}}}}}`),
					rt("/paths/~1a/get/responses/200/headers/X-A/$ref")},
				{"path item to an extension", c.doc(refPlaces + "paths:\n  /a: {$ref: '#/x-pi'}\n"), rt("/paths/~1a/$ref")},
				{"path item to an operation", c.doc(refPlaces + "paths:\n  /a: {$ref: '#/paths/~1b/get'}\n  /b: {get: {" + okResponses + "}}\n"), rt("/paths/~1a/$ref")},
			})
			// A schema inside not, allOf, anyOf or oneOf is refused with its
			// keyword and never walked, so a reference to it is refused too,
			// beside that keyword's own blocker.
			for _, in := range []string{"not", "allOf/0", "anyOf/0", "oneOf/0"} {
				t.Run("refused "+in, func(t *testing.T) {
					t.Parallel()
					keyword, _, list := strings.Cut(in, "/")
					inner := `{type: string}`
					if list {
						inner = `[{type: string}]`
					}
					src := s(`{type: object, properties: {a: {` + keyword + `: ` + inner + `}, b: {$ref: '#/components/schemas/X/properties/a/` + in + `'}}}`)
					r := c.run(t, src, DefaultLimits())
					for _, b := range r.blockers {
						if b.Code == CodeRefTarget && b.Pointer == x+"/properties/b/$ref" {
							return
						}
					}
					t.Errorf("no ref-target blocker at %s/properties/b/$ref: %+v", x, r.blockers)
				})
			}
			// Every walked target is kept: a schema, a part of one through
			// properties, items or additionalProperties, and a whole component
			// of the reference's kind.
			for name, src := range map[string]string{
				"schema": s(`{$ref: '#/components/schemas/Y'}`),
				"items":  s(`{$ref: '#/components/schemas/Z/properties/q/items'}`),
				"components": op("post", `{parameters: [{$ref: '#/components/parameters/P'}], requestBody: {$ref: '#/components/requestBodies/B'}, `+
					`responses: {"200": {$ref: '#/components/responses/R'}, "201": {description: ok, headers: {X-A: {$ref: '#/components/headers/H'}}}}}`),
				"path item": c.doc("paths:\n  /a: {$ref: '#/paths/~1b'}\n  /b: {get: {" + okResponses + "}}\n"),
			} {
				t.Run("kept "+name, func(t *testing.T) {
					t.Parallel()
					r := c.run(t, src, DefaultLimits())
					for _, b := range r.blockers {
						if b.Code == CodeRefTarget {
							t.Errorf("refused %+v", b)
						}
					}
				})
			}
		})
	}
}
