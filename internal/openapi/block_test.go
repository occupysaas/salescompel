package openapi

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// The blocker table: one small document per construct the common pass
// refuses, in 2.0 where 2.0 can express it, in 3.0 and in native 3.2, each
// converted as YAML and as JSON. Each gives exactly its one code at its
// pointer in the converted 3.2 document. The documents with code "" show
// what is not refused.

func TestBlockSchemas(t *testing.T) {
	t.Parallel()
	var docs []blockDoc
	schema := func(name string, code Code, pointer, s string) {
		docs = append(docs, in3x(name, code, pointer, func(c converter) string { return c.schemaDoc(s) })...)
	}
	schema("allOf", CodeComposition, bx+"/allOf", `{allOf: [{type: object}, {$ref: '#/components/schemas/Y'}]}`)
	schema("allOf beside a type", CodeComposition, bx+"/allOf", `{type: object, allOf: [{type: object}]}`)
	schema("oneOf", CodeComposition, bx+"/oneOf", `{oneOf: [{type: string}, {type: integer}]}`)
	schema("anyOf", CodeComposition, bx+"/anyOf", `{anyOf: [{type: string}, {type: integer}]}`)
	// An untyped schema blocked as composition or not is not also any-type.
	schema("anyOf in a property", CodeComposition, bx+"/properties/p/anyOf",
		`{type: object, properties: {p: {anyOf: [{type: string}, {type: integer}]}}}`)
	schema("discriminator", CodeDiscriminator, bx+"/discriminator",
		`{type: object, properties: {kind: {type: string}}, discriminator: {propertyName: kind}}`)
	schema("not", CodeNot, bx+"/not", `{type: string, not: {type: string, enum: [a]}}`)
	schema("not without a type", CodeNot, bx+"/not", `{not: {type: string}}`)
	schema("binary format", CodeBinary, bx+"/format", `{type: string, format: binary}`)
	schema("binary items", CodeBinary, bx+"/items/format", `{type: array, items: {type: string, format: binary}}`)
	schema("empty schema", CodeAnyType, bx, `{}`)
	schema("description only", CodeAnyType, bx, `{description: d}`)
	schema("untyped property", CodeAnyType, bx+"/properties/p", `{type: object, properties: {p: {description: d}}}`)
	schema("untyped items", CodeAnyType, bx+"/items", `{type: array, items: {}}`)
	schema("additionalProperties true", "", "", `{type: object, additionalProperties: true}`)
	schema("additionalProperties empty", "", "", `{type: object, additionalProperties: {}}`)
	schema("reference to a typed schema", "", "", `{$ref: '#/components/schemas/Y'}`)
	schema("property by reference", "", "", `{type: object, properties: {p: {$ref: '#/components/schemas/Y'}}}`)
	schema("other string format", "", "", `{type: string, format: byte}`)
	schema("misspelt type", CodeKeyword, bx+"/type", `{type: strin}`)
	schema("type file", CodeKeyword, bx+"/properties/p/type", `{type: object, properties: {p: {type: file}}}`)
	schema("unknown items type", CodeKeyword, bx+"/items/type", `{type: array, items: {type: strng}}`)
	docs = append(docs, in3x("recursive schema", "", "", func(c converter) string {
		return c.doc("paths: {}\ncomponents:\n  schemas:\n    N: {type: object, properties: {next: {$ref: '#/components/schemas/N'}, " +
			"all: {type: array, items: {$ref: '#/components/schemas/N'}}}}\n")
	})...)
	docs = append(docs, in3x("chain of references", "", "", func(c converter) string {
		return c.doc("paths:\n  /a:\n    get: {parameters: [{name: q, in: query, schema: {$ref: '#/components/schemas/A'}}], " + okResponses + "}\n" +
			"components:\n  schemas:\n    A: {$ref: '#/components/schemas/B'}\n    B: {$ref: '#/components/schemas/C'}\n    C: {type: integer}\n")
	})...)
	docs = append(docs,
		blockDoc{"3.0 nullable type", conv30.schemaDoc(`{type: string, nullable: true}`), "", "", nil},
		blockDoc{"3.2 type with null", conv32.schemaDoc(`{type: [string, "null"]}`), "", "", nil},
		// Native 3.2 refuses a type that is not a name in its converter.
		blockDoc{"3.0 type not a name", conv30.schemaDoc(`{type: 42}`), CodeKeyword, bx + "/type", nil},
		blockDoc{"2.0 misspelt type", defs2(`{type: strin}`), CodeKeyword, bx + "/type", nil},
		blockDoc{"2.0 allOf", defs2(`{allOf: [{type: object}, {$ref: '#/definitions/Y'}]}`), CodeComposition, bx + "/allOf", nil},
		blockDoc{"2.0 allOf in a property", defs2(`{type: object, properties: {p: {allOf: [{$ref: '#/definitions/Y'}]}}}`),
			CodeComposition, bx + "/properties/p/allOf", nil},
		blockDoc{"2.0 discriminator", defs2(`{type: object, discriminator: kind, required: [kind], properties: {kind: {type: string}}}`),
			CodeDiscriminator, bx + "/discriminator", nil},
		blockDoc{"2.0 binary format", defs2(`{type: string, format: binary}`), CodeBinary, bx + "/format", nil},
		// type file becomes format binary in the converted document only.
		blockDoc{"2.0 file response", pathDoc("", "get", `{produces: [application/json], responses: {"200": {description: ok, schema: {type: file}}}}`),
			CodeBinary, bget + "/responses/200/content/application~1json/schema/format", nil},
		blockDoc{"2.0 empty schema", defs2(`{}`), CodeAnyType, bx, nil},
		blockDoc{"2.0 untyped property", defs2(`{type: object, properties: {p: {description: d}}}`), CodeAnyType, bx + "/properties/p", nil},
		blockDoc{"2.0 additionalProperties true", defs2(`{type: object, additionalProperties: true}`), "", "", nil},
		blockDoc{"2.0 additionalProperties empty", defs2(`{type: object, additionalProperties: {}}`), "", "", nil},
		blockDoc{"2.0 nullable", defs2(`{type: string, x-nullable: true}`), "", "", nil},
		blockDoc{"2.0 recursive schema", v2("definitions:\n  N: {type: object, properties: {next: {$ref: '#/definitions/N'}}}\npaths: {}\n"),
			"", "", nil},
	)
	runBlockDocs(t, docs)
}

