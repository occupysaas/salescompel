package extsvc

import (
	"math/big"
	"slices"
	"strings"
	"testing"
)

// typeDoc is a document of the given version whose one operation returns the
// named schema T, whose property p is the JSON schema prop. U is an object
// and S a named date-time string that prop may refer to.
func typeDoc(version, prop string) string {
	return "openapi: " + version + "\ninfo: {title: t, version: \"1\"}\n" +
		`paths: {/x: {get: {operationId: op, responses: {"200": {description: ok, content: {application/json: {schema: {$ref: '#/components/schemas/T'}}}}}}}}` + "\n" +
		`components: {schemas: {T: {type: object, properties: {p: ` + prop + `}}, U: {type: object, properties: {u: {type: string}}}, S: {type: string, format: date-time}}}` + "\n"
}

// TestModelDataTypes checks each row of the spec's data type table, as the
// field p of the named type T.
func TestModelDataTypes(t *testing.T) {
	t.Parallel()
	tp := prefix + "T_p"
	const apPointer = "/components/schemas/T/properties/p/additionalProperties"
	rows := []struct {
		name, version, prop string
		want                DataType
		// nested is T's NestedArray; mapOf is the map of the type T_p
		// (nil: T_p has no map or does not exist); warn is the pointer of the
		// one additional-properties warning ("" for none).
		nested bool
		mapOf  *DataType
		warn   string
	}{
		{name: "string", prop: `{"type":"string"}`, want: tString},
		{name: "date", prop: `{"type":"string","format":"date"}`, want: tDate},
		{name: "date-time", prop: `{"type":"string","format":"date-time"}`, want: tDateTime},
		{name: "other string format", prop: `{"type":"string","format":"uuid"}`, want: tString},
		{name: "integer", prop: `{"type":"integer"}`, want: tInteger},
		{name: "int32", prop: `{"type":"integer","format":"int32"}`, want: tInteger},
		{name: "int64", prop: `{"type":"integer","format":"int64"}`, want: tInteger},
		{name: "number", prop: `{"type":"number"}`, want: tNumber},
		{name: "double", prop: `{"type":"number","format":"double"}`, want: tNumber},
		{name: "float", prop: `{"type":"number","format":"float"}`, want: tNumber},
		{name: "boolean", prop: `{"type":"boolean"}`, want: tBoolean},
		{name: "string enum", prop: `{"type":"string","enum":["a","b"]}`, want: tString},
		{name: "integer enum", prop: `{"type":"integer","format":"int32","enum":[1,2]}`, want: tInteger},
		{name: "list", prop: `{"type":"array","items":{"type":"string"}}`, want: tList(tString)},
		{name: "list of named", prop: `{"type":"array","items":{"$ref":"#/components/schemas/U"}}`, want: tList(tObject(prefix + "U"))},
		{name: "named object", prop: `{"$ref":"#/components/schemas/U"}`, want: tObject(prefix + "U")},
		{name: "named string", prop: `{"$ref":"#/components/schemas/S"}`, want: tDateTime},
		{name: "inline object", prop: `{"type":"object","properties":{"q":{"type":"string"}}}`, want: tObject(tp)},
		{name: "list of inline", prop: `{"type":"array","items":{"type":"object","properties":{"q":{"type":"string"}}}}`, want: tList(tObject(tp))},
		{name: "nullable 3.0", prop: `{"type":"string","nullable":true}`, want: tString},
		{name: "null member 3.2", version: "3.2.0", prop: `{"type":["integer","null"],"format":"int64"}`, want: tInteger},
		{name: "null list 3.2", version: "3.2.0", prop: `{"type":["array","null"],"items":{"type":"boolean"}}`, want: tList(tBoolean)},
		{
			name: "nested array", prop: `{"type":"array","items":{"type":"array","items":{"type":"number"}}}`,
			want: tList(tList(tNumber)), nested: true,
		},
		{
			name: "typed map", prop: `{"type":"object","additionalProperties":{"type":"integer","format":"int64"}}`,
			want: tObject(tp), mapOf: ptr(tInteger),
		},
		{
			name: "map of lists", prop: `{"type":"object","additionalProperties":{"type":"array","items":{"type":"string"}}}`,
			want: tObject(tp), mapOf: ptr(tList(tString)),
		},
		{
			name: "untyped map true", prop: `{"type":"object","properties":{"q":{"type":"string"}},"additionalProperties":true}`,
			want: tObject(tp), warn: apPointer,
		},
		{
			name: "untyped map {}", prop: `{"type":"object","properties":{"q":{"type":"string"}},"additionalProperties":{}}`,
			want: tObject(tp), warn: apPointer,
		},
		{name: "no map false", prop: `{"type":"object","properties":{"q":{"type":"string"}},"additionalProperties":false}`, want: tObject(tp)},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			t.Parallel()
			version := r.version
			if version == "" {
				version = "3.0.3"
			}
			m := buildDoc(t, reg(), typeDoc(version, r.prop))
			tt := typ(t, m, prefix+"T")
			sameType(t, "p", field(t, tt, "p").Type, r.want)
			if tt.NestedArray != r.nested {
				t.Errorf("T.NestedArray = %t, want %t", tt.NestedArray, r.nested)
			}
			if inner := m.Types[tp]; inner != nil {
				switch {
				case r.mapOf == nil && inner.Map != nil:
					t.Errorf("T_p has a map of %s, want none", renderType(*inner.Map))
				case r.mapOf != nil && inner.Map == nil:
					t.Errorf("T_p has no map, want one of %s", renderType(*r.mapOf))
				case r.mapOf != nil:
					sameType(t, "T_p map", *inner.Map, *r.mapOf)
				}
			} else if r.mapOf != nil {
				t.Errorf("no type %s", tp)
			}
			var want []string
			if r.warn != "" {
				want = []string{r.warn}
			}
			if got := warnings(t, m, "additional-properties"); !slices.Equal(got, want) {
				t.Errorf("additional-properties warnings %q, want %q", got, want)
			}
		})
	}
}

