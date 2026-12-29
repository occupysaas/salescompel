package openapi

import (
	"fmt"
	"strings"
	"testing"
)

func TestConvert2Document(t *testing.T) {
	t.Parallel()
	const info = `"info":{"title":"t","version":"1"}`
	runFragments(t, []fragmentCase{
		{"servers from basePath", v2("basePath: /v1\npaths: {}\n"), "",
			`{"openapi":"3.2.0",` + info + `,"servers":[{"url":"/v1"}],"paths":{}}`},
		{"no basePath", v2("paths: {}\n"), "",
			`{"openapi":"3.2.0",` + info + `,"servers":[{"url":"/"}],"paths":{}}`},
		{"host and schemes kept", v2("host: api.example.com\nbasePath: /v1\nschemes: [https, http]\npaths: {}\n"), "",
			`{"openapi":"3.2.0",` + info + `,"servers":[{"url":"/v1","x-salescompel-source-host":` +
				`{"host":"api.example.com","schemes":["https","http"]}}],"paths":{}}`},
		{"host only", v2("host: api.example.com\npaths: {}\n"), "/servers",
			`[{"url":"/","x-salescompel-source-host":{"host":"api.example.com"}}]`},
		{"schemes only", v2("schemes: [https]\npaths: {}\n"), "/servers",
			`[{"url":"/","x-salescompel-source-host":{"schemes":["https"]}}]`},
		{"top-level order",
			"swagger: \"2.0\"\nx-top: 1\ninfo: {title: t, version: \"1\"}\ntags: [{name: a, description: d}]\n" +
				"consumes: [application/json]\nproduces: [application/json]\npaths: {}\nsecurity: [{k: []}]\n" +
				"externalDocs: {url: /docs}\nx-end: true\n", "",
			`{"openapi":"3.2.0",` + info + `,"servers":[{"url":"/"}],"x-top":1,"tags":[{"name":"a","description":"d"}],` +
				`"paths":{},"security":[{"k":[]}],"externalDocs":{"url":"/docs"},"x-end":true}`},
		{"info first when written last", "swagger: \"2.0\"\npaths: {}\ninfo: {title: t, version: \"1\"}\n", "",
			`{"openapi":"3.2.0",` + info + `,"servers":[{"url":"/"}],"paths":{}}`},
	})
}

// componentsDoc uses every section that moves to components.
const componentsDoc = `swagger: "2.0"
info: {title: t, version: "1"}
consumes: [application/json]
produces: [application/json]
definitions:
  Pet: {type: object, properties: {tag: {$ref: '#/definitions/Tag'}, kids: {type: array, items: {$ref: '#/definitions/Pet'}}}}
  Tag: {type: string}
parameters:
  Limit: {name: limit, in: query, type: integer}
  Body: {name: pet, in: body, schema: {$ref: '#/definitions/Pet'}}
responses:
  Ok: {description: ok, schema: {$ref: '#/definitions/Pet'}}
securityDefinitions:
  key: {type: apiKey, name: X-Key, in: header}
paths:
  /pets:
    post:
      parameters: [{$ref: '#/parameters/Limit'}, {$ref: '#/parameters/Body'}]
      responses: {"200": {$ref: '#/responses/Ok'}}
`