func TestBlockOperations(t *testing.T) {
	t.Parallel()
	const callback = `{"{$request.body#/url}": {post: {` + okResponses + `}}}`
	jsonBody := func(schema string) string { return reqBody("application/json", schema) }
	var docs []blockDoc
	op := func(name string, code Code, pointer, method, spec string) {
		docs = append(docs, in3x(name, code, pointer, func(c converter) string { return c.opDoc("", method, spec) })...)
	}
	op("operation callbacks", CodeCallback, bpost+"/callbacks", "post", `{callbacks: {cb: `+callback+`}, `+okResponses+`}`)
	op("cookie parameter", CodeCookieParameter, bget+"/parameters/0", "get",
		`{parameters: [{name: c, in: cookie, schema: {type: string}}], `+okResponses+`}`)
	op("GET with a body", CodeGetBody, bget+"/requestBody", "get", `{`+jsonBody(`{type: object}`)+`, `+okResponses+`}`)
	op("DELETE with a body", "", "", "delete", `{`+jsonBody(`{type: object}`)+`, `+okResponses+`}`)
	op("POST with a body", "", "", "post", `{`+jsonBody(`{type: object}`)+`, `+okResponses+`}`)
	op("untyped parameter schema", CodeAnyType, bget+"/parameters/0/schema", "get",
		`{parameters: [{name: q, in: query, schema: {description: d}}], `+okResponses+`}`)
	op("untyped request schema", CodeAnyType, bpost+"/requestBody/content/application~1json/schema", "post",
		`{`+jsonBody(`{description: d}`)+`, `+okResponses+`}`)
	op("untyped response schema", CodeAnyType, bget+"/responses/200/content/application~1json/schema", "get",
		`{`+respBody("application/json", `{}`)+`}`)
	docs = append(docs, in3x("component callback", CodeCallback, "/components/callbacks/CB", func(c converter) string {
		return c.doc("paths: {}\ncomponents:\n  callbacks:\n    CB: " + callback + "\n")
	})...)
	docs = append(docs, in3x("cookie parameter on a path item", CodeCookieParameter, "/paths/~1a/parameters/0", func(c converter) string {
		return c.doc("paths:\n  /a:\n    parameters: [{name: c, in: cookie, schema: {type: string}}]\n    get: {" + okResponses + "}\n")
	})...)
	docs = append(docs, in3x("cookie parameter in components", CodeCookieParameter, "/components/parameters/C", func(c converter) string {
		return c.doc("paths: {}\ncomponents:\n  parameters:\n    C: {name: c, in: cookie, schema: {type: string}}\n")
	})...)
	consumes := "consumes: [application/json]\n"
	body := `{name: b, in: body, schema: {type: object}}`
	docs = append(docs,
		blockDoc{"2.0 GET with a body", pathDoc(consumes, "get", `{parameters: [`+body+`], `+okResponses+`}`), CodeGetBody, bget + "/requestBody", nil},
		// The body comes from the path item: the source pointer is elsewhere.
		blockDoc{"2.0 GET with a body of the path", v2(consumes + "paths:\n  /a:\n    parameters: [" + body + "]\n    get: {" + okResponses + "}\n"),
			CodeGetBody, bget + "/requestBody", nil},
		blockDoc{"2.0 DELETE with a body", pathDoc(consumes, "delete", `{parameters: [`+body+`], `+okResponses+`}`), "", "", nil},
		blockDoc{"2.0 untyped body schema", pathDoc(consumes, "post", `{parameters: [{name: b, in: body, schema: {description: d}}], `+okResponses+`}`),
			CodeAnyType, bpost + "/requestBody/content/application~1json/schema", nil},
		blockDoc{"2.0 untyped response schema", pathDoc("produces: [application/json]\n", "get", `{responses: {"200": {description: ok, schema: {description: d}}}}`),
			CodeAnyType, bget + "/responses/200/content/application~1json/schema", nil},
		blockDoc{"2.0 parameter without a type", pathDoc("", "get", `{parameters: [{name: q, in: query}], `+okResponses+`}`),
			CodeAnyType, bget + "/parameters/0/schema", nil},
	)
	runBlockDocs(t, docs)
}

