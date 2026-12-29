package openapi

import "testing"

// getDoc returns a 2.0 document with a GET on /a taking the YAML flow
// sequence params.
func getDoc(params string) string {
	return pathDoc("", "get", `{parameters: `+params+`, `+okResponses+`}`)
}

// postDoc returns a 2.0 document with the top-level YAML extra and a POST on
// /a whose flow map holds fields (without a closing brace) and okResponses.
func postDoc(extra, fields string) string {
	return pathDoc(extra, "post", `{`+fields+`, `+okResponses+`}`)
}

func TestConvert2Parameters(t *testing.T) {
	t.Parallel()
	const p = "/paths/~1a/get/parameters"
	runFragments(t, []fragmentCase{
		{"keywords move into schema",
			getDoc(`[{name: q, in: query, description: d, required: true, type: integer, format: int32, minimum: 1, maximum: 10, default: 5, x-extra: 1}]`),
			p, `[{"name":"q","in":"query","description":"d","required":true,"x-extra":1,` +
				`"schema":{"type":"integer","format":"int32","minimum":1,"maximum":10,"default":5}}]`},
		{"string keywords and nullable",
			getDoc(`[{name: s, in: header, type: string, enum: [a, b], maxLength: 9, minLength: 1, pattern: "^a$", x-nullable: true}]`),
			p, `[{"name":"s","in":"header","schema":{"type":["string","null"],"enum":["a","b",null],"maxLength":9,"minLength":1,"pattern":"^a$"}}]`},
		{"number keywords and an exclusive bound",
			getDoc(`[{name: n, in: query, type: number, multipleOf: 2, exclusiveMinimum: true, minimum: 0}]`),
			p, `[{"name":"n","in":"query","schema":{"type":"number","multipleOf":2,"exclusiveMinimum":0}}]`},
		{"array keywords and converted items",
			getDoc(`[{name: a, in: query, type: array, items: {type: integer, maximum: 3, exclusiveMaximum: true}, maxItems: 4, minItems: 1, uniqueItems: true}]`),
			p, `[{"name":"a","in":"query","style":"form","explode":false,` +
				`"schema":{"type":"array","items":{"type":"integer","exclusiveMaximum":3},"maxItems":4,"minItems":1,"uniqueItems":true}}]`},
		{"allowEmptyValue and deprecated kept",
			getDoc(`[{name: q, in: query, allowEmptyValue: true, deprecated: true, type: string}]`),
			p, `[{"name":"q","in":"query","allowEmptyValue":true,"deprecated":true,"schema":{"type":"string"}}]`},
		{"collectionFormat of a non-array dropped",
			getDoc(`[{name: q, in: query, type: string, collectionFormat: tsv}]`),
			p, `[{"name":"q","in":"query","schema":{"type":"string"}}]`},
		{"by reference",
			pathDoc("parameters:\n  Q: {name: q, in: query, type: string}\n", "get", `{parameters: [{$ref: '#/parameters/Q'}], `+okResponses+`}`),
			p, `[{"$ref":"#/components/parameters/Q"}]`},
	})
}