// TestModelTypeKinds checks that only objects become types: a named string
// or array schema is no Apex-defined type, and fields of a named object
// keep the document's order and their required flags.
func TestModelTypeKinds(t *testing.T) {
	t.Parallel()
	src := head + `paths: {/x: {get: {operationId: op, responses: {"200": {description: ok, content: {application/json: {schema: {$ref: '#/components/schemas/L'}}}}}}}}` + "\n" +
		`components: {schemas: {L: {type: array, items: {$ref: '#/components/schemas/O'}}, S: {type: string}, O: {type: object, required: [z], properties: {z: {type: string}, a: {type: integer, format: int32}}}}}` + "\n"
	m := buildDoc(t, reg(), src)
	if got, want := typeNames(m), []string{prefix + "O"}; !slices.Equal(got, want) {
		t.Errorf("types %q, want %q", got, want)
	}
	o := typ(t, m, prefix+"O")
	if len(o.Fields) != 2 || o.Fields[0].Name != "z" || o.Fields[1].Name != "a" {
		t.Fatalf("fields %+v, want z then a", o.Fields)
	}
	if !o.Fields[0].Required || o.Fields[1].Required {
		t.Errorf("required z=%t a=%t, want true false", o.Fields[0].Required, o.Fields[1].Required)
	}
	sameType(t, "output 200", output(t, op(t, m, "op"), "200").Type, tList(tObject(prefix+"O")))
	if m.Properties != 2 {
		t.Errorf("Properties = %d, want 2", m.Properties)
	}
}

// TestModelProperties counts the fields of every type, a map field
// (additionalProperties with a schema) as one.
func TestModelProperties(t *testing.T) {
	t.Parallel()
	m := buildDoc(t, reg(), typeDoc("3.0.3",
		`{"type":"object","properties":{"q":{"type":"string"},"r":{"type":"object","additionalProperties":{"type":"string"}}}}`))
	// U: u; T: p; T_p: q, r; T_p_r: the map field.
	if m.Properties != 5 {
		t.Errorf("Properties = %d, want 5", m.Properties)
	}
}

// birthday is the Birthday schema of the S10 defaults page, with an
// object-level default, as a 2.0 definition or a 3.0 component.
const birthday = `{type: object, properties: {month: {type: string, default: January}, day: {type: integer, format: int32}, ` +
	`year: {type: integer}, week: {type: integer, format: int32, default: 1}}, default: {month: December, day: 3, year: 2000}}`