func TestConvert2Components(t *testing.T) {
	t.Parallel()
	const pet = `{"$ref":"#/components/schemas/Pet"}`
	runFragments(t, []fragmentCase{
		{"every section", componentsDoc, "",
			`{"openapi":"3.2.0","info":{"title":"t","version":"1"},"servers":[{"url":"/"}],` +
				`"paths":{"/pets":{"post":{"parameters":[{"$ref":"#/components/parameters/Limit"}],` +
				`"requestBody":{"$ref":"#/components/requestBodies/Body"},` +
				`"responses":{"200":{"$ref":"#/components/responses/Ok"}}}}},` +
				`"components":{` +
				`"schemas":{"Pet":{"type":"object","properties":{"tag":{"$ref":"#/components/schemas/Tag"},` +
				`"kids":{"type":"array","items":` + pet + `}}},"Tag":{"type":"string"}},` +
				`"responses":{"Ok":{"description":"ok","content":{"application/json":{"schema":` + pet + `}}}},` +
				`"parameters":{"Limit":{"name":"limit","in":"query","schema":{"type":"integer"}}},` +
				`"requestBodies":{"Body":{"content":{"application/json":{"schema":` + pet + `}},"x-salescompel-body-name":"pet"}},` +
				`"securitySchemes":{"key":{"type":"apiKey","name":"X-Key","in":"header"}}}}`},
		{"reference into a definition",
			v2("definitions:\n  Pet: {type: object, properties: {n: {type: string}}}\n  X: {$ref: '#/definitions/Pet/properties/n'}\npaths: {}\n"),
			"/components/schemas/X", `{"$ref":"#/components/schemas/Pet/properties/n"}`},
		{"escaped definition name",
			v2("definitions:\n  a/b: {type: string}\n  X: {$ref: '#/definitions/a~1b'}\npaths: {}\n"),
			"/components/schemas/X", `{"$ref":"#/components/schemas/a~1b"}`},
		{"response defaults without produces",
			v2("responses:\n  Obj: {description: o, schema: {type: object}}\n  Str: {description: s, schema: {type: string}}\npaths: {}\n"),
			"/components/responses",
			`{"Obj":{"description":"o","content":{"application/json":{"schema":{"type":"object"}}}},` +
				`"Str":{"description":"s","content":{"text/plain":{"schema":{"type":"string"}}}}}`},
		{"request body default without consumes",
			v2("parameters:\n  B: {name: b, in: body, required: true, description: d, schema: {type: array, items: {type: string}}}\npaths: {}\n"),
			"/components/requestBodies/B",
			`{"description":"d","required":true,"content":{"application/json":{"schema":` +
				`{"type":"array","items":{"type":"string"}}}},"x-salescompel-body-name":"b"}`},
		{"security definitions unchanged",
			v2("securityDefinitions:\n  oauth: {type: oauth2, flow: implicit, authorizationUrl: /auth, scopes: {read: r}}\n  basic: {type: basic}\npaths: {}\n"),
			"/components",
			`{"securitySchemes":{"oauth":{"type":"oauth2","flow":"implicit","authorizationUrl":"/auth","scopes":{"read":"r"}},` +
				`"basic":{"type":"basic"}}}`},
	})
}

func TestConvert2RefTarget(t *testing.T) {
	t.Parallel()
	def := func(ref, extra string) string {
		return v2(extra + "definitions:\n  X: {$ref: '" + ref + "'}\npaths:\n  /a: {}\n")
	}
	// below returns a document whose definition X refers to ref, a place in
	// the definition Y.
	below := func(ref, y string) string {
		return v2("definitions:\n  X: {$ref: '" + ref + "'}\n  Y: " + y + "\npaths:\n  /a: {}\n")
	}
	at := []Blocker{{Code: CodeRefTarget, Pointer: "/definitions/X/$ref"}}
	runBlockers(t, []blockerCase{
		{"a path item", def("#/paths/~1a", ""), at},
		{"a keyword of a parameter", def("#/parameters/P/type", "parameters:\n  P: {name: p, in: query, type: string}\n"), at},
		{"the schema of a response", def("#/responses/R/schema", "responses:\n  R: {description: r, schema: {type: string}}\n"), at},
		{"the parameters section", def("#/parameters", "parameters:\n  P: {name: p, in: query, type: string}\n"), at},
		{"info", def("#/info", ""), at},
		{"a security definition", def("#/securityDefinitions/k", "securityDefinitions:\n  k: {type: basic}\n"), at},
		{"a path item by reference", v2("paths:\n  /a: {$ref: '#/paths/~1b'}\n  /b: {}\n"),
			[]Blocker{{Code: CodeRefTarget, Pointer: "/paths/~1a/$ref"}}},
		{"in an extension", v2("x-a: {$ref: '#/info'}\npaths: {}\n"), []Blocker{{Code: CodeRefTarget, Pointer: "/x-a/$ref"}}},
		// Below a definition only a schema may be named: not its example,
		// an extension or the properties map itself.
		{"a definition's example", below("#/definitions/Y/example", "{type: object, example: {type: string}}"), at},
		{"a definition's extension", below("#/definitions/Y/x-s", "{type: string, x-s: {type: file}}"), at},
		{"a definition's properties map", below("#/definitions/Y/properties", "{type: object, properties: {a: {type: string}}}"), at},
		// A schema inside not, allOf, anyOf or oneOf is refused with its
		// keyword and never walked by the block pass.
		{"a schema inside not", below("#/definitions/Y/properties/a/not", "{type: object, properties: {a: {not: {type: string}}}}"), at},
		{"a schema inside allOf", below("#/definitions/Y/properties/a/allOf/0", "{type: object, properties: {a: {allOf: [{type: string}]}}}"), at},
		{"a schema inside anyOf", below("#/definitions/Y/anyOf/0", "{anyOf: [{type: string}]}"), at},
		{"a schema inside oneOf", below("#/definitions/Y/oneOf/0", "{oneOf: [{type: string}]}"), at},
	})
	// A schema below a definition is kept.
	convertOK(t, below("#/definitions/Y/properties/a/items", "{type: object, properties: {a: {type: array, items: {type: string}}}}"))
}

