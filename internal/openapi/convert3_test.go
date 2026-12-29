package openapi

import "testing"

// The tests of convert3, the OpenAPI 3.0 to 3.2 conversion. The rules it
// shares with native are in convert3_helpers_test.go.

func TestConvert3Document(t *testing.T) {
	t.Parallel()
	const info = `"info":{"title":"t","version":"1"}`
	runFragments3(t, conv30, []frag3{
		{"version set", conv30.doc("paths: {}\n"), "", `{"openapi":"3.2.0",` + info + `,"paths":{}}`, nil},
		{"top-level order kept",
			"info: {title: t, version: \"1\"}\nx-top: 1\nopenapi: 3.0.0\npaths: {}\ncomponents:\n  schemas:\n    A: {type: string}\n", "",
			`{` + info + `,"x-top":1,"openapi":"3.2.0","paths":{},"components":{"schemas":{"A":{"type":"string"}}}}`, nil},
	})
}

func TestConvert3Kept(t *testing.T) {
	t.Parallel()
	runUnchanged(t, conv30, []srcCase{
		{"security, tags, external docs and security schemes", `openapi: 3.0.3
info: {title: t, version: "1", description: d, contact: {name: c}}
tags: [{name: a, description: d, externalDocs: {url: /t}}]
externalDocs: {url: /docs, description: d}
security: [{k: []}, {o: [read]}]
paths:
  /a:
    get:
      tags: [a]
      security: [{k: []}]
      externalDocs: {url: /o}
      responses: {"200": {description: ok}}
components:
  securitySchemes:
    k: {type: apiKey, name: X-Key, in: header}
    o: {type: oauth2, flows: {clientCredentials: {tokenUrl: /token, scopes: {read: r}}}}
x-end: true
`},
		// Reserved header parameters are Task 7's: convert3 keeps them.
		{"reserved header parameters", conv30.opDoc("", "get", `{parameters: [{name: Accept, in: header, schema: {type: string}}, `+
			`{name: content-type, in: header, schema: {type: string}}, {name: Authorization, in: header, required: true, schema: {type: string}}], `+
			okResponses+`}`)},
	})
}

func TestConvert3Nullable(t *testing.T) {
	t.Parallel()
	const x = "/components/schemas/X"
	s := conv30.schemaDoc
	nk := func(p string) []Note { return []Note{{Code: "nullable-keyword", Pointer: p}} }
	runFragments3(t, conv30, []frag3{
		{"type", s(`{type: string, nullable: true}`), x, `{"type":["string","null"]}`, nk(x + "/nullable")},
		{"enum", s(`{type: string, enum: [a, b], nullable: true}`), x, `{"type":["string","null"],"enum":["a","b",null]}`, nk(x + "/nullable")},
		{"enum holding null", s(`{type: string, enum: [a, null], nullable: true}`), x, `{"type":["string","null"],"enum":["a",null]}`, nk(x + "/nullable")},
		{"before its type", s(`{nullable: true, type: integer, format: int32}`), x, `{"type":["integer","null"],"format":"int32"}`, nk(x + "/nullable")},
		{"false", s(`{type: integer, nullable: false}`), x, `{"type":"integer"}`, nil},
		{"no type", s(`{description: d, nullable: true}`), x, `{"description":"d"}`,
			[]Note{{Code: "nullable-no-type", Pointer: x + "/nullable"}}},
		{"property", s(`{type: object, properties: {p: {type: integer, nullable: true}}}`), x,
			`{"type":"object","properties":{"p":{"type":["integer","null"]}}}`, nk(x + "/properties/p/nullable")},
		{"property named nullable", s(`{type: object, properties: {nullable: {type: boolean, nullable: true}}}`), x,
			`{"type":"object","properties":{"nullable":{"type":["boolean","null"]}}}`, nk(x + "/properties/nullable/nullable")},
		{"items", s(`{type: array, items: {type: number, nullable: true}}`), x,
			`{"type":"array","items":{"type":["number","null"]}}`, nk(x + "/items/nullable")},
		{"additionalProperties", s(`{type: object, additionalProperties: {type: boolean, nullable: true}}`), x,
			`{"type":"object","additionalProperties":{"type":["boolean","null"]}}`, nk(x + "/additionalProperties/nullable")},
		{"parameter schema", conv30.opDoc("", "get", `{parameters: [{name: q, in: query, schema: {type: string, nullable: true}}], `+okResponses+`}`),
			"/paths/~1a/get/parameters/0", `{"name":"q","in":"query","schema":{"type":["string","null"]}}`,
			nk("/paths/~1a/get/parameters/0/schema/nullable")},
		{"components parameter schema", conv30.doc("paths: {}\ncomponents:\n  parameters:\n    P: {name: p, in: query, schema: {type: integer, nullable: true}}\n"),
			"/components/parameters/P", `{"name":"p","in":"query","schema":{"type":["integer","null"]}}`,
			nk("/components/parameters/P/schema/nullable")},
		{"request body schema", conv30.opDoc("", "post", `{requestBody: {content: {application/json: {schema: {type: object, nullable: true}}}}, `+okResponses+`}`),
			"/paths/~1a/post/requestBody", `{"content":{"application/json":{"schema":{"type":["object","null"]}}}}`,
			nk("/paths/~1a/post/requestBody/content/application~1json/schema/nullable")},
		{"response schema", conv30.opDoc("", "get", `{responses: {"200": {description: ok, content: {application/json: `+
			`{schema: {type: array, items: {type: string}, nullable: true}}}}}}`),
			"/paths/~1a/get/responses/200/content", `{"application/json":{"schema":{"type":["array","null"],"items":{"type":"string"}}}}`,
			nk("/paths/~1a/get/responses/200/content/application~1json/schema/nullable")},
		{"response header schema", conv30.opDoc("", "get", `{responses: {"200": {description: ok, headers: {X-A: {schema: {type: string, nullable: true}}}}}}`),
			"/paths/~1a/get/responses/200/headers", `{"X-A":{"schema":{"type":["string","null"]}}}`,
			nk("/paths/~1a/get/responses/200/headers/X-A/schema/nullable")},
	})
}

