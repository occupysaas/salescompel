package openapi

import "testing"

// defDoc returns a 2.0 document whose one definition, X, is the YAML flow
// map schema.
func defDoc(schema string) string {
	return v2("definitions:\n  X: " + schema + "\npaths: {}\n")
}

// responseDoc returns a 2.0 document with the top-level YAML extra and a GET
// on /a whose operation is the flow map spec.
func responseDoc(extra, spec string) string { return pathDoc(extra, "get", spec) }

func TestConvert2Schemas(t *testing.T) {
	t.Parallel()
	const x = "/components/schemas/X"
	runFragments(t, []fragmentCase{
		{"exclusive bounds true", defDoc(`{type: number, minimum: 1, exclusiveMinimum: true, maximum: 9, exclusiveMaximum: true}`),
			x, `{"type":"number","exclusiveMinimum":1,"exclusiveMaximum":9}`},
		{"exclusive bounds false", defDoc(`{type: number, minimum: 1, exclusiveMinimum: false, maximum: 9, exclusiveMaximum: false}`),
			x, `{"type":"number","minimum":1,"maximum":9}`},
		{"exclusive bound before its bound", defDoc(`{type: integer, exclusiveMaximum: true, maximum: 9}`),
			x, `{"type":"integer","exclusiveMaximum":9}`},
		{"exclusive bound without its bound", defDoc(`{type: integer, exclusiveMaximum: true}`), x, `{"type":"integer"}`},
		{"nullable with an enum", defDoc(`{type: string, enum: [a, b], x-nullable: true}`),
			x, `{"type":["string","null"],"enum":["a","b",null]}`},
		{"nullable", defDoc(`{type: integer, x-nullable: true}`), x, `{"type":["integer","null"]}`},
		{"nullable false", defDoc(`{type: integer, x-nullable: false}`), x, `{"type":"integer"}`},
		{"nullable without a type", defDoc(`{description: d, x-nullable: true}`), x, `{"description":"d"}`},
		{"type file", defDoc(`{type: file, description: d}`), x, `{"type":"string","format":"binary","description":"d"}`},
		{"discriminator", defDoc(`{type: object, discriminator: kind, properties: {kind: {type: string}}, required: [kind]}`),
			x, `{"type":"object","discriminator":{"propertyName":"kind"},"properties":{"kind":{"type":"string"}},"required":["kind"]}`},
		{"schema-valued keywords recursed",
			defDoc(`{type: object, properties: {p: {type: array, items: {type: integer, maximum: 5, exclusiveMaximum: true}}}, ` +
				`additionalProperties: {type: string, x-nullable: true}, allOf: [{type: object, x-nullable: true}], ` +
				`anyOf: [{type: integer, x-nullable: true}], oneOf: [{type: string, x-nullable: true}], not: {type: boolean, x-nullable: true}}`),
			x, `{"type":"object","properties":{"p":{"type":"array","items":{"type":"integer","exclusiveMaximum":5}}},` +
				`"additionalProperties":{"type":["string","null"]},"allOf":[{"type":["object","null"]}],` +
				`"anyOf":[{"type":["integer","null"]}],"oneOf":[{"type":["string","null"]}],"not":{"type":["boolean","null"]}}`},
		{"boolean additionalProperties copied", defDoc(`{type: object, additionalProperties: true}`),
			x, `{"type":"object","additionalProperties":true}`},
		{"other keywords copied", defDoc(`{type: string, title: T, example: e, readOnly: true, xml: {name: n}, x-k: 1}`),
			x, `{"type":"string","title":"T","example":"e","readOnly":true,"xml":{"name":"n"},"x-k":1}`},
		// Property names and example values are not keywords.
		{"property named like a keyword", defDoc(`{type: object, properties: {x-nullable: {type: string}, exclusiveMaximum: {type: boolean}}}`),
			x, `{"type":"object","properties":{"x-nullable":{"type":"string"},"exclusiveMaximum":{"type":"boolean"}}}`},
		{"example not converted", defDoc(`{type: object, example: {x-nullable: true, exclusiveMaximum: true, type: file}}`),
			x, `{"type":"object","example":{"x-nullable":true,"exclusiveMaximum":true,"type":"file"}}`},
	})
}