// TestModelDefaults checks S10's defaults of a 3.0 document: the outermost
// default, a mismatched default dropped, an integer default only with a
// format.
func TestModelDefaults(t *testing.T) {
	t.Parallel()
	src := head + "paths:\n  /d:\n    get:\n      operationId: op\n      parameters:\n" +
		"        - {name: s, in: query, schema: {type: string, default: x}}\n" +
		"        - {name: dt, in: query, schema: {type: string, format: date, default: \"2024-01-31\"}}\n" +
		"        - {name: b, in: query, schema: {type: boolean, default: true}}\n" +
		"        - {name: n, in: query, schema: {type: number, default: 0.5}}\n" +
		"        - {name: n3, in: query, schema: {type: number, default: 3}}\n" +
		"        - {name: i32, in: query, schema: {type: integer, format: int32, default: 10}}\n" +
		"        - {name: i64, in: query, schema: {type: integer, format: int64, default: -7}}\n" +
		"        - {name: i, in: query, schema: {type: integer, default: 1}}\n" +
		"        - {name: frac, in: query, schema: {type: integer, format: int32, default: 50.2}}\n" +
		"        - {name: sNum, in: query, schema: {type: string, default: 5}}\n" +
		"        - {name: bText, in: query, schema: {type: boolean, default: \"yes\"}}\n" +
		"        - {name: iText, in: query, schema: {type: integer, format: int64, default: \"7\"}}\n" +
		"        - {name: none, in: query, schema: {type: string}}\n" +
		"        - {name: long, in: query, schema: {type: integer, format: int64, default: " + strings.Repeat("9", maxDigits) + "}}\n" +
		"        - {name: tooLong, in: query, schema: {type: integer, format: int64, default: " + strings.Repeat("9", maxDigits+1) + "}}\n" +
		"        - {name: tooLongFrac, in: query, schema: {type: number, default: 1." + strings.Repeat("0", maxDigits) + "}}\n" +
		"      responses: {\"200\": {description: ok, content: {application/json: {schema: {$ref: '#/components/schemas/Birthday'}}}}}\n" +
		"components: {schemas: {Birthday: " + birthday + "}}\n"
	m := buildDoc(t, reg(), src)
	o := op(t, m, "op")
	for _, c := range []struct {
		name string
		want any
	}{
		{"s", "x"}, {"dt", "2024-01-31"}, {"b", true}, {"n", rat(1, 2)}, {"n3", rat(3, 1)},
		{"i32", rat(10, 1)}, {"i64", rat(-7, 1)}, {"i", nil}, {"frac", nil}, {"sNum", nil},
		{"bText", nil}, {"iText", nil}, {"none", nil}, {"long", nines(maxDigits)}, {"tooLong", nil}, {"tooLongFrac", nil},
	} {
		sameDefault(t, "input "+c.name, input(t, o, c.name, "query").Default, c.want)
	}
	bd := typ(t, m, prefix+"Birthday")
	// 3.0: the object's default is the outermost one; a key it lacks keeps
	// the property's own default; year has no format.
	for _, c := range []struct {
		name string
		want any
	}{{"month", "December"}, {"day", rat(3, 1)}, {"year", nil}, {"week", rat(1, 1)}} {
		sameDefault(t, "field "+c.name, field(t, bd, c.name).Default, c.want)
	}
}

// nines is the integer of n nines.
func nines(n int) *big.Rat {
	r, _ := new(big.Rat).SetString(strings.Repeat("9", n))
	return r
}

// TestModelDefaults2 checks S10's rule for a 2.0 document: only the
// property's own default counts, an object-level default is ignored.
func TestModelDefaults2(t *testing.T) {
	t.Parallel()
	src := "swagger: \"2.0\"\ninfo: {title: t, version: \"1\"}\npaths:\n  /d:\n    get:\n      operationId: op\n" +
		"      produces: [application/json]\n      parameters:\n" +
		"        - {name: i32, in: query, type: integer, format: int32, default: 10}\n" +
		"        - {name: i, in: query, type: integer, default: 1}\n" +
		"        - {name: s, in: query, type: string, default: 5}\n" +
		"      responses: {\"200\": {description: ok, schema: {$ref: '#/definitions/Birthday'}}}\n" +
		"definitions: {Birthday: " + birthday + "}\n"
	m := buildDoc(t, reg(), src)
	o := op(t, m, "op")
	sameDefault(t, "input i32", input(t, o, "i32", "query").Default, rat(10, 1))
	sameDefault(t, "input i", input(t, o, "i", "query").Default, nil)
	sameDefault(t, "input s", input(t, o, "s", "query").Default, nil)
	bd := typ(t, m, prefix+"Birthday")
	for _, c := range []struct {
		name string
		want any
	}{{"month", "January"}, {"day", nil}, {"year", nil}, {"week", rat(1, 1)}} {
		sameDefault(t, "field "+c.name, field(t, bd, c.name).Default, c.want)
	}
}