func TestConvert3ExclusiveBounds(t *testing.T) {
	t.Parallel()
	const x = "/components/schemas/X"
	s := conv30.schemaDoc
	eb := func(ps ...string) []Note {
		var n []Note
		for _, p := range ps {
			n = append(n, Note{Code: "exclusive-bound", Pointer: p})
		}
		return n
	}
	runFragments3(t, conv30, []frag3{
		{"minimum true", s(`{type: number, minimum: 5, exclusiveMinimum: true}`), x, `{"type":"number","exclusiveMinimum":5}`,
			eb(x + "/exclusiveMinimum")},
		{"maximum true before its bound", s(`{type: integer, exclusiveMaximum: true, maximum: 9}`), x, `{"type":"integer","exclusiveMaximum":9}`,
			eb(x + "/exclusiveMaximum")},
		{"both true", s(`{type: number, minimum: 1, exclusiveMinimum: true, maximum: 9, exclusiveMaximum: true}`), x,
			`{"type":"number","exclusiveMinimum":1,"exclusiveMaximum":9}`, eb(x+"/exclusiveMinimum", x+"/exclusiveMaximum")},
		{"both false", s(`{type: number, minimum: 1, exclusiveMinimum: false, maximum: 9, exclusiveMaximum: false}`), x,
			`{"type":"number","minimum":1,"maximum":9}`, eb(x+"/exclusiveMinimum", x+"/exclusiveMaximum")},
		{"true without its bound", s(`{type: integer, exclusiveMaximum: true}`), x, `{"type":"integer"}`, eb(x + "/exclusiveMaximum")},
		{"false without its bound", s(`{type: integer, exclusiveMinimum: false}`), x, `{"type":"integer"}`, eb(x + "/exclusiveMinimum")},
		{"in a property", s(`{type: object, properties: {n: {type: integer, minimum: 0, exclusiveMinimum: true}}}`), x,
			`{"type":"object","properties":{"n":{"type":"integer","exclusiveMinimum":0}}}`, eb(x + "/properties/n/exclusiveMinimum")},
		{"in a parameter schema", conv30.opDoc("", "get", `{parameters: [{name: n, in: query, schema: {type: number, maximum: 3, exclusiveMaximum: true}}], `+
			okResponses+`}`), "/paths/~1a/get/parameters/0/schema", `{"type":"number","exclusiveMaximum":3}`,
			eb("/paths/~1a/get/parameters/0/schema/exclusiveMaximum")},
	})
}

func TestConvert3Example(t *testing.T) {
	t.Parallel()
	// Example, default and enum values are data: nothing in them is converted.
	runUnchanged(t, conv30, []srcCase{
		{"schema", conv30.schemaDoc(`{type: object, properties: {nullable: {type: boolean}, exclusiveMinimum: {type: boolean}}, ` +
			`example: {nullable: true, exclusiveMinimum: true, type: file}, default: {nullable: true}, enum: [{nullable: true}]}`)},
		{"parameter", conv30.opDoc("", "get", `{parameters: [{name: q, in: query, schema: {type: integer}, example: 3}, `+
			`{name: r, in: query, schema: {type: object}, example: {nullable: true}}], `+okResponses+`}`)},
		{"request media type", conv30.opDoc("", "post", `{requestBody: {content: {application/json: {schema: {type: object}, `+
			`example: {a: 1, nullable: true}}}}, `+okResponses+`}`)},
		{"response media type", conv30.opDoc("", "get", `{responses: {"200": {description: ok, content: {application/json: `+
			`{schema: {type: string}, example: hello}}}}}`)},
	})
}

// refComponents holds one component of each kind a reference may name.
const refComponents = `components:
  schemas:
    Y: {type: string}
  parameters:
    P: {name: p, in: query, schema: {type: string}}
  responses:
    R: {description: r}
  requestBodies:
    B: {content: {application/json: {schema: {type: object}}}}
  headers:
    H: {schema: {type: string}}
`

