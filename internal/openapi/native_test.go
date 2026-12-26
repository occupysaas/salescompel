package openapi

import "testing"

// The tests of native, the check of a native OpenAPI 3.2 document against
// the allowlist. The rules it shares with convert3 are in
// convert3_helpers_test.go.

func TestNativeDocument(t *testing.T) {
	t.Parallel()
	runFragments3(t, conv32, []frag3{
		{"version set in place", "info: {title: t, version: \"1\"}\nopenapi: 3.2.1\npaths: {}\nx-end: 1\n", "",
			`{"info":{"title":"t","version":"1"},"openapi":"3.2.0","paths":{},"x-end":1}`, nil},
	})
}

// nativeWhole uses the 3.0 vocabulary across a whole document, with
// extensions in many places; nothing in an extension is checked.
const nativeWhole = `openapi: 3.2.0
info: {title: t, version: "1", x-i: {const: 1}}
servers: [{url: /v1, description: d, x-s: 1}]
x-top: {if: 1, then: 2, nullable: true}
tags: [{name: a, description: d}]
externalDocs: {url: /docs}
security: [{k: []}]
paths:
  x-p: {query: 1}
  "/a/{id}":
    summary: s
    description: d
    x-pi: {additionalOperations: 1}
    parameters:
      - {name: id, in: path, required: true, schema: {type: string}, x-q: {$defs: 1}}
    get:
      operationId: getA
      tags: [a]
      summary: s
      description: d
      deprecated: false
      security: [{k: []}]
      externalDocs: {url: /o}
      parameters:
        - {name: q, in: query, required: false, deprecated: false, allowEmptyValue: true, style: form, explode: true, schema: {type: [integer, "null"]}, example: 1}
        - {name: X-H, in: header, schema: {type: string}, examples: {one: {value: a}}}
        - {$ref: '#/components/parameters/P'}
      responses:
        "200":
          description: ok
          headers: {X-R: {description: d, schema: {type: integer}}, X-S: {$ref: '#/components/headers/H'}}
          content: {application/json: {schema: {$ref: '#/components/schemas/X'}, example: {a: x}}}
          x-r: 1
        default: {$ref: '#/components/responses/E'}
      x-o: {prefixItems: 1}
    post:
      requestBody: {description: d, required: true, content: {application/json: {schema: {type: object}, x-m: 1}}}
      responses: {"201": {description: created}}
    delete:
      requestBody: {$ref: '#/components/requestBodies/B'}
      responses: {"204": {description: none}}
components:
  schemas:
    X: {type: object, required: [a], properties: {a: {type: string}}, x-c: {unevaluatedItems: 1}}
  responses:
    E: {description: e, content: {text/plain: {schema: {type: string}}}}
  parameters:
    P: {name: p, in: query, schema: {type: string}}
  requestBodies:
    B: {content: {application/json: {schema: {type: object}}}}
  headers:
    H: {schema: {type: string}}
  securitySchemes:
    k: {type: apiKey, name: X-Key, in: header}
  x-comp: 1
`

func TestNativeAccepted(t *testing.T) {
	t.Parallel()
	s := conv32.schemaDoc
	runUnchanged(t, conv32, []srcCase{
		{"type with null", s(`{type: [string, "null"]}`)},
		{"null first", s(`{type: ["null", integer], format: int64}`)},
		{"one type in an array", s(`{type: [string]}`)},
		{"numeric exclusive bounds", s(`{type: number, exclusiveMinimum: 3, exclusiveMaximum: 9}`)},
		{"example", s(`{type: string, example: e}`)},
		{"reference alone", s(`{$ref: '#/components/schemas/Y'}`)},
		{"reference alone in a property", s(`{type: object, properties: {y: {$ref: '#/components/schemas/Y'}}}`)},
		{"3.0 schema keywords", s(`{type: object, title: T, description: d, required: [a], minProperties: 1, maxProperties: 9, ` +
			`properties: {a: {type: string, format: date, minLength: 1, maxLength: 9, pattern: "^a", enum: [x, y], default: x, ` +
			`readOnly: true, deprecated: true}, n: {type: number, multipleOf: 2, minimum: 0, maximum: 10}, ` +
			`l: {type: array, items: {type: integer}, minItems: 1, maxItems: 3, uniqueItems: true, writeOnly: true}}, ` +
			`additionalProperties: {type: string}, xml: {name: x}, externalDocs: {url: /d}, example: {a: x}}`)},
		{"a whole document", nativeWhole},
	})
}

