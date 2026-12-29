package extsvc

import (
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"strings"
	"testing"

	"salescompel/internal/calloutpath"
)

// reqMarker stands for a value that must never appear in an error.
const reqMarker = "Mk7Q2-request-marker"

// pathDoc has an absolute server URL, one path parameter in its own segment
// and two in one segment.
const pathDoc = head + "servers: [{url: \"https://evil.example.invalid:8443/base\"}]\npaths:\n" +
	"  \"/items/{id}\":\n    get:\n      operationId: getItem\n" +
	"      parameters: [{name: id, in: path, required: true, schema: {type: string}}]\n" +
	"      responses: " + okText + "\n" +
	"  \"/pair/{a}{b}\":\n    get:\n      operationId: getPair\n      parameters:\n" +
	"        - {name: a, in: path, required: true, schema: {type: string}}\n" +
	"        - {name: b, in: path, required: true, schema: {type: string}}\n" +
	"      responses: " + okText + "\n"

// build builds a request and fails the test on an error.
func build(t *testing.T, m *Model, o Operation, in map[string]any) Request {
	t.Helper()
	req, err := BuildRequest(m, &o, in)
	if err != nil {
		t.Fatalf("%s: %v", o.Name, err)
	}
	if !calloutpath.CheckRest(req.Path) {
		t.Errorf("%s: CheckRest refuses the path", o.Name)
	}
	return req
}

// paramErr checks that err is a ParamError naming name, with the fault code
// CALLOUT_INVALID_PARAMETER, whose text holds none of hidden.
func paramErr(t *testing.T, label string, err error, name string, hidden ...string) {
	t.Helper()
	var pe *ParamError
	if !errors.As(err, &pe) || pe.Name != name || pe.Code() != CodeInvalidParameter {
		t.Errorf("%s: want ParamError naming %q, got %v", label, name, err)
		return
	}
	if !strings.Contains(err.Error(), name) {
		t.Errorf("%s: the error doesn't name the input", label)
	}
	for _, h := range hidden {
		if h != "" && strings.Contains(err.Error(), h) {
			t.Errorf("%s: the error holds the value", label)
		}
	}
}

func TestPathParameterEncoding(t *testing.T) {
	t.Parallel()
	m := buildDoc(t, reg(), pathDoc)
	item := op(t, m, "getItem")
	for value, want := range map[string]string{
		"abc": "/base/items/abc", "a b": "/base/items/a%20b", "ü": "/base/items/%C3%BC",
		"?": "/base/items/%3F", "#": "/base/items/%23", "a.b": "/base/items/a.b", "x~y-z_1": "/base/items/x~y-z_1",
		"a;b=c,d": "/base/items/a%3Bb%3Dc%2Cd",
	} {
		if got := build(t, m, item, map[string]any{"id": value}).Path; got != want {
			t.Errorf("%q: path %q, want %q", value, got, want)
		}
	}
	for _, value := range []string{"a/b", "../", "%2F", "@", "//", "user@example.com", "50%", ".", "..", "/", "a/../b", ""} {
		_, err := BuildRequest(m, &item, map[string]any{"id": value})
		hide := value
		if len(value) < 2 {
			hide = ""
		}
		paramErr(t, "value "+value, err, "id", hide)
	}
	for label, in := range map[string]map[string]any{"absent": {}, "nil": {"id": nil}, "object": {"id": map[string]any{}}} {
		_, err := BuildRequest(m, &item, in)
		paramErr(t, label, err, "id")
	}
	pair := op(t, m, "getPair")
	if got := build(t, m, pair, map[string]any{"a": "x", "b": "y"}).Path; got != "/base/pair/xy" {
		t.Errorf("pair: path %q", got)
	}
	// Two values that make a .. segment together.
	_, err := BuildRequest(m, &pair, map[string]any{"a": ".", "b": "."})
	paramErr(t, "pair ..", err, "a")
}

func TestServerURLPathOnly(t *testing.T) {
	t.Parallel()
	m := buildDoc(t, reg(), pathDoc)
	if m.Server != "/base" {
		t.Fatalf("server %q, want /base", m.Server)
	}
	req := build(t, m, op(t, m, "getItem"), map[string]any{"id": "1"})
	if req.Path != "/base/items/1" || req.Method != http.MethodGet || req.Body != nil {
		t.Errorf("request %s %q body %q", req.Method, req.Path, req.Body)
	}
	if strings.Contains(req.Path, "evil") || strings.Contains(req.Path, "8443") {
		t.Error("the server's host or port is in the path")
	}
	if got := req.Header.Get("Accept"); got != "text/plain" {
		t.Errorf("Accept %q", got)
	}
}