func TestConvert3RefSiblings(t *testing.T) {
	t.Parallel()
	const x = "/components/schemas/X"
	rs := func(p string) []Note { return []Note{{Code: "ref-siblings", Pointer: p}} }
	op := func(method, spec string) string { return conv30.opDoc(refComponents, method, spec) }
	runFragments3(t, conv30, []frag3{
		{"schema", conv30.schemaDoc(`{$ref: '#/components/schemas/Y', description: d, nullable: true}`), x,
			`{"$ref":"#/components/schemas/Y"}`, rs(x)},
		{"property", conv30.schemaDoc(`{type: object, properties: {p: {$ref: '#/components/schemas/Y', readOnly: true}}}`), x,
			`{"type":"object","properties":{"p":{"$ref":"#/components/schemas/Y"}}}`, rs(x + "/properties/p")},
		{"parameter", op("get", `{parameters: [{$ref: '#/components/parameters/P', description: d}], `+okResponses+`}`),
			"/paths/~1a/get/parameters", `[{"$ref":"#/components/parameters/P"}]`, rs("/paths/~1a/get/parameters/0")},
		{"response", op("get", `{responses: {"200": {$ref: '#/components/responses/R', description: d}}}`),
			"/paths/~1a/get/responses", `{"200":{"$ref":"#/components/responses/R"}}`, rs("/paths/~1a/get/responses/200")},
		{"request body", op("post", `{requestBody: {$ref: '#/components/requestBodies/B', required: true}, `+okResponses+`}`),
			"/paths/~1a/post/requestBody", `{"$ref":"#/components/requestBodies/B"}`, rs("/paths/~1a/post/requestBody")},
		{"header", op("get", `{responses: {"200": {description: ok, headers: {X-A: {$ref: '#/components/headers/H', description: d}}}}}`),
			"/paths/~1a/get/responses/200/headers", `{"X-A":{"$ref":"#/components/headers/H"}}`,
			rs("/paths/~1a/get/responses/200/headers/X-A")},
	})
	t.Run("path item copied as is", func(t *testing.T) {
		t.Parallel()
		r := conv30.ok(t, conv30.doc("paths:\n  /a: {$ref: '#/paths/~1b', summary: s}\n  /b: {get: {"+okResponses+"}}\n"))
		if got, want := toJSON(r.out), as32JSON(r.doc.Root); got != want {
			t.Errorf("output changed:\n got %s\nwant %s", got, want)
		}
		for _, n := range r.notes {
			if n.Code == "ref-siblings" {
				t.Errorf("unexpected note %+v", n)
			}
		}
	})
	t.Run("alone kept with no note", func(t *testing.T) {
		t.Parallel()
		r := conv30.ok(t, conv30.schemaDoc(`{$ref: '#/components/schemas/Y'}`))
		if got := toJSON(nodeAt(t, r.out, x)); got != `{"$ref":"#/components/schemas/Y"}` {
			t.Errorf("at %q: got %s", x, got)
		}
		for _, n := range r.notes {
			if n.Code == "ref-siblings" {
				t.Errorf("unexpected note %+v", n)
			}
		}
	})
}

func TestConvert3ServerRules(t *testing.T) {
	t.Parallel()
	runBlockers3(t, conv30, serverRuleCases(conv30))
	checkServers(t, conv30)
}

func TestConvert3Family(t *testing.T) {
	t.Parallel()
	checkFamily(t, conv30, v2("paths: {}\n"), header32+"paths: {}\n")
}

func TestConvert3NodeBudget(t *testing.T) {
	t.Parallel()
	// Each nullable schema with an enum grows by one node.
	checkBudget(t, conv30, conv30.doc(`paths: {}
components:
  schemas:
    A: {type: string, enum: [a], nullable: true}
    B: {type: integer, enum: [1], nullable: true}
    C: {type: object, properties: {p: {type: string, enum: [x], nullable: true}}}
`), true)
}

func TestConvert3Tree(t *testing.T) {
	t.Parallel()
	checkFresh(t, conv30, "3.0.3")
}

func TestConvert3NoValues(t *testing.T) {
	t.Parallel()
	// The marker is only ever a value, never a key.
	const m = "SECRETMARKER"
	src := `openapi: 3.0.3
info: {title: ` + m + `, version: ` + m + `, description: ` + m + `}
servers: [{url: '/` + m + `/{v}', description: ` + m + `, variables: {v: {default: ` + m + `}}}, {url: /` + m + `}]
paths:
  /a:
    servers: [{url: /` + m + `}]
    get:
      summary: ` + m + `
      parameters:
        - {name: ` + m + `1, in: query, description: ` + m + `, content: {application/json: {schema: {type: string}}}}
        - {name: ` + m + `2, in: query, schema: {type: integer, minimum: 3, exclusiveMinimum: true, nullable: true, example: ` + m + `}}
      responses:
        "200": {description: ` + m + `, content: {application/json: {schema: {$ref: '#/components/schemas/S', description: ` + m + `}}}}
components:
  schemas:
    S: {type: string, enum: [` + m + `], nullable: true, default: ` + m + `}
    T: {description: ` + m + `, nullable: true}
`
	checkNoValues(t, conv30, src, m, true, true, true)
}