func TestConvert2Blockers(t *testing.T) {
	t.Parallel()
	tsv := `{name: a, in: query, type: array, items: {type: string}, collectionFormat: tsv}`
	runBlockers(t, []blockerCase{
		{"two kinds", pathDoc("definitions:\n  X: {$ref: '#/info'}\n", "get", `{parameters: [`+tsv+`], `+okResponses+`}`),
			[]Blocker{
				{Code: CodeRefTarget, Pointer: "/definitions/X/$ref"},
				{Code: CodeCollectionFormat, Pointer: "/paths/~1a/get/parameters/0/collectionFormat"},
			}},
		{"two of one kind", pathDoc("", "get", `{parameters: [`+tsv+`, {name: b, in: path, required: true, `+
			`type: array, items: {type: string}, collectionFormat: multi}], `+okResponses+`}`),
			[]Blocker{
				{Code: CodeCollectionFormat, Pointer: "/paths/~1a/get/parameters/0/collectionFormat"},
				{Code: CodeCollectionFormat, Pointer: "/paths/~1a/get/parameters/1/collectionFormat"},
			}},
		// An unknown key that is not an extension is blocked and left out.
		{"unknown top-level key", v2("foo: 1\npaths: {}\n"), []Blocker{{Code: CodeKeyword, Pointer: "/foo"}}},
		{"unknown path item key", v2("paths:\n  /a: {foo: 1}\n"), []Blocker{{Code: CodeKeyword, Pointer: "/paths/~1a/foo"}}},
		{"unknown operation key", pathDoc("", "get", `{foo: 1, `+okResponses+`}`), []Blocker{{Code: CodeKeyword, Pointer: "/paths/~1a/get/foo"}}},
		{"unknown parameter key", getDoc(`[{name: q, in: query, type: string, example: 1}]`),
			[]Blocker{{Code: CodeKeyword, Pointer: "/paths/~1a/get/parameters/0/example"}}},
		{"unknown response key", pathDoc("", "get", `{responses: {"200": {description: ok, foo: 1}}}`),
			[]Blocker{{Code: CodeKeyword, Pointer: "/paths/~1a/get/responses/200/foo"}}},
	})
}

func TestConvert2Family(t *testing.T) {
	t.Parallel()
	for _, src := range []string{"openapi: 3.0.3\npaths: {}\n", "openapi: 3.2.0\npaths: {}\n"} {
		doc := readOK(t, src, DefaultLimits())
		out, notes, blockers, err := convert2(doc, DefaultLimits())
		if e := asError(t, err); e.Code != CodeVersion || e.Pointer != "" {
			t.Errorf("%s: got %q at %q, want %q at the root", doc.Version, e.Code, e.Pointer, CodeVersion)
		}
		if out != nil || notes != nil || blockers != nil {
			t.Errorf("%s: output, notes or blockers beside the error", doc.Version)
		}
	}
}

// notesDoc makes one note of each kind TestConvert2Notes looks for.
const notesDoc = `swagger: "2.0"
info: {title: t, version: "1"}
basePath: /v1
consumes: [application/json]
securityDefinitions: {k: {type: apiKey, name: X-Key, in: header}}
definitions:
  N: {type: integer, minimum: 0, exclusiveMinimum: true, x-nullable: true}
  V: {description: d, x-nullable: true}
  E: {type: integer, exclusiveMaximum: true}
parameters:
  B: {name: b, in: body, schema: {type: object}}
  F: {name: f, in: formData, type: string}
responses:
  R: {description: r}
paths:
  /a:
    post:
      schemes: [https]
      consumes: [application/xml]
      parameters:
        - {name: q, in: query, type: string}
        - {$ref: '#/parameters/B'}
      responses: {"200": {description: ok, schema: {type: string}}}
    put:
      parameters: [{$ref: '#/parameters/F'}]
      responses: {"200": {$ref: '#/responses/R'}}
`