func TestHeaderParameterRefusals(t *testing.T) {
	t.Parallel()
	src := head + "paths:\n  /h:\n    get:\n      operationId: getH\n      parameters:\n" +
		"        - {name: X-Trace, in: header, schema: {type: string}}\n" +
		"        - {name: X-List, in: header, schema: {type: array, items: {type: string}}}\n" +
		"        - {name: Host, in: header, schema: {type: string}}\n" +
		"        - {name: Proxy-Authorization, in: header, schema: {type: string}}\n" +
		"        - {name: Transfer-Encoding, in: header, schema: {type: string}}\n" +
		"      responses: " + okText + "\n"
	m := buildDoc(t, reg(), src)
	o := op(t, m, "getH")
	trace := input(t, o, "X-Trace", "header").FlowName
	list := input(t, o, "X-List", "header").FlowName
	req := build(t, m, o, map[string]any{trace: "a\tb ü", list: []any{"x", "y"}})
	if req.Header.Get("X-Trace") != "a\tb ü" || req.Header.Get("X-List") != "x,y" {
		t.Errorf("headers %q", req.Header)
	}
	for _, v := range []string{"a\r\nX-Evil: " + reqMarker, "a\n" + reqMarker, "a\r" + reqMarker, "a\x00" + reqMarker,
		"a\x01" + reqMarker, "a\x7f" + reqMarker} {
		_, err := BuildRequest(m, &o, map[string]any{trace: v})
		paramErr(t, "value", err, trace, reqMarker, "X-Evil")
	}
	_, err := BuildRequest(m, &o, map[string]any{list: []any{"x", "y\r\n" + reqMarker}})
	paramErr(t, "list", err, list, reqMarker)
	for _, name := range []string{"Host", "Proxy-Authorization", "Transfer-Encoding"} {
		flow := input(t, o, name, "header").FlowName
		_, err := BuildRequest(m, &o, map[string]any{flow: reqMarker + ".example"})
		paramErr(t, name, err, flow, reqMarker)
	}
}

func TestRequestQueryStyles(t *testing.T) {
	t.Parallel()
	object := "{type: object, properties: {x: {type: integer}, y: {type: string}}}"
	texts := "{type: array, items: {type: string}}"
	src := head + "paths:\n  /q:\n    get:\n      operationId: getQ\n      parameters:\n" +
		"        - {name: s, in: query, schema: {type: string}}\n" +
		"        - {name: ids, in: query, schema: {type: array, items: {type: integer}}}\n" +
		"        - {name: csv, in: query, style: form, explode: false, schema: " + texts + "}\n" +
		"        - {name: sp, in: query, style: spaceDelimited, explode: false, schema: " + texts + "}\n" +
		"        - {name: pp, in: query, style: pipeDelimited, explode: false, schema: " + texts + "}\n" +
		"        - {name: deep, in: query, style: deepObject, explode: true, schema: " + object + "}\n" +
		"        - {name: fo, in: query, schema: " + object + "}\n" +
		"        - {name: flat, in: query, explode: false, schema: " + object + "}\n" +
		"        - {name: flag, in: query, schema: {type: boolean}}\n" +
		"        - {name: absent, in: query, schema: {type: string}}\n" +
		"      responses: " + okText + "\n"
	m := buildDoc(t, reg(), src)
	o := op(t, m, "getQ")
	req := build(t, m, o, map[string]any{
		"s": "a b&c=d", "ids": []any{json.Number("1"), big.NewRat(5, 2), nil}, "csv": []any{"a", "b c"},
		"sp": []any{"a", "b"}, "pp": []any{"a", "b"},
		"deep": map[string]any{"y": "z w", "x": json.Number("1")}, "fo": map[string]any{"y": "q", "x": json.Number("2")},
		"flat": map[string]any{"x": json.Number("3"), "y": "r"}, "flag": true, "absent": nil,
	})
	want := "/q?s=a%20b%26c%3Dd&ids=1&ids=2.5&csv=a,b%20c&sp=a%20b&pp=a|b&deep[x]=1&deep[y]=z%20w&x=2&y=q&flat=x,3,y,r&flag=true"
	if req.Path != want {
		t.Errorf("path\n got %q\nwant %q", req.Path, want)
	}
	if got := build(t, m, o, map[string]any{"csv": []any{}, "ids": []any{}}).Path; got != "/q?csv=" {
		t.Errorf("empty lists: path %q", got)
	}
	_, err := BuildRequest(m, &o, map[string]any{"s": map[string]any{"k": reqMarker}})
	paramErr(t, "object for a string", err, "s", reqMarker)
	_, err = BuildRequest(m, &o, map[string]any{"ids": []any{[]any{reqMarker}}})
	paramErr(t, "nested list", err, "ids", reqMarker)

	// 2.0 collectionFormat becomes the style and explode the request uses.
	src2 := "swagger: \"2.0\"\ninfo: {title: t, version: \"1\"}\npaths:\n  /p:\n    get:\n      operationId: getP\n" +
		"      parameters:\n" +
		"        - {name: pp, in: query, type: array, items: {type: string}, collectionFormat: pipes}\n" +
		"        - {name: mm, in: query, type: array, items: {type: string}, collectionFormat: multi}\n" +
		"        - {name: cc, in: query, type: array, items: {type: string}}\n" +
		"      responses: {\"200\": {description: ok}}\n"
	m2 := buildDoc(t, reg(), src2)
	got := build(t, m2, op(t, m2, "getP"), map[string]any{"pp": []any{"a", "b"}, "mm": []any{"a", "b"}, "cc": []any{"a", "b"}}).Path
	if got != "/p?pp=a|b&mm=a&mm=b&cc=a,b" {
		t.Errorf("2.0 path %q", got)
	}

	// A parameter built by hand without a style takes its place's default.
	hand := &Model{Types: map[string]*Type{}}
	ho := Operation{Name: "h", Method: http.MethodGet, Path: "/h", Inputs: []Param{
		{Name: "t", FlowName: "t", In: "query", Type: tList(tString)},
		{Name: "X-L", FlowName: "XL", In: "header", Type: tList(tString)},
	}}
	hr := build(t, hand, ho, map[string]any{"t": []any{"a", "b"}, "XL": []any{"a", "b"}})
	if hr.Path != "/h?t=a&t=b" || hr.Header.Get("X-L") != "a,b" {
		t.Errorf("defaults: path %q header %q", hr.Path, hr.Header.Get("X-L"))
	}
}