func TestNativeKeywords(t *testing.T) {
	t.Parallel()
	const x = "/components/schemas/X"
	s := conv32.schemaDoc
	kw := func(ps ...string) []Blocker {
		var b []Blocker
		for _, p := range ps {
			b = append(b, Blocker{Code: CodeKeyword, Pointer: p})
		}
		return b
	}
	op := conv32.opDoc
	runBlockers3(t, conv32, []blockerCase{
		{"two types", s(`{type: [string, integer]}`), kw(x + "/type")},
		{"null alone", s(`{type: ["null"]}`), kw(x + "/type")},
		{"duplicate type", s(`{type: [string, string]}`), kw(x + "/type")},
		{"duplicate null", s(`{type: [string, "null", "null"]}`), kw(x + "/type")},
		{"const", s(`{type: string, const: a}`), kw(x + "/const")},
		{"prefixItems", s(`{type: array, prefixItems: [{type: string}]}`), kw(x + "/prefixItems")},
		{"if", s(`{type: string, if: {minLength: 1}}`), kw(x + "/if")},
		{"then", s(`{type: string, then: {minLength: 1}}`), kw(x + "/then")},
		{"else", s(`{type: string, else: {minLength: 1}}`), kw(x + "/else")},
		{"$defs", s(`{type: object, $defs: {A: {type: string}}}`), kw(x + "/$defs")},
		{"unevaluatedProperties", s(`{type: object, unevaluatedProperties: false}`), kw(x + "/unevaluatedProperties")},
		{"unevaluatedItems", s(`{type: array, items: {type: string}, unevaluatedItems: false}`), kw(x + "/unevaluatedItems")},
		{"nullable", s(`{type: string, nullable: true}`), kw(x + "/nullable")},
		{"boolean exclusiveMinimum", s(`{type: number, minimum: 1, exclusiveMinimum: true}`), kw(x + "/exclusiveMinimum")},
		{"boolean exclusiveMaximum false", s(`{type: number, maximum: 1, exclusiveMaximum: false}`), kw(x + "/exclusiveMaximum")},
		{"unknown schema keyword", s(`{type: string, foo: 1}`), kw(x + "/foo")},
		{"two in one schema", s(`{type: [string, integer], const: 1}`), kw(x+"/type", x+"/const")},
		// JSON Schema 2020-12 applies the keys beside $ref, so each is refused.
		{"reference with a sibling", s(`{$ref: '#/components/schemas/Y', description: d}`), kw(x + "/description")},
		{"reference with siblings in a property", s(`{type: object, properties: {p: {$ref: '#/components/schemas/Y', maxLength: 3, title: t}}}`),
			kw(x+"/properties/p/maxLength", x+"/properties/p/title")},
		{"in items", s(`{type: array, items: {const: 1}}`), kw(x + "/items/const")},
		{"in additionalProperties", s(`{type: object, additionalProperties: {type: [string, integer]}}`), kw(x + "/additionalProperties/type")},
		{"in a parameter schema", op("", "get", `{parameters: [{name: q, in: query, schema: {type: string, const: a}}], `+okResponses+`}`),
			kw("/paths/~1a/get/parameters/0/schema/const")},
		{"in a request body schema", op("", "post", `{requestBody: {content: {application/json: {schema: {type: array, prefixItems: [{type: string}]}}}}, `+
			okResponses+`}`), kw("/paths/~1a/post/requestBody/content/application~1json/schema/prefixItems")},
		{"in a response schema", op("", "get", `{responses: {"200": {description: ok, content: {application/json: {schema: {type: object, $defs: {}}}}}}}`),
			kw("/paths/~1a/get/responses/200/content/application~1json/schema/$defs")},
		{"query method", conv32.doc("paths:\n  /a:\n    query: {" + okResponses + "}\n"), kw("/paths/~1a/query")},
		{"additionalOperations", conv32.doc("paths:\n  /a:\n    additionalOperations: {COPY: {" + okResponses + "}}\n"),
			kw("/paths/~1a/additionalOperations")},
		{"querystring parameter", op("", "get", `{parameters: [{name: q, in: querystring, schema: {type: string}}], `+okResponses+`}`),
			kw("/paths/~1a/get/parameters/0/in")},
		{"itemSchema", op("", "post", `{requestBody: {content: {application/jsonl: {itemSchema: {type: string}}}}, `+okResponses+`}`),
			kw("/paths/~1a/post/requestBody/content/application~1jsonl/itemSchema")},
		{"webhooks", conv32.doc("paths: {}\nwebhooks: {}\n"), kw("/webhooks")},
		{"jsonSchemaDialect", conv32.doc("jsonSchemaDialect: https://example.com/dialect\npaths: {}\n"), kw("/jsonSchemaDialect")},
		{"$self", conv32.doc("$self: https://example.com/api\npaths: {}\n"), kw("/$self")},
		{"unknown root key", conv32.doc("foo: 1\npaths: {}\n"), kw("/foo")},
		{"components pathItems", conv32.doc("paths: {}\ncomponents:\n  pathItems: {P: {}}\n"), kw("/components/pathItems")},
		{"components mediaTypes", conv32.doc("paths: {}\ncomponents:\n  mediaTypes: {M: {schema: {type: string}}}\n"), kw("/components/mediaTypes")},
		{"a keyword and a server variable", conv32.doc("servers: [{url: '/{v}', variables: {v: {default: a}}}]\npaths: {}\n" +
			"components:\n  schemas:\n    X: {type: string, const: a}\n"),
			[]Blocker{{Code: CodeServerVariable, Pointer: "/servers/0/url"}, {Code: CodeKeyword, Pointer: x + "/const"}}},
	})
}