// TestModelInputs checks path, query and header parameters, parameters of
// the path item merged into each operation (the operation's wins on the same
// name and place), the request body as input body, and form bodies as one
// input per property.
func TestModelInputs(t *testing.T) {
	t.Parallel()
	src := head + "paths:\n  \"/pets/{id}\":\n    parameters:\n" +
		"      - {name: id, in: path, required: true, schema: {type: string}}\n" +
		"      - {name: verbose, in: query, schema: {type: boolean}}\n" +
		"      - {name: X-Trace, in: header, schema: {type: string}}\n" +
		"    get:\n      operationId: getPet\n      parameters:\n" +
		"        - {name: verbose, in: query, required: true, schema: {type: integer, format: int32, default: 2}}\n" +
		"        - {name: tags, in: query, schema: {type: array, items: {type: string}}}\n" +
		"      responses: " + okText + "\n" +
		"    put:\n      operationId: putPet\n" +
		"      requestBody: {required: true, content: {application/json: {schema: {$ref: '#/components/schemas/U'}}}}\n" +
		"      responses: " + okText + "\n" +
		"  /form:\n    post:\n      operationId: sendForm\n" +
		"      requestBody: {content: {application/x-www-form-urlencoded: {schema: {type: object, required: [user-name], " +
		"properties: {user-name: {type: string}, age: {type: integer, format: int32, default: 3}}}}}}\n" +
		"      responses: " + okText + "\n" +
		"components: {schemas: {U: {type: object, properties: {u: {type: string}}}}}\n"
	m := buildDoc(t, reg(), src)
	check := func(o Operation, want []Param) {
		t.Helper()
		if len(o.Inputs) != len(want) {
			t.Errorf("%s: %d inputs %+v, want %d", o.Name, len(o.Inputs), o.Inputs, len(want))
		}
		for _, w := range want {
			p := input(t, o, w.Name, w.In)
			label := o.Name + " " + w.Name
			sameType(t, label, p.Type, w.Type)
			sameDefault(t, label, p.Default, w.Default)
			if p.FlowName != w.FlowName || p.Required != w.Required {
				t.Errorf("%s: flow %q required %t, want %q %t", label, p.FlowName, p.Required, w.FlowName, w.Required)
			}
		}
	}
	id := Param{Name: "id", FlowName: "id", In: "path", Type: tString, Required: true}
	trace := Param{Name: "X-Trace", FlowName: "Xx2dTrace", In: "header", Type: tString}
	check(op(t, m, "getPet"), []Param{
		id, trace,
		{Name: "verbose", FlowName: "verbose", In: "query", Type: tInteger, Required: true, Default: rat(2, 1)},
		{Name: "tags", FlowName: "tags", In: "query", Type: tList(tString)},
	})
	check(op(t, m, "putPet"), []Param{
		id, trace,
		{Name: "verbose", FlowName: "verbose", In: "query", Type: tBoolean},
		{Name: "body", FlowName: "body", In: "body", Type: tObject(prefix + "U"), Required: true},
	})
	check(op(t, m, "sendForm"), []Param{
		{Name: "user-name", FlowName: "userx2dname", In: "form", Type: tString, Required: true},
		{Name: "age", FlowName: "age", In: "form", Type: tInteger, Default: rat(3, 1)},
	})
	if got := op(t, m, "sendForm").RequestMedia; !slices.Equal(got, []string{"application/x-www-form-urlencoded"}) {
		t.Errorf("sendForm RequestMedia %q", got)
	}
}