func TestConvert2Notes(t *testing.T) {
	t.Parallel()
	_, notes := convertOK(t, notesDoc)
	want := []struct{ code, pointer string }{
		{"servers", "/basePath"},
		{"components", "/definitions"},
		{"components", "/parameters"},
		{"components", "/responses"},
		{"security-schemes", "/securityDefinitions"},
		{"exclusive-bound", "/definitions/N/exclusiveMinimum"},
		{"nullable", "/definitions/N/x-nullable"},
		{"nullable-no-type", "/definitions/V/x-nullable"},
		{"exclusive-bound", "/definitions/E/exclusiveMaximum"},
		{"request-body", "/parameters/B"},
		{"form-parameter-inlined", "/parameters/F"},
		{"operation-schemes", "/paths/~1a/post/schemes"},
		{"parameter-schema", "/paths/~1a/post/parameters/0"},
		{"request-body-inlined", "/paths/~1a/post/parameters/1"},
		{"response-content", "/paths/~1a/post/responses/200"},
		{"media-type-default", "/paths/~1a/post/responses/200"},
	}
	for _, w := range want {
		if !hasNote(notes, w.code, w.pointer) {
			t.Errorf("no note %q at %q", w.code, w.pointer)
		}
	}
	for _, n := range notes {
		if n.Code == "" || n.Text == "" {
			t.Errorf("note without code or text: %+v", n)
		}
	}
	_, notes = convertOK(t, v2("paths: {}\n"))
	if !hasNote(notes, "servers", "") {
		t.Errorf("no servers note at the root without basePath: %+v", notes)
	}
}

func TestConvert2NotesCap(t *testing.T) {
	t.Parallel()
	var b strings.Builder
	b.WriteString(header2 + "paths:\n  /a:\n    get:\n      parameters:\n")
	// One servers note and 1100 parameter-schema notes.
	for i := 0; i < 1100; i++ {
		fmt.Fprintf(&b, "        - {name: p%d, in: query, type: string}\n", i)
	}
	b.WriteString("      " + okResponses + "\n")
	_, notes := convertOK(t, b.String())
	if len(notes) != 1001 {
		t.Fatalf("%d notes, want 1000 and the truncation note", len(notes))
	}
	for i, n := range notes[:1000] {
		if n.Code == "notes-truncated" {
			t.Fatalf("note %d is the truncation note", i)
		}
	}
	if want := (Note{Code: "notes-truncated", Text: "101 more notes"}); notes[1000] != want {
		t.Errorf("last note %+v, want %+v", notes[1000], want)
	}
}

func TestConvert2NodeBudget(t *testing.T) {
	t.Parallel()
	// The body schema is written once and copied per media type, so the
	// output holds more nodes than the source.
	src := pathDoc("", "post", `{consumes: [application/json, application/xml, text/plain], parameters: [{name: b, in: body, `+
		`schema: {type: object, properties: {a: {type: string}, b: {type: integer}}}}], `+okResponses+`}`)
	doc, out, _, blockers, err := convert2Src(t, src, DefaultLimits())
	if err != nil || len(blockers) > 0 || out == nil {
		t.Fatalf("convert2: %v, blockers %v", err, blockers)
	}
	need := countTree(out)
	if need <= countTree(doc.Root) {
		t.Fatalf("output of %d nodes, want more than the source's %d", need, countTree(doc.Root))
	}
	budget := func(n int) Limits { return loweredLimits(func(l *Limits) { l.Nodes = n }) }
	got, _, _, err := convert2(doc, budget(need))
	if err != nil {
		t.Fatalf("budget %d: unexpected error %v", need, err)
	}
	if toJSON(got) != toJSON(out) {
		t.Errorf("budget %d: output differs", need)
	}
	for _, n := range []int{need - 1, countTree(doc.Root)} {
		got, notes, blockers, err := convert2(doc, budget(n))
		if e := asError(t, err); e.Code != CodeNodes {
			t.Errorf("budget %d: code %q, want %q", n, e.Code, CodeNodes)
		}
		if got != nil || notes != nil || blockers != nil {
			t.Errorf("budget %d: output, notes or blockers beside the error", n)
		}
	}
}