func TestBlockMediaTypes(t *testing.T) {
	t.Parallel()
	var docs []blockDoc
	request := func(name string, code Code, media string) {
		pointer := ""
		if code != "" {
			pointer = bpost + "/requestBody/content/" + escapeKey(strings.Trim(media, `"`))
		}
		docs = append(docs, in3x("request "+name, code, pointer, func(c converter) string {
			return c.opDoc("", "post", `{`+reqBody(media, `{type: object}`)+`, `+okResponses+`}`)
		})...)
	}
	response := func(name string, code Code, media string) {
		pointer := ""
		if code != "" {
			pointer = bget + "/responses/200/content/" + escapeKey(strings.Trim(media, `"`))
		}
		docs = append(docs, in3x("response "+name, code, pointer, func(c converter) string {
			return c.opDoc("", "get", `{`+respBody(media, `{type: object}`)+`}`)
		})...)
	}
	request("octet-stream", CodeBinary, "application/octet-stream")
	response("octet-stream", CodeBinary, "application/octet-stream")
	request("xml", CodeMediaType, "application/xml")
	response("html", CodeMediaType, "text/html")
	request("any", CodeMediaType, `"*/*"`)
	request("multipart", CodeMediaType, "multipart/form-data")
	request("json", "", "application/json")
	request("json with a charset", "", `"application/json; charset=utf-8"`)
	response("json in capitals", "", "Application/JSON")
	request("json suffix", "", "application/vnd.api+json")
	response("problem json", "", "application/problem+json")
	request("text", "", "text/plain")
	response("text with a charset", "", `"TEXT/PLAIN;charset=UTF-8"`)
	request("form", "", "application/x-www-form-urlencoded")
	docs = append(docs, in3x("components response xml", CodeMediaType, "/components/responses/R/content/application~1xml", func(c converter) string {
		return c.doc("paths: {}\ncomponents:\n  responses:\n    R: {description: ok, content: {application/xml: {schema: {type: object}}}}\n")
	})...)
	docs = append(docs, in3x("components request body xml", CodeMediaType, "/components/requestBodies/RB/content/application~1xml", func(c converter) string {
		return c.doc("paths: {}\ncomponents:\n  requestBodies:\n    RB: {content: {application/xml: {schema: {type: object}}}}\n")
	})...)
	body := `{parameters: [{name: b, in: body, schema: {type: object}}], ` + okResponses + `}`
	resp := `{responses: {"200": {description: ok, schema: {type: object}}}}`
	docs = append(docs,
		blockDoc{"2.0 consumes octet-stream", pathDoc("consumes: [application/octet-stream]\n", "post", body),
			CodeBinary, bpost + "/requestBody/content/application~1octet-stream", nil},
		blockDoc{"2.0 produces octet-stream", pathDoc("produces: [application/octet-stream]\n", "get", resp),
			CodeBinary, bget + "/responses/200/content/application~1octet-stream", nil},
		blockDoc{"2.0 consumes xml", pathDoc("consumes: [application/xml]\n", "post", body),
			CodeMediaType, bpost + "/requestBody/content/application~1xml", nil},
		blockDoc{"2.0 produces html", pathDoc("produces: [text/html]\n", "get", resp),
			CodeMediaType, bget + "/responses/200/content/text~1html", nil},
		blockDoc{"2.0 consumes json suffix", pathDoc("consumes: [application/vnd.api+json]\n", "post", body), "", "", nil},
	)
	runBlockDocs(t, docs)
}