// TestModelOutputs checks responseCode, one output per status, range and
// default typed from its schema, and default String with no status.
func TestModelOutputs(t *testing.T) {
	t.Parallel()
	src := head + "paths:\n  /o:\n    get:\n      operationId: op\n      responses:\n" +
		"        \"200\": {description: ok, content: {application/json: {schema: {type: object, properties: {a: {type: string}}}}}}\n" +
		"        \"201\": {$ref: '#/components/responses/Created'}\n" +
		"        2XX: {description: ok, content: {text/plain: {schema: {type: string}}}}\n" +
		"        \"404\": {description: nf, content: {application/json: {schema: {$ref: '#/components/schemas/Err'}}}}\n" +
		"        default: {description: e, content: {application/json: {schema: {type: array, items: {type: integer, format: int32}}}}}\n" +
		"  /none:\n    delete:\n      operationId: drop\n      responses: {}\n" +
		"components:\n  schemas: {Err: {type: object, properties: {code: {type: integer, format: int32}}}}\n" +
		"  responses: {Created: {description: c, content: {application/json: {schema: {$ref: '#/components/schemas/Err'}}}}}\n"
	m := buildDoc(t, reg(), src)
	check := func(o Operation, want []Output) {
		t.Helper()
		var names, wantNames []string
		for _, out := range o.Outputs {
			names = append(names, out.Name)
		}
		for _, w := range want {
			wantNames = append(wantNames, w.Name)
		}
		if !slices.Equal(names, wantNames) {
			t.Fatalf("%s: outputs %q, want %q", o.Name, names, wantNames)
		}
		for i, w := range want {
			sameType(t, o.Name+" output "+w.Name, o.Outputs[i].Type, w.Type)
		}
	}
	o := op(t, m, "op")
	check(o, []Output{
		{Name: "responseCode", Type: tInteger},
		{Name: "200", Type: tObject(prefix + "op_OUT_200")},
		{Name: "201", Type: tObject(prefix + "Err")},
		{Name: "2XX", Type: tString},
		{Name: "404", Type: tObject(prefix + "Err")},
		{Name: "default", Type: tList(tInteger)},
	})
	if want := []string{"application/json", "text/plain"}; !slices.Equal(o.ResponseMedia, want) {
		t.Errorf("op ResponseMedia %q, want %q", o.ResponseMedia, want)
	}
	drop := op(t, m, "drop")
	check(drop, []Output{{Name: "responseCode", Type: tInteger}, {Name: "default", Type: tString}})
	if len(drop.ResponseMedia) != 0 || len(drop.RequestMedia) != 0 {
		t.Errorf("drop media %q %q, want none", drop.RequestMedia, drop.ResponseMedia)
	}
}

// TestModelMedia checks that the service binding maps the media types of
// requests and responses, and that the document's own types are kept beside
// them for the headers (S1).
func TestModelMedia(t *testing.T) {
	t.Parallel()
	doc := func(req, resp string) string {
		return head + "paths:\n  /m:\n    post:\n      operationId: op\n" +
			"      requestBody: {content: {" + req + ": {schema: {type: string}}}}\n" +
			"      responses: {\"200\": {description: ok, content: {" + resp + ": {schema: {$ref: '#/components/schemas/U'}}}}}\n" +
			"components: {schemas: {U: {type: object, properties: {u: {type: string}}}}}\n"
	}
	for _, c := range []struct {
		name, req, resp           string
		binding                   map[string]string
		reqMedia, respMedia       string
		reqMediaSrc, respMediaSrc string
	}{
		{
			name: "mapped", req: "text/csv", resp: "application/xml",
			binding:  map[string]string{"text/csv": "text/plain", "application/xml": "application/json"},
			reqMedia: "text/plain", respMedia: "application/json", reqMediaSrc: "text/csv", respMediaSrc: "application/xml",
		},
		{
			name: "supported", req: "text/plain", resp: "application/json",
			reqMedia: "text/plain", respMedia: "application/json", reqMediaSrc: "text/plain", respMediaSrc: "application/json",
		},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r := reg()
			r.ServiceBinding = c.binding
			o := op(t, buildDoc(t, r, doc(c.req, c.resp)), "op")
			for _, l := range []struct {
				label string
				got   []string
				want  string
			}{
				{"RequestMedia", o.RequestMedia, c.reqMedia},
				{"ResponseMedia", o.ResponseMedia, c.respMedia},
				{"RequestMediaSource", o.RequestMediaSource, c.reqMediaSrc},
				{"ResponseMediaSource", o.ResponseMediaSource, c.respMediaSrc},
			} {
				if !slices.Equal(l.got, []string{l.want}) {
					t.Errorf("%s %q, want [%q]", l.label, l.got, l.want)
				}
			}
			sameType(t, "body", input(t, o, "body", "body").Type, tString)
		})
	}
}