func TestConvert2NoValues(t *testing.T) {
	t.Parallel()
	// The marker is only ever a value, never a key.
	const m = "SECRETMARKER"
	src := `swagger: "2.0"
info: {title: ` + m + `, version: ` + m + `, description: ` + m + `}
host: ` + m + `.example
basePath: /` + m + `
schemes: [` + m + `]
definitions:
  N: {type: string, enum: [` + m + `], x-nullable: true, default: ` + m + `, example: ` + m + `}
  B: {type: integer, maximum: 7, exclusiveMaximum: true, description: ` + m + `}
paths:
  /a:
    post:
      summary: ` + m + `
      schemes: [` + m + `]
      parameters:
        - {name: ` + m + `1, in: ` + m + `, type: string}
        - {name: ` + m + `2, in: query, type: array, items: {type: string}, collectionFormat: ` + m + `, description: ` + m + `}
        - {name: ` + m + `3, in: formData, type: file, description: ` + m + `}
      responses:
        "200": {description: ` + m + `, schema: {$ref: '#/info/description'}}
        default: {description: ` + m + `, schema: {type: object, example: ` + m + `}}
`
	_, out, notes, blockers, err := convert2Src(t, src, DefaultLimits())
	if err != nil || out == nil {
		t.Fatalf("convert2: %v", err)
	}
	if len(notes) == 0 {
		t.Error("no notes")
	}
	for _, n := range notes {
		if strings.Contains(n.Code+n.Pointer+n.Text, m) {
			t.Errorf("note quotes the document: %+v", n)
		}
	}
	for _, b := range blockers {
		if strings.Contains(string(b.Code)+b.Pointer, m) {
			t.Errorf("blocker quotes the document: %+v", b)
		}
	}
	sortBlockers(blockers)
	want := []Blocker{
		{Code: CodeKeyword, Pointer: "/paths/~1a/post/parameters/0/in"},
		{Code: CodeCollectionFormat, Pointer: "/paths/~1a/post/parameters/1/collectionFormat"},
		{Code: CodeBinary, Pointer: "/paths/~1a/post/parameters/2/type"},
		{Code: CodeRefTarget, Pointer: "/paths/~1a/post/responses/200/schema/$ref"},
	}
	sortBlockers(want)
	if fmt.Sprint(blockers) != fmt.Sprint(want) {
		t.Errorf("blockers:\n got %v\nwant %v", blockers, want)
	}
}

// treeDoc is written in block style, so its nodes have distinct lines.
const treeDoc = `swagger: "2.0"
info:
  title: t
  version: "1"
paths:
  /a:
    get:
      parameters:
        - name: q
          in: query
          type: string
      responses:
        "200":
          description: ok
`

func TestConvert2Tree(t *testing.T) {
	t.Parallel()
	doc := readOK(t, treeDoc, DefaultLimits())
	before := toJSON(doc.Root)
	out, _, _, err := convert2(doc, DefaultLimits())
	if err != nil {
		t.Fatalf("convert2: unexpected error %v", err)
	}
	if toJSON(doc.Root) != before {
		t.Error("convert2 changed the source tree")
	}
	checkTree(t, out, "")
	if n := child(t, out, "openapi"); n.Line != 0 {
		t.Errorf("synthesized openapi: Line %d, want 0", n.Line)
	}
	if got, want := child(t, out, "info").Line, child(t, doc.Root, "info").Line; got != want || got == 0 {
		t.Errorf("info: Line %d, want %d", got, want)
	}
	moved := nodeAt(t, out, "/paths/~1a/get/parameters/0/schema/type")
	source := nodeAt(t, doc.Root, "/paths/~1a/get/parameters/0/type")
	if moved.Line != source.Line || moved.Line == 0 {
		t.Errorf("moved type: Line %d, want %d", moved.Line, source.Line)
	}
	if moved == source || child(t, out, "info") == child(t, doc.Root, "info") {
		t.Error("the output shares a node with the source")
	}
}