func TestBlockServiceBinding(t *testing.T) {
	t.Parallel()
	var docs []blockDoc
	request := func(name string, code Code, media string, binding map[string]string) {
		pointer := ""
		if code != "" {
			pointer = bpost + "/requestBody/content/" + escapeKey(strings.Trim(media, `"`))
		}
		docs = append(docs, in3xBound(name, code, pointer, binding, func(c converter) string {
			return c.opDoc("", "post", `{`+reqBody(media, `{type: object}`)+`, `+okResponses+`}`)
		})...)
	}
	request("xml mapped to json", "", "application/xml", map[string]string{"application/xml": "application/json"})
	request("mapped with parameters and case", "", `"Application/XML; charset=utf-8"`, map[string]string{"application/xml": "text/plain"})
	request("binding key in capitals", "", "application/xml", map[string]string{"APPLICATION/XML": "application/x-www-form-urlencoded"})
	request("any mapped", "", `"*/*"`, map[string]string{"*/*": "application/json"})
	request("multipart mapped", "", "multipart/form-data", map[string]string{"multipart/form-data": "application/x-www-form-urlencoded"})
	request("mapped to an unsupported type", CodeMediaType, "application/xml", map[string]string{"application/xml": "application/pdf"})
	request("binding for another type", CodeMediaType, "application/xml", map[string]string{"application/yaml": "application/json"})
	docs = append(docs, in3xBound("response mapped", "", "", map[string]string{"text/csv": "text/plain"}, func(c converter) string {
		return c.opDoc("", "get", `{`+respBody("text/csv", `{type: string}`)+`}`)
	})...)
	body := `{parameters: [{name: b, in: body, schema: {type: object}}], ` + okResponses + `}`
	xml := pathDoc("consumes: [application/xml]\n", "post", body)
	docs = append(docs,
		blockDoc{"2.0 xml mapped to json", xml, "", "", map[string]string{"application/xml": "application/json"}},
		blockDoc{"2.0 xml mapped to pdf", xml, CodeMediaType, bpost + "/requestBody/content/application~1xml", map[string]string{"application/xml": "application/pdf"}},
	)
	runBlockDocs(t, docs)
}

