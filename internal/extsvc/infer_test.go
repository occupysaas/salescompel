package extsvc

import (
	"bytes"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

// The registration of the HTTP Callout tests and the start of its type names.
const (
	calloutService = "MyService"
	calloutPrefix  = "ExternalService__" + calloutService + "_"
)

// The inferred schemas of the scalars, as JSON with sorted keys.
const (
	schemaInt32  = `{"format":"int32","type":"integer"}`
	schemaDouble = `{"format":"double","type":"number"}`
	schemaString = `{"type":"string"}`
	schemaBool   = `{"type":"boolean"}`
)

// calloutForm returns a valid form, GET /orders labelled "Get Order", with
// the response sample resp.
func calloutForm(resp string) CalloutForm {
	return CalloutForm{
		Service: calloutService, Label: "Get Order", NamedCredential: "Orders",
		Method: "GET", Path: "/orders", ResponseSample: []byte(resp),
	}
}

// postForm returns calloutForm(resp) as a POST with the request sample req.
func postForm(req, resp string) CalloutForm {
	f := calloutForm(resp)
	f.Method, f.RequestSample = "POST", []byte(req)
	return f
}

// inferDoc runs Infer and fails the test on an error.
func inferDoc(t *testing.T, f CalloutForm) []byte {
	t.Helper()
	doc, err := Infer(f)
	if err != nil {
		t.Fatalf("Infer: %v", err)
	}
	return doc
}

// inferRefused checks that Infer refuses f with code at pointer.
func inferRefused(t *testing.T, f CalloutForm, code, pointer string) *InferError {
	t.Helper()
	doc, err := Infer(f)
	var ie *InferError
	if !errors.As(err, &ie) {
		t.Fatalf("Infer: error %v, want %s at %q", err, code, pointer)
	}
	if doc != nil {
		t.Errorf("Infer: a document beside the error %v", err)
	}
	if ie.Code != code || ie.Pointer != pointer {
		t.Errorf("Infer: %s at %q, want %s at %q", ie.Code, ie.Pointer, code, pointer)
	}
	return ie
}

// inferModel infers f, converts the document and builds its model with the
// operation active, failing the test on a blocker, and returns the model and
// its one operation.
func inferModel(t *testing.T, f CalloutForm) (*Model, Operation) {
	t.Helper()
	res := convertResult(t, string(inferDoc(t, f)), nil)
	if len(res.Blockers) > 0 || res.SourceVersion != "3.2.0" {
		t.Fatalf("Convert: version %q blockers %+v", res.SourceVersion, res.Blockers)
	}
	m, blockers, err := Build(Registration{
		Name: f.Service, NamedCredential: f.NamedCredential, ProviderType: "SchemaInferred",
		SourceVersion: res.SourceVersion, Active: map[string]bool{CalloutOperationName(f.Label): true},
	}, res.Document)
	if err != nil || len(blockers) > 0 {
		t.Fatalf("Build: %v %+v", err, blockers)
	}
	if len(m.Operations) != 1 || !m.Operations[0].Active {
		t.Fatalf("Build: operations %+v, want one active", m.Operations)
	}
	return m, m.Operations[0]
}

// digJSON returns the value of key in the JSON object v, or its only value
// when key is "".
func digJSON(v any, key string) any {
	m, _ := v.(map[string]any)
	if key == "" && len(m) == 1 {
		for _, x := range m {
			return x
		}
	}
	return m[key]
}

// bodySchema returns the schema of the request body (side "request") or of
// the 2XX response (side "response") of the document's one operation, as
// JSON with sorted keys.
func bodySchema(t *testing.T, doc []byte, side string) string {
	t.Helper()
	var d any
	if err := json.Unmarshal(doc, &d); err != nil {
		t.Fatalf("document: %v", err)
	}
	op := digJSON(digJSON(digJSON(d, "paths"), ""), "")
	holder := digJSON(digJSON(op, "responses"), "2XX")
	if side == "request" {
		holder = digJSON(op, "requestBody")
	}
	b, err := json.Marshal(digJSON(digJSON(digJSON(holder, "content"), "application/json"), "schema"))
	if err != nil {
		t.Fatalf("schema: %v", err)
	}
	return string(b)
}

func TestInferRows(t *testing.T) {
	t.Parallel()
	for _, row := range []struct{ name, sample, want string }{
		{"object", `{"id":"a1","n":{"ok":true}}`,
			`{"properties":{"id":` + schemaString + `,"n":{"properties":{"ok":` + schemaBool + `},"type":"object"}},"type":"object"}`},
		{"empty object", `{}`, `{"type":"object"}`},
		{"list of the first element", `[{"a":1},{"b":"x"}]`,
			`{"items":{"properties":{"a":` + schemaInt32 + `},"type":"object"},"type":"array"}`},
		{"list of lists", `[[1,2],[3]]`, `{"items":{"items":` + schemaInt32 + `,"type":"array"},"type":"array"}`},
		{"empty list", `[]`, `{"items":` + schemaString + `,"type":"array"}`},
		{"string", `"x"`, schemaString},
		{"integer", `42`, schemaInt32},
		{"int32 low", `-2147483648`, schemaInt32},
		{"int32 high", `2147483647`, schemaInt32},
		{"over int32", `2147483648`, `{"type":"number"}`},
		{"fraction", `1.5`, schemaDouble},
		{"zero fraction", `2.0`, schemaDouble},
		{"exponent", `1e3`, schemaDouble},
		{"true", `true`, schemaBool},
		{"false", `false`, schemaBool},
		{"null", `null`, schemaString},
	} {
		t.Run(row.name, func(t *testing.T) {
			t.Parallel()
			if got := bodySchema(t, inferDoc(t, calloutForm(row.sample)), "response"); got != row.want {
				t.Errorf("schema %s, want %s", got, row.want)
			}
		})
	}
}

func TestInferModelTypes(t *testing.T) {
	t.Parallel()
	m, o := inferModel(t, calloutForm(`{"s":"x","i":1,"d":1.5,"b":true,"n":null,"l":[1],"o":{"k":"v"},"r":[{"q":2}]}`))
	out := calloutPrefix + "Getx20Order_OUT_2XX"
	sameType(t, "2XX", output(t, o, "2XX").Type, tObject(out))
	ty := typ(t, m, out)
	for name, want := range map[string]DataType{
		"s": tString, "i": tInteger, "d": tNumber, "b": tBoolean, "n": tString,
		"l": tList(tInteger), "o": tObject(out + "_o"), "r": tList(tObject(out + "_r")),
	} {
		sameType(t, name, field(t, ty, name).Type, want)
	}
	sameType(t, "o.k", field(t, typ(t, m, out+"_o"), "k").Type, tString)
	sameType(t, "r.q", field(t, typ(t, m, out+"_r"), "q").Type, tInteger)
}

func TestInferNames(t *testing.T) {
	t.Parallel()
	if got := CalloutOperationName("Get Order"); got != "Getx20Order" {
		t.Errorf("CalloutOperationName: %q, want Getx20Order", got)
	}
	m, o := inferModel(t, postForm(`{"id":7}`, `{"status":"ok"}`))
	if o.Name != "Getx20Order" {
		t.Errorf("operation %q, want Getx20Order", o.Name)
	}
	in, out := calloutPrefix+"Getx20Order_IN_body", calloutPrefix+"Getx20Order_OUT_2XX"
	body := input(t, o, "body", "body")
	sameType(t, "body", body.Type, tObject(in))
	if !body.Required {
		t.Error("body: not required")
	}
	var outs []string
	for _, x := range o.Outputs {
		outs = append(outs, x.Name)
	}
	if got := strings.Join(outs, ","); got != "responseCode,2XX" {
		t.Errorf("outputs %s, want responseCode,2XX", got)
	}
	sameType(t, "2XX", output(t, o, "2XX").Type, tObject(out))
	sameType(t, "id", field(t, typ(t, m, in), "id").Type, tInteger)
	sameType(t, "status", field(t, typ(t, m, out), "status").Type, tString)
	if len(m.Types) != 2 {
		t.Errorf("types %q, want the two", typeNames(m))
	}
}

// nestedObjects returns n objects, each the value "a" of the one around it,
// the innermost holding a number.
func nestedObjects(n int) string {
	return strings.Repeat(`{"a":`, n-1) + `{"a":1}` + strings.Repeat("}", n-1)
}

func TestInferDepth(t *testing.T) {
	t.Parallel()
	inferModel(t, calloutForm(nestedObjects(15)))
	inferModel(t, calloutForm(strings.Repeat("[", 15)+strings.Repeat("]", 15)))
	inferModel(t, postForm(nestedObjects(15), `{}`))
	inferRefused(t, calloutForm(nestedObjects(16)), InferDepth, "response"+strings.Repeat("/a", 15))
	inferRefused(t, calloutForm(strings.Repeat("[", 16)+strings.Repeat("]", 16)), InferDepth,
		"response"+strings.Repeat("/0", 15))
	inferRefused(t, postForm(nestedObjects(16), `{}`), InferDepth, "request"+strings.Repeat("/a", 15))
}

func TestInferMixedArray(t *testing.T) {
	t.Parallel()
	for _, row := range []struct{ sample, pointer string }{
		{`[1,"a"]`, "response/1"},
		{`[1,2.5]`, "response/1"},
		{`[1,2147483648]`, "response/1"},
		{`[true,null]`, "response/1"},
		{`[[1],{"a":1}]`, "response/1"},
		{`{"x":[{"a":1},2]}`, "response/x/1"},
		{`[{"a":[1,"m"]}]`, "response/0/a/1"},
		{`[{"a":1},{"a":[1,"m"]}]`, "response/1/a/1"},
	} {
		inferRefused(t, calloutForm(row.sample), InferMixedArray, row.pointer)
	}
	inferRefused(t, postForm(`[1,"a"]`, `{}`), InferMixedArray, "request/1")
	ie := inferRefused(t, calloutForm(`["marker-one",5]`), InferMixedArray, "response/1")
	if strings.Contains(ie.Error(), "marker") {
		t.Errorf("error %q quotes the sample", ie.Error())
	}
}

func TestInferEmptyBody(t *testing.T) {
	t.Parallel()
	inferRefused(t, calloutForm(`""`), InferBodyEmpty, "response")
	inferRefused(t, calloutForm(" \"\" \n"), InferBodyEmpty, "response")
	inferRefused(t, postForm(`""`, `{}`), InferBodyEmpty, "request")
	inferRefused(t, calloutForm(""), InferNoResponse, "response")
	inferRefused(t, calloutForm(" \n"), InferNoResponse, "response")
	for _, sample := range []string{`{}`, `[]`, `"x"`} {
		inferModel(t, calloutForm(sample))
	}
}

func TestInferInvalidJSON(t *testing.T) {
	t.Parallel()
	for _, row := range []struct{ sample, pointer string }{
		{`{"a":"secret-marker"`, "response"},
		{`{"a":1} 2`, "response"},
		{`{"a":1,"a":2}`, "response/a"},
		{`'secret-marker'`, "response"},
		{"{\"a\":\"secret-marker\xff\"}", "response"},
	} {
		ie := inferRefused(t, calloutForm(row.sample), InferJSON, row.pointer)
		if strings.Contains(ie.Error(), "secret") {
			t.Errorf("error %q quotes the sample", ie.Error())
		}
	}
	inferRefused(t, postForm(`{`, `{}`), InferJSON, "request")
}

func TestInferOverrides(t *testing.T) {
	t.Parallel()
	const sample = `{"price":10,"name":"x","flag":null,"a/b":1,"items":[{"qty":1},{"qty":2}]}`
	f := calloutForm(sample)
	f.Overrides = map[string]string{
		"response/price": CalloutDouble, "response/flag": CalloutBoolean, "response/a~1b": CalloutString,
		"response/items/0/qty": CalloutString, "response/name": CalloutInteger,
	}
	want := `{"properties":{"a/b":` + schemaString + `,"flag":` + schemaBool +
		`,"items":{"items":{"properties":{"qty":` + schemaString + `},"type":"object"},"type":"array"}` +
		`,"name":` + schemaInt32 + `,"price":` + schemaDouble + `},"type":"object"}`
	if got := bodySchema(t, inferDoc(t, f), "response"); got != want {
		t.Errorf("schema %s, want %s", got, want)
	}
	m, _ := inferModel(t, f)
	out := calloutPrefix + "Getx20Order_OUT_2XX"
	sameType(t, "price", field(t, typ(t, m, out), "price").Type, tNumber)
	sameType(t, "qty", field(t, typ(t, m, out+"_items"), "qty").Type, tString)

	root := calloutForm(`1`)
	root.Overrides = map[string]string{"response": CalloutDouble}
	if got := bodySchema(t, inferDoc(t, root), "response"); got != schemaDouble {
		t.Errorf("root: schema %s, want %s", got, schemaDouble)
	}
	req := postForm(`{"n":1}`, `{}`)
	req.Overrides = map[string]string{"request/n": CalloutString}
	if got, want := bodySchema(t, inferDoc(t, req), "request"), `{"properties":{"n":`+schemaString+`},"type":"object"}`; got != want {
		t.Errorf("request: schema %s, want %s", got, want)
	}

	for _, row := range []struct{ key, value string }{
		{"response/nope", CalloutDouble},
		{"response/price", "Float"},
		{"response/price", "double"},
		{"response/price", ""},
		{"response/items/1/qty", CalloutString},
		{"response/items/0", CalloutString},
		{"response/items", CalloutString},
		{"response", CalloutString},
		{"response/a/b", CalloutString},
		{"request/price", CalloutString},
		{"price", CalloutString},
	} {
		bad := calloutForm(sample)
		bad.Overrides = map[string]string{row.key: row.value}
		inferRefused(t, bad, InferOverride, row.key)
	}
}

func TestInferInputs(t *testing.T) {
	t.Parallel()
	f := calloutForm(`{}`)
	f.Path = "/orders/{orderId}/lines/{line_no}"
	f.Query = []QueryParam{
		{Name: "limit", Type: CalloutInteger, Required: true},
		{Name: "q", Type: CalloutString},
		{Name: "rate", Type: CalloutDouble},
		{Name: "all", Type: CalloutBoolean},
	}
	if doc := inferDoc(t, f); bytes.Contains(doc, []byte("requestBody")) {
		t.Errorf("GET document has a requestBody: %s", doc)
	}
	_, o := inferModel(t, f)
	if o.Method != "GET" || o.Path != f.Path {
		t.Errorf("operation %s %s, want GET %s", o.Method, o.Path, f.Path)
	}
	var got []string
	for _, p := range o.Inputs {
		got = append(got, p.In+":"+p.Name)
	}
	if s := strings.Join(got, ","); s != "path:orderId,path:line_no,query:limit,query:q,query:rate,query:all" {
		t.Errorf("inputs %s", s)
	}
	check := func(name, in, flow string, want DataType, required bool) {
		t.Helper()
		p := input(t, o, name, in)
		sameType(t, name, p.Type, want)
		if p.FlowName != flow || p.Required != required {
			t.Errorf("%s: flow %q required %t, want %q %t", name, p.FlowName, p.Required, flow, required)
		}
	}
	check("orderId", "path", "orderId", tString, true)
	check("line_no", "path", "linex5fno", tString, true)
	check("limit", "query", "z0limit", tInteger, true) // an Apex reserved word
	check("q", "query", "q", tString, false)
	check("rate", "query", "rate", tNumber, false)
	check("all", "query", "all", tBoolean, false)
}

func TestInferRefused(t *testing.T) {
	t.Parallel()
	set := func(edit func(*CalloutForm)) CalloutForm {
		f := calloutForm(`{}`)
		edit(&f)
		return f
	}
	query := func(names ...string) []QueryParam {
		var out []QueryParam
		for _, n := range names {
			out = append(out, QueryParam{Name: n, Type: CalloutString})
		}
		return out
	}
	for _, s := range []string{"", "1abc", "my-service", "my service", "my_service", "Ébc"} {
		inferRefused(t, set(func(f *CalloutForm) { f.Service = s }), InferServiceName, "service")
	}
	for _, s := range []string{"", "   ", "a\xffb"} {
		inferRefused(t, set(func(f *CalloutForm) { f.Label = s }), InferLabel, "label")
	}
	for _, s := range []string{"", "get", "HEAD", "OPTIONS", "TRACE"} {
		inferRefused(t, set(func(f *CalloutForm) { f.Method = s }), InferMethod, "method")
	}
	for _, s := range []string{"", "orders", "/orders?x=1", "/a-b", "/a.json", "/a b", "/a/{}", "/a/{x",
		"/a/x}", "/a/{x}/{X}", "/a/{x-y}", "/a/{{x}}"} {
		inferRefused(t, set(func(f *CalloutForm) { f.Path = s }), InferPath, "path")
	}
	inferRefused(t, set(func(f *CalloutForm) { f.Query = query("") }), InferQuery, "query/0")
	inferRefused(t, set(func(f *CalloutForm) { f.Query = []QueryParam{{Name: "a", Type: "Float"}} }), InferQuery, "query/0")
	inferRefused(t, set(func(f *CalloutForm) { f.Query = query("a", "A") }), InferQuery, "query/1")
	inferRefused(t, set(func(f *CalloutForm) { f.Query = query("a_b", "ax5fb") }), InferQuery, "query/1")
	inferRefused(t, set(func(f *CalloutForm) { f.Path, f.Query = "/a/{id}", query("id") }), InferQuery, "query/0")
	inferRefused(t, set(func(f *CalloutForm) {
		f.Method, f.RequestSample, f.Query = "POST", []byte(`{}`), query("body")
	}), InferQuery, "query/0")
	inferRefused(t, set(func(f *CalloutForm) {
		f.Method, f.RequestSample, f.Path = "POST", []byte(`{}`), "/a/{body}"
	}), InferPath, "path")
	inferRefused(t, set(func(f *CalloutForm) { f.RequestSample = []byte(`{}`) }), InferGetBody, "request")
	for _, row := range []struct{ sample, pointer string }{
		{`{"":1}`, "response/"},
		{`{"a_b":1,"ax5fb":2}`, "response/ax5fb"},
		{`{"Type":1,"z0type":2}`, "response/z0type"},
		{`[{"a":1,"A":2}]`, "response/0/A"},
	} {
		inferRefused(t, calloutForm(row.sample), InferPropertyName, row.pointer)
	}
	// A label too long for its type names is refused by the model's own
	// check, with its code and the place in the document.
	inferRefused(t, set(func(f *CalloutForm) { f.Label = strings.Repeat("a", 250) }), "type-name-length",
		"document/paths/~1orders/get/responses/2XX/content/application~1json/schema")
	if got := (&InferError{Code: InferPath, Pointer: "path"}).Error(); got != "extsvc: http callout: path at path" {
		t.Errorf("Error: %q", got)
	}
}

func TestInferDocument(t *testing.T) {
	t.Parallel()
	for _, method := range []string{"POST", "PUT", "PATCH", "DELETE"} {
		t.Run(method, func(t *testing.T) {
			t.Parallel()
			f := CalloutForm{
				Service: calloutService, Label: "Create Order", NamedCredential: "Orders", Method: method,
				Path: "/orders/{id}", Query: []QueryParam{{Name: "dry", Type: CalloutBoolean}},
				RequestSample:  []byte(`{"name":"marker-alpha","qty":987654}`),
				ResponseSample: []byte(`{"id":"marker-beta","total":12.75}`),
			}
			doc := inferDoc(t, f)
			start := `{"openapi":"3.2.0","info":{"title":"Create Order","version":"1"},"paths":{"/orders/{id}":{"` +
				strings.ToLower(method) + `":{"operationId":"Create Order",`
			if !bytes.HasPrefix(doc, []byte(start)) {
				t.Errorf("document %s, want the start %s", doc, start)
			}
			for _, s := range []string{"marker", "987654", "12.75", "servers", "example", "default"} {
				if bytes.Contains(doc, []byte(s)) {
					t.Errorf("document holds %q: %s", s, doc)
				}
			}
			if again := inferDoc(t, f); !bytes.Equal(again, doc) {
				t.Errorf("Infer twice: %s, then %s", doc, again)
			}
			_, o := inferModel(t, f)
			if o.Name != "Createx20Order" || o.Method != method || o.Path != f.Path {
				t.Errorf("operation %s %s %s", o.Name, o.Method, o.Path)
			}
			var got []string
			for _, p := range o.Inputs {
				got = append(got, p.In+":"+p.Name)
			}
			if s := strings.Join(got, ","); s != "path:id,query:dry,body:body" {
				t.Errorf("inputs %s", s)
			}
		})
	}
}