func TestConvert2CollectionFormat(t *testing.T) {
	t.Parallel()
	const p = "/paths/~1a/get/parameters/0"
	const arr = `type: array, items: {type: string}`
	const schema = `"schema":{"type":"array","items":{"type":"string"}}`
	param := func(in, extra string) string { return getDoc(`[{name: a, in: ` + in + `, ` + arr + extra + `}]`) }
	runFragments(t, []fragmentCase{
		{"query default", param("query", ""), p, `{"name":"a","in":"query","style":"form","explode":false,` + schema + `}`},
		{"query csv", param("query", ", collectionFormat: csv"), p, `{"name":"a","in":"query","style":"form","explode":false,` + schema + `}`},
		{"query multi", param("query", ", collectionFormat: multi"), p, `{"name":"a","in":"query","style":"form","explode":true,` + schema + `}`},
		{"query ssv", param("query", ", collectionFormat: ssv"), p, `{"name":"a","in":"query","style":"spaceDelimited","explode":false,` + schema + `}`},
		{"query pipes", param("query", ", collectionFormat: pipes"), p, `{"name":"a","in":"query","style":"pipeDelimited","explode":false,` + schema + `}`},
		{"path default", getDoc(`[{name: a, in: path, required: true, ` + arr + `}]`), p,
			`{"name":"a","in":"path","required":true,"style":"simple","explode":false,` + schema + `}`},
		{"header csv", param("header", ", collectionFormat: csv"), p, `{"name":"a","in":"header","style":"simple","explode":false,` + schema + `}`},
		{"nested items csv", getDoc(`[{name: a, in: query, type: array, items: {type: array, collectionFormat: csv, items: {type: string}}}]`), p,
			`{"name":"a","in":"query","style":"form","explode":false,"schema":{"type":"array","items":{"type":"array","items":{"type":"string"}}}}`},
	})

	at := func(pointer string) []Blocker { return []Blocker{{Code: CodeCollectionFormat, Pointer: pointer}} }
	cf := at(p + "/collectionFormat")
	runBlockers(t, []blockerCase{
		{"query tsv", param("query", ", collectionFormat: tsv"), cf},
		{"query unknown", param("query", ", collectionFormat: commas"), cf},
		{"path multi", param("path", ", required: true, collectionFormat: multi"), cf},
		{"path ssv", param("path", ", required: true, collectionFormat: ssv"), cf},
		{"path pipes", param("path", ", required: true, collectionFormat: pipes"), cf},
		{"header multi", param("header", ", collectionFormat: multi"), cf},
		{"header tsv", param("header", ", collectionFormat: tsv"), cf},
		{"nested items ssv", getDoc(`[{name: a, in: query, type: array, items: {type: array, collectionFormat: ssv, items: {type: string}}}]`),
			at(p + "/items/collectionFormat")},
		{"nested items multi", getDoc(`[{name: a, in: query, type: array, items: {type: array, collectionFormat: multi, items: {type: string}}}]`),
			at(p + "/items/collectionFormat")},
		{"form ssv", postDoc("", `parameters: [{name: a, in: formData, `+arr+`, collectionFormat: ssv}]`),
			at("/paths/~1a/post/parameters/0/collectionFormat")},
		{"form pipes", postDoc("", `parameters: [{name: a, in: formData, `+arr+`, collectionFormat: pipes}]`),
			at("/paths/~1a/post/parameters/0/collectionFormat")},
		{"form tsv", postDoc("", `parameters: [{name: a, in: formData, `+arr+`, collectionFormat: tsv}]`),
			at("/paths/~1a/post/parameters/0/collectionFormat")},
		{"response header ssv", pathDoc("", "get", `{responses: {"200": {description: ok, headers: {X: {`+arr+`, collectionFormat: ssv}}}}}`),
			at("/paths/~1a/get/responses/200/headers/X/collectionFormat")},
		{"response header multi", pathDoc("", "get", `{responses: {"200": {description: ok, headers: {X: {`+arr+`, collectionFormat: multi}}}}}`),
			at("/paths/~1a/get/responses/200/headers/X/collectionFormat")},
		{"unknown location", getDoc(`[{name: a, in: cookie, type: string}]`), []Blocker{{Code: CodeKeyword, Pointer: p + "/in"}}},
		{"unknown location of a component", v2("parameters:\n  C: {name: c, in: cookie, type: string}\npaths: {}\n"),
			[]Blocker{{Code: CodeKeyword, Pointer: "/parameters/C/in"}}},
	})
}