// TestBlockReachOfRules checks three rules of reach: an untyped schema that
// references point to is refused once, at itself; a binding never lifts
// application/octet-stream; nothing inside a refused keyword is walked.
func TestBlockReachOfRules(t *testing.T) {
	t.Parallel()
	toX := `{$ref: '#/components/schemas/X'}`
	octet := map[string]string{"application/octet-stream": "application/json"}
	inner := `{"{$request.body#/url}": {get: {parameters: [{name: c, in: cookie, schema: {}}], ` +
		`requestBody: {content: {application/xml: {schema: {}}}}, ` + okResponses + `}}}`
	var docs []blockDoc
	docs = append(docs, in3x("references to an untyped schema", CodeAnyType, bx, func(c converter) string {
		return c.doc("paths:\n  /a:\n    get: {parameters: [{name: q, in: query, schema: " + toX + "}], " + okResponses + "}\n" +
			"components:\n  schemas:\n    X: {description: d}\n    A: " + toX + "\n" +
			"    Z: {type: object, properties: {p: " + toX + ", r: {$ref: '#/components/schemas/A'}}}\n")
	})...)
	docs = append(docs, in3xBound("octet-stream mapped", CodeBinary, bpost+"/requestBody/content/application~1octet-stream", octet,
		func(c converter) string {
			return c.opDoc("", "post", `{`+reqBody("application/octet-stream", `{type: string}`)+`, `+okResponses+`}`)
		})...)
	docs = append(docs, in3x("inside allOf", CodeComposition, bx+"/allOf", func(c converter) string {
		return c.schemaDoc(`{allOf: [{description: d}, {type: string, format: binary}, {type: object, discriminator: {propertyName: k}}]}`)
	})...)
	docs = append(docs, in3x("inside not", CodeNot, bx+"/not", func(c converter) string {
		return c.schemaDoc(`{type: string, not: {format: binary, oneOf: [{}]}}`)
	})...)
	docs = append(docs, in3x("inside a callback", CodeCallback, bpost+"/callbacks", func(c converter) string {
		return c.opDoc("", "post", `{callbacks: {cb: `+inner+`}, `+okResponses+`}`)
	})...)
	docs = append(docs, in3x("inside a component callback", CodeCallback, "/components/callbacks/CB", func(c converter) string {
		return c.doc("paths: {}\ncomponents:\n  callbacks:\n    CB: " + inner + "\n")
	})...)
	docs = append(docs,
		blockDoc{"2.0 references to an untyped schema", v2("definitions:\n  X: {description: d}\n" +
			"  Z: {type: object, properties: {p: {$ref: '#/definitions/X'}, q: {type: array, items: {$ref: '#/definitions/X'}}}}\npaths: {}\n"),
			CodeAnyType, bx, nil},
		blockDoc{"2.0 octet-stream mapped", pathDoc("consumes: [application/octet-stream]\n", "post",
			`{parameters: [{name: b, in: body, schema: {type: string}}], `+okResponses+`}`),
			CodeBinary, bpost + "/requestBody/content/application~1octet-stream", octet},
	)
	runBlockDocs(t, docs)
}

// headerDoc is a document with header parameters, the pointers in the
// converted document of the reserved ones, each one warning, and the names
// of the parameters left in the Document, sorted.
type headerDoc struct {
	name, src string
	warnings  []string
	names     []string
}