// bodyDoc has a JSON body with a nested object, a list and a map field, a
// form body and a text body.
const bodyDoc = head + "paths:\n" +
	"  /orders:\n    post:\n      operationId: postOrder\n" +
	"      requestBody: {required: true, content: {application/json: {schema: {$ref: '#/components/schemas/Order'}}}}\n" +
	"      responses: {\"201\": {description: ok, content: {application/json: {schema: {$ref: '#/components/schemas/Order'}}}}}\n" +
	"  /login:\n    post:\n      operationId: postLogin\n      requestBody:\n        content:\n" +
	"          application/x-www-form-urlencoded:\n" +
	"            schema: {type: object, properties: {user: {type: string}, scopes: {type: array, items: {type: string}}, " +
	"tags: {type: array, items: {type: string}}, pin: {type: integer}}}\n" +
	"            encoding: {tags: {style: form, explode: false}}\n" +
	"      responses: " + okText + "\n" +
	"  /note:\n    put:\n      operationId: putNote\n" +
	"      requestBody: {content: {text/plain: {schema: {type: string}}}}\n" +
	"      responses: " + okText + "\n" +
	"components:\n  schemas:\n    Order:\n      type: object\n      required: [id]\n      properties:\n" +
	"        id: {type: integer}\n        tags: {type: array, items: {type: string}}\n" +
	"        address: {type: object, properties: {city: {type: string}}}\n        memo: {type: string}\n" +
	"      additionalProperties: {type: string}\n"