func TestConvert2Body(t *testing.T) {
	t.Parallel()
	const rb = "/paths/~1a/post/requestBody"
	body := func(schema string) string { return `parameters: [{name: b, in: body, schema: ` + schema + `}]` }
	content := func(mt, schema string) string {
		return `{"content":{"` + mt + `":{"schema":` + schema + `}},"x-salescompel-body-name":"b"}`
	}
	const pet = "parameters:\n  P: {name: pet, in: body, required: true, schema: {type: object}}\n"
	runFragments(t, []fragmentCase{
		{"operation consumes",
			postDoc("consumes: [text/plain]\n", `consumes: [application/json, application/xml], parameters: [{name: payload, in: body, `+
				`description: d, required: true, schema: {type: object, properties: {n: {type: string}}}}]`), rb,
			`{"description":"d","required":true,"content":{` +
				`"application/json":{"schema":{"type":"object","properties":{"n":{"type":"string"}}}},` +
				`"application/xml":{"schema":{"type":"object","properties":{"n":{"type":"string"}}}}},` +
				`"x-salescompel-body-name":"payload"}`},
		{"document consumes", postDoc("consumes: [application/xml]\n", body(`{type: string}`)), rb,
			content("application/xml", `{"type":"string"}`)},
		{"default for an object", postDoc("", body(`{type: object}`)), rb, content("application/json", `{"type":"object"}`)},
		{"default for an array", postDoc("", body(`{type: array, items: {type: integer}}`)), rb,
			content("application/json", `{"type":"array","items":{"type":"integer"}}`)},
		{"default for a primitive", postDoc("", body(`{type: boolean}`)), rb, content("text/plain", `{"type":"boolean"}`)},
		{"default for properties without a type", postDoc("", body(`{properties: {a: {type: string}}}`)), rb,
			content("application/json", `{"properties":{"a":{"type":"string"}}}`)},
		{"default for a reference to an object", postDoc("definitions:\n  Pet: {type: object}\n", body(`{$ref: '#/definitions/Pet'}`)), rb,
			content("application/json", `{"$ref":"#/components/schemas/Pet"}`)},
		{"default for a reference to a primitive", postDoc("definitions:\n  Id: {type: string}\n", body(`{$ref: '#/definitions/Id'}`)), rb,
			content("text/plain", `{"$ref":"#/components/schemas/Id"}`)},
		{"schema converted", postDoc("", body(`{type: number, maximum: 1, exclusiveMaximum: true}`)), rb,
			content("text/plain", `{"type":"number","exclusiveMaximum":1}`)},
		{"extensions after the body name", postDoc("", `parameters: [{name: b, in: body, schema: {type: object}, x-b: 1}]`), rb,
			`{"content":{"application/json":{"schema":{"type":"object"}}},"x-salescompel-body-name":"b","x-b":1}`},
		{"by reference, same consumes", postDoc("consumes: [application/json]\n"+pet, `parameters: [{$ref: '#/parameters/P'}]`), rb,
			`{"$ref":"#/components/requestBodies/P"}`},
		{"by reference, operation repeats the consumes",
			postDoc("consumes: [application/json]\n"+pet, `consumes: [application/json], parameters: [{$ref: '#/parameters/P'}]`), rb,
			`{"$ref":"#/components/requestBodies/P"}`},
		{"by reference, no consumes", postDoc(pet, `parameters: [{$ref: '#/parameters/P'}]`), rb, `{"$ref":"#/components/requestBodies/P"}`},
		{"by reference, other consumes inlined",
			postDoc("consumes: [application/json]\n"+pet, `consumes: [application/xml], parameters: [{$ref: '#/parameters/P'}]`), rb,
			`{"required":true,"content":{"application/xml":{"schema":{"type":"object"}}},"x-salescompel-body-name":"pet"}`},
		{"component request body", postDoc("consumes: [application/json]\n"+pet, `parameters: [{$ref: '#/parameters/P'}]`),
			"/components/requestBodies/P",
			`{"required":true,"content":{"application/json":{"schema":{"type":"object"}}},"x-salescompel-body-name":"pet"}`},
		{"body left out of parameters",
			postDoc("", `parameters: [{name: q, in: query, type: string}, {name: b, in: body, schema: {type: object}}]`), "/paths/~1a/post",
			`{"parameters":[{"name":"q","in":"query","schema":{"type":"string"}}],` +
				`"requestBody":` + content("application/json", `{"type":"object"}`) + `,"responses":{"200":{"description":"ok"}}}`},
	})
}

func TestConvert2Operation(t *testing.T) {
	t.Parallel()
	objBody := `{"content":{"application/json":{"schema":{"type":"object"}}},"x-salescompel-body-name":"b"}`
	ok := `"responses":{"200":{"description":"ok"}}`
	runFragments(t, []fragmentCase{
		{"operation keys",
			pathDoc("", "post", `{tags: [t], summary: s, description: d, externalDocs: {url: /d}, operationId: op, `+
				`consumes: [application/json], produces: [application/json], schemes: [https], `+
				`parameters: [{name: b, in: body, schema: {type: object}}], `+okResponses+`, deprecated: true, security: [{k: []}], x-op: 1}`),
			"/paths/~1a/post",
			`{"tags":["t"],"summary":"s","description":"d","externalDocs":{"url":"/d"},"operationId":"op",` +
				`"requestBody":` + objBody + `,` + ok + `,"deprecated":true,"security":[{"k":[]}],"x-op":1}`},
		{"path-level parameters",
			v2("paths:\n  /a:\n    parameters: [{name: id, in: query, type: string}, {name: b, in: body, schema: {type: object}}]\n" +
				"    post: {parameters: [{name: id, in: query, type: integer}], " + okResponses + "}\n" +
				"    put: {" + okResponses + "}\n    x-p: 1\n"),
			"/paths/~1a",
			`{"parameters":[{"name":"id","in":"query","schema":{"type":"string"}}],` +
				`"post":{"parameters":[{"name":"id","in":"query","schema":{"type":"integer"}}],"requestBody":` + objBody + `,` + ok + `},` +
				`"put":{"requestBody":` + objBody + `,` + ok + `},"x-p":1}`},
		{"operation body overrides the path's",
			v2("paths:\n  /a:\n    parameters: [{name: b, in: body, schema: {type: object}}]\n" +
				"    post: {parameters: [{name: b, in: body, schema: {type: string}}], " + okResponses + "}\n"),
			"/paths/~1a",
			`{"post":{"requestBody":{"content":{"text/plain":{"schema":{"type":"string"}}},"x-salescompel-body-name":"b"},` + ok + `}}`},
	})
}