func TestReservedHeaderParameters(t *testing.T) {
	t.Parallel()
	str := "schema: {type: string}"
	var docs []headerDoc
	for _, c := range []converter{conv30, conv32} {
		h := func(name string) string { return "{name: " + name + ", in: header, " + str + "}" }
		docs = append(docs,
			headerDoc{c.family + " operation", c.opDoc("", "get", `{parameters: [`+h("Accept")+`, {name: q, in: query, `+str+`}], `+okResponses+`}`),
				[]string{bget + "/parameters/0"}, []string{"q"}},
			headerDoc{c.family + " any case", c.opDoc("", "get", `{parameters: [`+h("content-type")+`, `+h("X-Trace")+`, `+h("AUTHORIZATION")+`], `+okResponses+`}`),
				[]string{bget + "/parameters/0", bget + "/parameters/2"}, []string{"X-Trace"}},
			headerDoc{c.family + " path item", c.doc("paths:\n  /a:\n    parameters: [" + h("Authorization") + ", {name: id, in: query, " + str + "}]\n" +
				"    get: {" + okResponses + "}\n"),
				[]string{"/paths/~1a/parameters/0"}, []string{"id"}},
			headerDoc{c.family + " components", c.doc("paths: {}\ncomponents:\n  parameters:\n    Auth: " + h("Content-Type") +
				"\n    Q: {name: q, in: query, " + str + "}\n"),
				[]string{"/components/parameters/Auth"}, []string{"q"}},
			headerDoc{c.family + " not a header", c.opDoc("", "get", `{parameters: [{name: Accept, in: query, `+str+`}, `+h("Accept-Language")+`], `+okResponses+`}`),
				nil, []string{"Accept", "Accept-Language"}},
		)
	}
	docs = append(docs,
		headerDoc{"2.0 operation", pathDoc("", "get", `{parameters: [{name: Accept, in: header, type: string}, {name: q, in: query, type: string}], `+okResponses+`}`),
			[]string{bget + "/parameters/0"}, []string{"q"}},
		// The body parameter leaves the list: the header is at index 1 in the
		// source and at index 0 in the converted document.
		headerDoc{"2.0 after a body", pathDoc("", "post", `{parameters: [{name: b, in: body, schema: {type: object}}, `+
			`{name: authorization, in: header, type: string}], `+okResponses+`}`),
			[]string{bpost + "/parameters/0"}, nil},
		headerDoc{"2.0 path item", v2("paths:\n  /a:\n    parameters: [{name: Content-Type, in: header, type: string}]\n    get: {" + okResponses + "}\n"),
			[]string{"/paths/~1a/parameters/0"}, nil},
		headerDoc{"2.0 components", v2("parameters:\n  Auth: {name: ACCEPT, in: header, type: string}\n  Q: {name: q, in: query, type: string}\npaths: {}\n"),
			[]string{"/components/parameters/Auth"}, []string{"q"}},
		headerDoc{"2.0 not a header", pathDoc("", "get", `{parameters: [{name: Accept, in: query, type: string}], `+okResponses+`}`),
			nil, []string{"Accept"}},
	)
	for _, d := range docs {
		t.Run(d.name, func(t *testing.T) {
			t.Parallel()
			for _, f := range inFormats(t, d.src) {
				res, out := convertResult(t, f.src, Options{})
				wantBlockers(t, f.format, res.Blockers, nil)
				if got := warningPointers(t, res.Warnings, "reserved-header"); !slices.Equal(got, d.warnings) {
					t.Errorf("%s: reserved-header warnings at %q, want %q", f.format, got, d.warnings)
				}
				if got := paramNamesIn(out); !slices.Equal(got, d.names) {
					t.Errorf("%s: parameters left %q, want %q", f.format, got, d.names)
				}
				if strings.HasSuffix(d.name, " components") && findAt(out, "/components/parameters/Auth") != nil {
					t.Errorf("%s: the reserved component is still in the Document", f.format)
				}
			}
		})
	}
}

// TestReservedHeaderWarningsCap checks that warnings are capped as notes
// are: 1000, then one last entry that counts the rest.
func TestReservedHeaderWarningsCap(t *testing.T) {
	t.Parallel()
	var b strings.Builder
	b.WriteString(header30 + "paths:\n")
	for i := 0; i < 1100; i++ {
		fmt.Fprintf(&b, "  /p%d: {get: {parameters: [{name: Accept, in: header, schema: {type: string}}], %s}}\n", i, okResponses)
	}
	res, out := convertResult(t, b.String(), Options{})
	if len(res.Warnings) != 1001 {
		t.Fatalf("%d warnings, want 1000 and the truncation entry", len(res.Warnings))
	}
	for i, w := range res.Warnings[:1000] {
		if w.Code != "reserved-header" {
			t.Fatalf("warning %d has code %q", i, w.Code)
		}
	}
	if last := res.Warnings[1000]; last.Code != "warnings-truncated" || last.Pointer != "" || last.Text == "" {
		t.Errorf("last warning %+v, want code warnings-truncated at the root with a text", last)
	}
	if names := paramNamesIn(out); len(names) > 0 {
		t.Errorf("parameters left: %q", names)
	}
}