func TestNativeServerRules(t *testing.T) {
	t.Parallel()
	runBlockers3(t, conv32, serverRuleCases(conv32))
	checkServers(t, conv32)
}

// TestNativeLeavesTask7 checks that native leaves the constructs the common
// pass refuses under their own codes (Task 7) in the output, with no blocker.
func TestNativeLeavesTask7(t *testing.T) {
	t.Parallel()
	s := conv32.schemaDoc
	runUnchanged(t, conv32, []srcCase{
		{"allOf", s(`{allOf: [{type: object}, {$ref: '#/components/schemas/Y'}]}`)},
		{"oneOf", s(`{oneOf: [{type: string}, {type: integer}]}`)},
		{"anyOf", s(`{anyOf: [{type: string}, {type: integer}]}`)},
		{"not", s(`{not: {type: string}}`)},
		{"discriminator", s(`{type: object, oneOf: [{$ref: '#/components/schemas/Y'}], discriminator: {propertyName: kind}}`)},
		{"callbacks", conv32.opDoc("", "post", `{callbacks: {cb: {"{$request.body#/url}": {post: {responses: {"200": {description: ok}}}}}}, `+
			okResponses+`}`)},
		{"binary format", s(`{type: string, format: binary}`)},
		{"binary body", conv32.opDoc("", "post", `{requestBody: {content: {application/octet-stream: {schema: {type: string, format: binary}}}}, `+
			okResponses+`}`)},
	})
}

// TestNativePassthrough checks that native does not look inside the parts it
// copies as they are.
func TestNativePassthrough(t *testing.T) {
	t.Parallel()
	d := conv32.doc
	runUnchanged(t, conv32, []srcCase{
		{"info", "openapi: 3.2.0\ninfo: {title: t, version: \"1\", const: 1, if: {type: [a, b]}}\npaths: {}\n"},
		{"tags", d("tags: [{name: a, prefixItems: 1, nullable: true}]\npaths: {}\n")},
		{"externalDocs", d("externalDocs: {url: /d, $defs: 1}\npaths: {}\n")},
		{"security", d("security: [{k: [const, if]}]\npaths: {}\n")},
		{"securitySchemes", d("paths: {}\ncomponents:\n  securitySchemes:\n    k: {type: apiKey, name: n, in: header, unevaluatedItems: 1}\n")},
		{"example value", conv32.schemaDoc(`{type: object, example: {const: 1, type: [a, b], nullable: true, exclusiveMinimum: true}}`)},
		{"default value", conv32.schemaDoc(`{type: object, default: {if: 1, prefixItems: [], $defs: {}}}`)},
		{"enum values", conv32.schemaDoc(`{type: object, enum: [{const: 1, unevaluatedProperties: false}]}`)},
	})
}

func TestNativeFamily(t *testing.T) {
	t.Parallel()
	checkFamily(t, conv32, v2("paths: {}\n"), header30+"paths: {}\n")
}

func TestNativeNodeBudget(t *testing.T) {
	t.Parallel()
	checkBudget(t, conv32, nativeWhole, false)
}

func TestNativeTree(t *testing.T) {
	t.Parallel()
	checkFresh(t, conv32, "3.2.0")
}

func TestNativeNoValues(t *testing.T) {
	t.Parallel()
	// The marker is only ever a value, never a key.
	const m = "SECRETMARKER"
	src := `openapi: 3.2.0
info: {title: ` + m + `, version: ` + m + `}
$self: https://` + m + `.example/api
jsonSchemaDialect: https://` + m + `.example/dialect
servers: [{url: '/` + m + `/{v}', variables: {v: {default: ` + m + `}}}, {url: /` + m + `}]
paths:
  /a:
    get:
      parameters:
        - {name: ` + m + `1, in: querystring, schema: {type: string}}
        - {name: ` + m + `2, in: query, ` + paramContent + `}
      responses:
        "200": {description: ` + m + `, content: {application/json: {schema: {$ref: '#/components/schemas/S', description: ` + m + `}}}}
components:
  schemas:
    S: {type: [string, integer], const: ` + m + `, enum: [` + m + `], example: ` + m + `}
`
	checkNoValues(t, conv32, src, m, false, true, true)
}