// TestModelMethods checks that only GET, PATCH, PUT, POST and DELETE become
// operations, the others warned, and that Active comes from the
// registration, by operation name ignoring case (operation names are unique
// ignoring case; S9's Metadata API example lists getCreditRating as
// getcreditrating).
func TestModelMethods(t *testing.T) {
	t.Parallel()
	src := head + "paths:\n  /m:\n"
	for _, method := range []string{"head", "get", "put", "options", "patch", "post", "delete", "trace"} {
		src += "    " + method + ": {operationId: " + method + "It, responses: " + okText + "}\n"
	}
	r := reg()
	r.Active = map[string]bool{"getit": true, "postIt": false, "PATCHIT": true}
	m := buildDoc(t, r, src)
	if got, want := opNames(m), []string{"getIt", "putIt", "patchIt", "postIt", "deleteIt"}; !slices.Equal(got, want) {
		t.Fatalf("operations %q, want %q", got, want)
	}
	for _, c := range []struct {
		name, method string
		active       bool
	}{
		{"getIt", "GET", true}, {"putIt", "PUT", false}, {"patchIt", "PATCH", true},
		{"postIt", "POST", false}, {"deleteIt", "DELETE", false},
	} {
		o := op(t, m, c.name)
		if o.Method != c.method || o.Path != "/m" || o.Active != c.active {
			t.Errorf("%s: %s %s active=%t, want %s /m %t", c.name, o.Method, o.Path, o.Active, c.method, c.active)
		}
	}
	want := []string{"/paths/~1m/head", "/paths/~1m/options", "/paths/~1m/trace"}
	if got := warnings(t, m, "method"); !slices.Equal(got, want) {
		t.Errorf("method warnings %q, want %q", got, want)
	}
}

// TestModelOperationLabel: an operation's Label is its operationId as
// written, and empty when the operation has none.
func TestModelOperationLabel(t *testing.T) {
	t.Parallel()
	src := head + "paths:\n  /m:\n    get: {operationId: Get Order, responses: " + okText + "}\n    put: {responses: " + okText + "}\n"
	m := buildDoc(t, reg(), src)
	if o := op(t, m, "Getx20Order"); o.Label != "Get Order" {
		t.Errorf("label %q, want Get Order", o.Label)
	}
	if o := op(t, m, "putm"); o.Label != "" {
		t.Errorf("label %q, want none", o.Label)
	}
}

// TestModelServer checks Server: the path of the first server URL, without
// a trailing slash.
func TestModelServer(t *testing.T) {
	t.Parallel()
	paths := `paths: {/x: {get: {operationId: op, responses: ` + okText + `}}}` + "\n"
	for _, c := range []struct{ name, src, want string }{
		{"none", head + paths, ""},
		{"host only", head + "servers: [{url: \"https://example.invalid\"}]\n" + paths, ""},
		{"host and path", head + "servers: [{url: \"https://example.invalid/api/v2\"}]\n" + paths, "/api/v2"},
		{"relative", head + "servers: [{url: /base}]\n" + paths, "/base"},
		{"trailing slash", head + "servers: [{url: /base/}]\n" + paths, "/base"},
		{"root", head + "servers: [{url: /}]\n" + paths, ""},
		{"2.0 base path", "swagger: \"2.0\"\ninfo: {title: t, version: \"1\"}\nbasePath: /v1\nproduces: [text/plain]\n" +
			`paths: {/x: {get: {operationId: op, responses: {"200": {description: ok, schema: {type: string}}}}}}` + "\n", "/v1"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			if got := buildDoc(t, reg(), c.src).Server; got != c.want {
				t.Errorf("Server = %q, want %q", got, c.want)
			}
		})
	}
}

// TestModelMalformed checks that a document that is no JSON object is an
// error.
func TestModelMalformed(t *testing.T) {
	t.Parallel()
	for _, doc := range []string{"", "{", "not json", `{"openapi":"3.2.0","paths":`} {
		if m, _, err := Build(reg(), []byte(doc)); err == nil || m != nil {
			t.Errorf("Build(%q) = %v, %v; want an error and no model", doc, m, err)
		}
	}
}