// TestBlockersNeverDropSilently checks that every blocker of a document is
// reported once: two of the common pass, and one of conversion beside one of
// the common pass, each marked with the document its pointer is in.
func TestBlockersNeverDropSilently(t *testing.T) {
	t.Parallel()
	type twoCase struct {
		name, src string
		want      []Blocker
	}
	var cases []twoCase
	for _, c := range []converter{conv30, conv32} {
		cases = append(cases,
			twoCase{c.family + " two in one operation", c.opDoc("", "get", `{parameters: [{name: c, in: cookie, schema: {type: string}}], `+
				reqBody("application/json", `{type: object}`)+`, `+okResponses+`}`),
				[]Blocker{{Code: CodeCookieParameter, Pointer: bget + "/parameters/0", Document: true}, {Code: CodeGetBody, Pointer: bget + "/requestBody", Document: true}}},
			twoCase{c.family + " one code twice", c.doc("paths: {}\ncomponents:\n  schemas:\n    X: {allOf: [{type: object}]}\n    Z: {oneOf: [{type: string}]}\n"),
				[]Blocker{{Code: CodeComposition, Pointer: bx + "/allOf", Document: true}, {Code: CodeComposition, Pointer: "/components/schemas/Z/oneOf", Document: true}}},
			twoCase{c.family + " conversion and common pass", c.doc("servers: [{url: '/{v}', variables: {v: {default: a}}}]\npaths: {}\n" +
				"components:\n  schemas:\n    X: {allOf: [{type: object}]}\n"),
				[]Blocker{{Code: CodeServerVariable, Pointer: "/servers/0/url"}, {Code: CodeComposition, Pointer: bx + "/allOf", Document: true}}},
		)
	}
	cases = append(cases,
		twoCase{"3.2 keyword and not", conv32.doc("paths: {}\ncomponents:\n  schemas:\n    X: {type: string, const: a}\n    Z: {not: {type: string}}\n"),
			[]Blocker{{Code: CodeKeyword, Pointer: bx + "/const"}, {Code: CodeNot, Pointer: "/components/schemas/Z/not", Document: true}}},
		twoCase{"2.0 collection format and GET body", pathDoc("consumes: [application/json]\n", "get",
			`{parameters: [{name: q, in: query, type: array, items: {type: string}, collectionFormat: tsv}, {name: b, in: body, schema: {type: object}}], `+
				okResponses+`}`),
			[]Blocker{{Code: CodeCollectionFormat, Pointer: bget + "/parameters/0/collectionFormat"}, {Code: CodeGetBody, Pointer: bget + "/requestBody", Document: true}}},
		twoCase{"2.0 binary in both passes", v2("definitions:\n  X: {type: string, format: binary}\npaths:\n  /a:\n    post: " +
			"{consumes: [application/x-www-form-urlencoded], parameters: [{name: f, in: formData, type: file}], " + okResponses + "}\n"),
			[]Blocker{{Code: CodeBinary, Pointer: bpost + "/parameters/0/type"}, {Code: CodeBinary, Pointer: bx + "/format", Document: true}}},
	)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			for _, f := range inFormats(t, tc.src) {
				res, out := convertResult(t, f.src, Options{})
				wantBlockers(t, f.format, res.Blockers, tc.want)
				for _, b := range tc.want {
					if b.Document && findAt(out, b.Pointer) != nil {
						t.Errorf("%s: the blocked place %q is still in the Document", f.format, b.Pointer)
					}
				}
			}
		})
	}
}