func TestRequestBodies(t *testing.T) {
	t.Parallel()
	m := buildDoc(t, reg(), bodyDoc)
	order := op(t, m, "postOrder")
	req := build(t, m, order, map[string]any{"body": map[string]any{
		"x-extra": "kept", "memo": nil, "tags": []any{"a", "b"}, "id": json.Number("7"),
		"address": map[string]any{"city": "Köln <&>", "unknown": 1},
	}})
	want := `{"id":7,"tags":["a","b"],"address":{"city":"Köln <&>"},"memo":null,"x-extra":"kept"}`
	if string(req.Body) != want || req.Method != http.MethodPost || req.Path != "/orders" {
		t.Errorf("JSON body %s %s\n got %s\nwant %s", req.Method, req.Path, req.Body, want)
	}
	if req.Header.Get("Content-Type") != "application/json" || req.Header.Get("Accept") != "application/json" {
		t.Errorf("JSON headers %q", req.Header)
	}
	// An object that marshals itself, as the flow's Apex-defined values do.
	raw := json.RawMessage(`{"tags":["c"],"id":8,"other":{"k":[1,null]}}`)
	if got := build(t, m, order, map[string]any{"body": raw}).Body; string(got) != `{"id":8,"tags":["c"],"other":{"k":[1,null]}}` {
		t.Errorf("marshaled body %s", got)
	}
	if req := build(t, m, order, map[string]any{}); req.Body != nil || req.Header.Get("Content-Type") != "" {
		t.Errorf("no body: %q %q", req.Body, req.Header)
	}
	for label, body := range map[string]any{
		"string for a number": map[string]any{"id": reqMarker},
		"list for an object":  []any{reqMarker},
		"bad number":          map[string]any{"id": json.Number(reqMarker)},
	} {
		_, err := BuildRequest(m, &order, map[string]any{"body": body})
		paramErr(t, label, err, "body", reqMarker)
	}

	login := op(t, m, "postLogin")
	req = build(t, m, login, map[string]any{"user": "a b&c", "scopes": []any{"x", "y"}, "tags": []any{"p", "q"}, "pin": json.Number("12")})
	if string(req.Body) != "user=a+b%26c&scopes=x&scopes=y&tags=p,q&pin=12" {
		t.Errorf("form body %s", req.Body)
	}
	if req.Header.Get("Content-Type") != "application/x-www-form-urlencoded" {
		t.Errorf("form Content-Type %q", req.Header.Get("Content-Type"))
	}

	note := op(t, m, "putNote")
	req = build(t, m, note, map[string]any{"body": "hello <world>\n"})
	if string(req.Body) != "hello <world>\n" || req.Header.Get("Content-Type") != "text/plain" {
		t.Errorf("text body %q %q", req.Body, req.Header.Get("Content-Type"))
	}

	// A GET never has a body.
	hand := &Model{Types: map[string]*Type{}}
	getOp := Operation{Name: "g", Method: http.MethodGet, Path: "/g", Inputs: []Param{{Name: "body", FlowName: "body", In: "body", Type: tString}}}
	if req := build(t, hand, getOp, map[string]any{"body": "x"}); req.Body != nil || req.Header.Get("Content-Type") != "" {
		t.Errorf("GET body %q", req.Body)
	}
}

func TestRequestMediaBinding(t *testing.T) {
	t.Parallel()
	r := reg()
	r.ServiceBinding = map[string]string{"application/xml": "application/json", "text/csv": "text/plain"}
	src := head + "paths:\n" +
		"  /x:\n    post:\n      operationId: postX\n" +
		"      requestBody: {content: {application/xml: {schema: {type: object, properties: {a: {type: string}}}}}}\n" +
		"      responses: {\"200\": {description: ok, content: {application/xml: {schema: {type: object, properties: {b: {type: integer}}}}}}}\n" +
		"  /c:\n    post:\n      operationId: postC\n" +
		"      requestBody: {content: {text/csv: {schema: {type: string}}}}\n" +
		"      responses: " + okText + "\n"
	m := buildDoc(t, r, src)
	x := op(t, m, "postX")
	req := build(t, m, x, map[string]any{"body": map[string]any{"a": "v"}})
	if string(req.Body) != `{"a":"v"}` || req.Header.Get("Content-Type") != "application/xml" || req.Header.Get("Accept") != "application/xml" {
		t.Errorf("bound JSON: %s %q", req.Body, req.Header)
	}
	out, err := MapResponse(m, &x, 200, http.Header{"Content-Type": {"application/xml; charset=utf-8"}}, []byte(`{"b":3,"c":1}`))
	if err != nil {
		t.Fatalf("bound response: %v", err)
	}
	if obj, _ := out["200"].(map[string]any); len(obj) != 1 || obj["b"] != json.Number("3") {
		t.Errorf("bound response %v", out)
	}
	req = build(t, m, op(t, m, "postC"), map[string]any{"body": "a,b\n"})
	if string(req.Body) != "a,b\n" || req.Header.Get("Content-Type") != "text/csv" {
		t.Errorf("bound text: %q %q", req.Body, req.Header.Get("Content-Type"))
	}
}

// TestRequestErrorsHideValues checks that no request error quotes a marker
// placed in a path, a header, the query or the body.
func TestRequestErrorsHideValues(t *testing.T) {
	t.Parallel()
	m := buildDoc(t, reg(), bodyDoc)
	order := op(t, m, "postOrder")
	pm := buildDoc(t, reg(), pathDoc)
	item := op(t, pm, "getItem")
	for label, c := range map[string]struct {
		m  *Model
		o  Operation
		in map[string]any
	}{
		"path":   {pm, item, map[string]any{"id": reqMarker + "/x"}},
		"body":   {m, order, map[string]any{"body": map[string]any{"tags": reqMarker}}},
		"nested": {m, order, map[string]any{"body": map[string]any{"address": map[string]any{"city": []any{reqMarker}}}}},
	} {
		_, err := BuildRequest(c.m, &c.o, c.in)
		if err == nil || strings.Contains(err.Error(), reqMarker) {
			t.Errorf("%s: error %v", label, err != nil)
		}
	}
}