func TestConvert2Form(t *testing.T) {
	t.Parallel()
	const rb = "/paths/~1a/post/requestBody"
	form := func(schema string) string {
		return `{"content":{"application/x-www-form-urlencoded":{"schema":` + schema + `}}}`
	}
	runFragments(t, []fragmentCase{
		{"urlencoded with encoding",
			postDoc("", `consumes: [application/x-www-form-urlencoded], parameters: [{name: a, in: formData, type: string, required: true}, `+
				`{name: b, in: formData, type: array, items: {type: integer}, collectionFormat: multi}, `+
				`{name: c, in: formData, type: array, items: {type: string}}]`), rb,
			`{"required":true,"content":{"application/x-www-form-urlencoded":{"schema":{"type":"object","properties":{` +
				`"a":{"type":"string"},"b":{"type":"array","items":{"type":"integer"}},"c":{"type":"array","items":{"type":"string"}}},` +
				`"required":["a"]},"encoding":{"b":{"style":"form","explode":true},"c":{"style":"form","explode":false}}}}}`},
		{"no consumes", postDoc("", `parameters: [{name: a, in: formData, type: string, maxLength: 5}]`), rb,
			form(`{"type":"object","properties":{"a":{"type":"string","maxLength":5}}}`)},
		{"multipart beside urlencoded",
			postDoc("", `consumes: [multipart/form-data, application/x-www-form-urlencoded], parameters: [{name: a, in: formData, type: string}]`), rb,
			form(`{"type":"object","properties":{"a":{"type":"string"}}}`)},
		{"other consumes", postDoc("consumes: [application/json]\n", `parameters: [{name: a, in: formData, type: string}]`), rb,
			form(`{"type":"object","properties":{"a":{"type":"string"}}}`)},
		{"by reference",
			postDoc("parameters:\n  F: {name: f, in: formData, type: string}\n  Q: {name: q, in: query, type: string}\n",
				`parameters: [{$ref: '#/parameters/F'}, {$ref: '#/parameters/Q'}]`), "/paths/~1a/post",
			`{"parameters":[{"$ref":"#/components/parameters/Q"}],"requestBody":` +
				form(`{"type":"object","properties":{"f":{"type":"string"}}}`) + `,"responses":{"200":{"description":"ok"}}}`},
		{"component form parameter not emitted",
			postDoc("parameters:\n  F: {name: f, in: formData, type: string}\n  Q: {name: q, in: query, type: string}\n",
				`parameters: [{$ref: '#/parameters/F'}, {$ref: '#/parameters/Q'}]`), "/components",
			`{"parameters":{"Q":{"name":"q","in":"query","schema":{"type":"string"}}}}`},
		// The path's parameters that the operation does not override come
		// first, then the operation's.
		{"path level overridden",
			v2("paths:\n  /a:\n    parameters: [{name: f, in: formData, type: string}, {name: g, in: formData, type: boolean}]\n" +
				"    post: {parameters: [{name: f, in: formData, type: integer}], " + okResponses + "}\n"), rb,
			form(`{"type":"object","properties":{"g":{"type":"boolean"},"f":{"type":"integer"}}}`)},
	})

	runBlockers(t, []blockerCase{
		{"multipart only", postDoc("", `consumes: [multipart/form-data], parameters: [{name: a, in: formData, type: string}]`),
			[]Blocker{{Code: CodeBinary, Pointer: "/paths/~1a/post/consumes"}}},
		{"multipart only in the document", postDoc("consumes: [multipart/form-data]\n", `parameters: [{name: a, in: formData, type: string}]`),
			[]Blocker{{Code: CodeBinary, Pointer: "/consumes"}}},
		{"file", postDoc("", `consumes: [application/x-www-form-urlencoded], parameters: [{name: f, in: formData, type: file}]`),
			[]Blocker{{Code: CodeBinary, Pointer: "/paths/~1a/post/parameters/0/type"}}},
		{"file by reference", postDoc("parameters:\n  F: {name: f, in: formData, type: file}\n", `parameters: [{$ref: '#/parameters/F'}]`),
			[]Blocker{{Code: CodeBinary, Pointer: "/parameters/F/type"}}},
		{"body and form", postDoc("", `parameters: [{name: b, in: body, schema: {type: object}}, {name: f, in: formData, type: string}]`),
			[]Blocker{{Code: CodeKeyword, Pointer: "/paths/~1a/post"}}},
	})
}