func TestConvert2Responses(t *testing.T) {
	t.Parallel()
	const r = "/paths/~1a/get/responses"
	str := `{"schema":{"type":"string"}}`
	obj := `{"schema":{"type":"object"}}`
	pets := "definitions:\n  Pet: {type: object}\n  Id: {type: string}\n"
	runFragments(t, []fragmentCase{
		{"produces to content with headers and examples",
			responseDoc("", `{produces: [application/xml, application/json], responses: {"200": {description: ok, schema: {type: string}, `+
				`examples: {application/json: x, text/csv: y}, headers: {X-Rate: {type: integer, description: d}, `+
				`X-List: {type: array, items: {type: string}}}}, "404": {description: nf}}}`), r,
			`{"200":{"description":"ok","headers":{"X-Rate":{"description":"d","schema":{"type":"integer"}},` +
				`"X-List":{"style":"simple","explode":false,"schema":{"type":"array","items":{"type":"string"}}}},` +
				`"content":{"application/xml":{"schema":{"type":"string"}},"application/json":{"schema":{"type":"string"},"example":"x"}}},` +
				`"404":{"description":"nf"}}`},
		{"document produces", responseDoc("produces: [application/xml]\n", `{responses: {"200": {description: ok, schema: {type: string}}}}`),
			r + "/200/content", `{"application/xml":` + str + `}`},
		{"operation produces wins", responseDoc("produces: [application/xml]\n",
			`{produces: [application/json], responses: {"200": {description: ok, schema: {type: object}}}}`),
			r + "/200/content", `{"application/json":` + obj + `}`},
		{"default for an object", responseDoc("", `{responses: {"200": {description: ok, schema: {type: object}}}}`),
			r + "/200/content", `{"application/json":` + obj + `}`},
		{"default for an array", responseDoc("", `{responses: {"200": {description: ok, schema: {type: array, items: {type: string}}}}}`),
			r + "/200/content", `{"application/json":{"schema":{"type":"array","items":{"type":"string"}}}}`},
		{"default for a primitive", responseDoc("", `{responses: {"200": {description: ok, schema: {type: integer}}}}`),
			r + "/200/content", `{"text/plain":{"schema":{"type":"integer"}}}`},
		{"default for properties without a type", responseDoc("", `{responses: {"200": {description: ok, schema: {properties: {a: {type: string}}}}}}`),
			r + "/200/content", `{"application/json":{"schema":{"properties":{"a":{"type":"string"}}}}}`},
		{"default for items without a type", responseDoc("", `{responses: {"200": {description: ok, schema: {items: {type: string}}}}}`),
			r + "/200/content", `{"application/json":{"schema":{"items":{"type":"string"}}}}`},
		{"default for a reference to an object", responseDoc(pets, `{responses: {"200": {description: ok, schema: {$ref: '#/definitions/Pet'}}}}`),
			r + "/200/content", `{"application/json":{"schema":{"$ref":"#/components/schemas/Pet"}}}`},
		{"default for a reference to a primitive", responseDoc(pets, `{responses: {"200": {description: ok, schema: {$ref: '#/definitions/Id'}}}}`),
			r + "/200/content", `{"text/plain":{"schema":{"$ref":"#/components/schemas/Id"}}}`},
		{"schema converted", responseDoc("", `{responses: {"200": {description: ok, schema: {type: string, x-nullable: true}}}}`),
			r + "/200/content", `{"text/plain":{"schema":{"type":["string","null"]}}}`},
		{"no schema, no content", responseDoc("", `{produces: [application/json], responses: {"204": {description: none}}}`),
			r, `{"204":{"description":"none"}}`},
		{"extensions kept", responseDoc("", `{responses: {"200": {description: ok, x-r: 1}}}`),
			r, `{"200":{"description":"ok","x-r":1}}`},
		{"by reference", responseDoc("responses:\n  Ok: {description: ok}\n", `{responses: {"200": {$ref: '#/responses/Ok'}}}`),
			r, `{"200":{"$ref":"#/components/responses/Ok"}}`},
		{"header keywords", responseDoc("", `{responses: {"200": {description: ok, headers: {X-N: {type: number, `+
			`minimum: 0, exclusiveMinimum: true, x-h: 1}}}}}`),
			r + "/200/headers", `{"X-N":{"x-h":1,"schema":{"type":"number","exclusiveMinimum":0}}}`},
	})
}
