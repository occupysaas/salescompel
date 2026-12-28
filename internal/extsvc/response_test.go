package extsvc

import (
	"encoding/json"
	"errors"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"testing"
)

// respMarker stands for a value that must never appear in an error.
const respMarker = "Mk7Q2-response-marker"

// respDoc declares, in this order, a range, an exact status, a list output
// and default; Bag has a map field.
const respDoc = head + "paths:\n" +
	"  /items:\n    get:\n      operationId: getItems\n      responses:\n" +
	"        2XX: {description: ok, content: {text/plain: {schema: {type: string}}}}\n" +
	"        \"200\": {description: ok, content: {application/json: {schema: {$ref: '#/components/schemas/Item'}}}}\n" +
	"        \"404\": {description: no, content: {application/json: {schema: {type: array, items: {$ref: '#/components/schemas/Item'}}}}}\n" +
	"        default: {description: other, content: {text/plain: {schema: {type: string}}}}\n" +
	"  /bag:\n    get:\n      operationId: getBag\n      responses:\n" +
	"        \"200\": {description: ok, content: {application/json: {schema: {$ref: '#/components/schemas/Bag'}}}}\n" +
	"components:\n  schemas:\n" +
	"    Item:\n      type: object\n      properties:\n" +
	"        name: {type: string}\n        n: {type: integer}\n        price: {type: number}\n" +
	"        tags: {type: array, items: {type: string}}\n        when: {type: string, format: date}\n" +
	"        ok: {type: boolean}\n" +
	"    Bag:\n      type: object\n      properties: {name: {type: string}}\n      additionalProperties: {type: string}\n"

var (
	jsonHeader = http.Header{"Content-Type": {"application/json"}}
	textHeader = http.Header{"Content-Type": {"text/plain; charset=utf-8"}}
)

// respond maps a response and fails the test on an error.
func respond(t *testing.T, m *Model, o Operation, status int, h http.Header, body string) map[string]any {
	t.Helper()
	out, err := MapResponse(m, &o, status, h, []byte(body))
	if err != nil {
		t.Fatalf("%s %d: %v", o.Name, status, err)
	}
	if out["responseCode"] != json.Number(strconv.Itoa(status)) {
		t.Errorf("%s %d: responseCode %v", o.Name, status, out["responseCode"])
	}
	if len(out) != 2 {
		t.Errorf("%s %d: outputs %v, want responseCode and one more", o.Name, status, out)
	}
	return out
}

// callErr checks that err is a CallError with code whose text holds every
// of named and none of hidden.
func callErr(t *testing.T, label string, err error, code string, named []string, hidden ...string) {
	t.Helper()
	var ce *CallError
	if !errors.As(err, &ce) || ce.Code != code {
		t.Errorf("%s: want %s, got %v", label, code, err)
		return
	}
	for _, n := range named {
		if !strings.Contains(err.Error(), n) {
			t.Errorf("%s: %q doesn't name %q", label, err.Error(), n)
		}
	}
	for _, h := range hidden {
		if strings.Contains(err.Error(), h) {
			t.Errorf("%s: the error holds a value", label)
		}
	}
}

func TestResponseStatusOrder(t *testing.T) {
	t.Parallel()
	m := buildDoc(t, reg(), respDoc)
	items := op(t, m, "getItems")
	if out := respond(t, m, items, 200, jsonHeader, `{"name":"a"}`); !reflect.DeepEqual(out["200"], map[string]any{"name": "a"}) {
		t.Errorf("200: %v", out)
	}
	if out := respond(t, m, items, 201, textHeader, " hi there "); out["2XX"] != " hi there " {
		t.Errorf("201: %v", out)
	}
	if out := respond(t, m, items, 404, jsonHeader, `[{"n":1},null]`); !reflect.DeepEqual(out["404"], []any{map[string]any{"n": json.Number("1")}, nil}) {
		t.Errorf("404: %v", out)
	}
	if out := respond(t, m, items, 500, textHeader, "boom"); out["default"] != "boom" {
		t.Errorf("500: %v", out)
	}
	// A JSON string fills a String output as its text.
	if out := respond(t, m, items, 503, jsonHeader, `"a \"q\""`); out["default"] != `a "q"` {
		t.Errorf("503: %v", out)
	}
	if out := respond(t, m, items, 200, jsonHeader, " "); out["200"] != nil {
		t.Errorf("empty body: %v", out)
	}
	bag := op(t, m, "getBag")
	_, err := MapResponse(m, &bag, 404, http.Header{"X-Secret": {respMarker}}, []byte(respMarker))
	callErr(t, "undeclared", err, CodeUnexpectedStatus, []string{"getBag", "404"}, respMarker)
}

func TestResponseSchemaInferred(t *testing.T) {
	t.Parallel()
	o := Operation{Name: "callIt", Outputs: []Output{{Name: "responseCode", Type: tInteger}, {Name: "default", Type: tString}}}
	inferred := &Model{ProviderType: ProviderSchemaInferred, Types: map[string]*Type{}}
	if out := respond(t, inferred, o, 200, textHeader, "ok"); out["default"] != "ok" {
		t.Errorf("200: %v", out)
	}
	for _, status := range []int{300, 302, 404, 500} {
		_, err := MapResponse(inferred, &o, status, textHeader, []byte(respMarker))
		callErr(t, "inferred "+strconv.Itoa(status), err, CodeUnexpectedStatus, []string{"callIt", strconv.Itoa(status)}, respMarker)
	}
	custom := &Model{ProviderType: ProviderCustom, Types: map[string]*Type{}}
	if out := respond(t, custom, o, 302, textHeader, "moved"); out["default"] != "moved" {
		t.Errorf("custom 302: %v", out)
	}
	// The model carries the registration's provider type.
	m := buildDoc(t, Registration{Name: regName, ProviderType: ProviderSchemaInferred}, respDoc)
	items := op(t, m, "getItems")
	_, err := MapResponse(m, &items, 404, jsonHeader, []byte("[]"))
	callErr(t, "built inferred", err, CodeUnexpectedStatus, []string{"getItems"})
}

// nest returns n nested JSON lists.
func nest(n int) string { return strings.Repeat("[", n) + strings.Repeat("]", n) }

func TestResponseDecodeLimits(t *testing.T) {
	t.Parallel()
	m := buildDoc(t, reg(), respDoc)
	items := op(t, m, "getItems")
	// A body of a few MB (the callout runtime bounds what arrives): 50,000
	// unknown properties and a list of 300,000 items decode into the
	// declared field only.
	var large strings.Builder
	large.WriteString(`{"name":"big"`)
	for i := 0; i < 50000; i++ {
		large.WriteString(`,"k` + strconv.Itoa(i) + `":"` + respMarker + `"`)
	}
	large.WriteString(`,"junk":[` + strings.Repeat("1,", 300000) + `1]}`)
	if out := respond(t, m, items, 200, jsonHeader, large.String()); !reflect.DeepEqual(out["200"], map[string]any{"name": "big"}) {
		t.Errorf("large body: %.200v", out["200"])
	}
	long := strings.Repeat(respMarker, 4096)
	body := `{"name":"a","n":3,"price":-1.5e2,"tags":["x"],"when":"2026-01-02","ok":true,` +
		`"junk":{"deep":[1,2,{"z":"` + long + `"}]},"more":"` + long + `"}`
	want := map[string]any{"name": "a", "n": json.Number("3"), "price": json.Number("-1.5e2"),
		"tags": []any{"x"}, "when": "2026-01-02", "ok": true}
	if out := respond(t, m, items, 200, jsonHeader, body); !reflect.DeepEqual(out["200"], want) {
		t.Errorf("unknown properties: %v", out["200"])
	}
	// The object is level 1; 63 lists under it make 64 levels.
	respond(t, m, items, 200, jsonHeader, `{"junk":`+nest(63)+`}`)
	_, err := MapResponse(m, &items, 200, jsonHeader, []byte(`{"junk":`+nest(64)+`}`))
	callErr(t, "65 levels", err, CodeInvalidResponse, []string{"getItems", "nested too deeply"})

	bag := op(t, m, "getBag")
	out := respond(t, m, bag, 200, jsonHeader, `{"name":"a","x" : {"k" : [1, 2]},"y":null,"z":"s"}`)
	got, _ := out["200"].(map[string]any)
	if len(got) != 4 || got["name"] != "a" {
		t.Fatalf("map field: %v", out["200"])
	}
	for key, raw := range map[string]string{"x": `{"k" : [1, 2]}`, "y": "null", "z": `"s"`} {
		if r, ok := got[key].(json.RawMessage); !ok || string(r) != raw {
			t.Errorf("map member %s: %#v, want %s", key, got[key], raw)
		}
	}
}

func TestResponseMismatch(t *testing.T) {
	t.Parallel()
	m := buildDoc(t, reg(), respDoc)
	items := op(t, m, "getItems")
	for _, c := range []struct {
		label, body, path string
		status            int
	}{
		{"string for a number", `{"n":"` + respMarker + `"}`, `"n"`, 200},
		{"number for a string", `{"name":12345}`, `"name"`, 200},
		{"item of a list", `{"tags":["a",{"k":"` + respMarker + `"}]}`, `"tags[1]"`, 200},
		{"nested in a list", `[{"name":"a"},{"ok":"` + respMarker + `"}]`, `"[1].ok"`, 404},
		{"fraction for an integer", `{"n":1.5}`, `"n"`, 200},
		{"huge exponent", `{"price":1e999999999}`, `"price"`, 200},
		{"too many digits", `{"price":` + strings.Repeat("9", maxDigits+1) + `}`, `"price"`, 200},
		{"too many fraction digits", `{"price":0.` + strings.Repeat("0", maxDigits) + `1}`, `"price"`, 200},
		{"list for an object", `["` + respMarker + `"]`, "", 200},
	} {
		_, err := MapResponse(m, &items, c.status, jsonHeader, []byte(c.body))
		named := []string{"getItems"}
		if c.path != "" {
			named = append(named, c.path)
		}
		callErr(t, c.label, err, CodeInvalidResponse, named, respMarker, "12345", "1e999999999")
	}
	atLimit := `{"price":0.` + strings.Repeat("9", maxDigits-1) + `e2}`
	if _, err := MapResponse(m, &items, 200, jsonHeader, []byte(atLimit)); err != nil {
		t.Errorf("a number of %d digits: %v", maxDigits, err)
	}
	for label, body := range map[string]string{
		"not JSON":      `{"name":"` + respMarker,
		"trailing data": `{"name":"a"} {"x":"` + respMarker + `"}`,
	} {
		_, err := MapResponse(m, &items, 200, jsonHeader, []byte(body))
		callErr(t, label, err, CodeInvalidResponse, []string{"getItems"}, respMarker)
	}
	_, err := MapResponse(m, &items, 500, textHeader, []byte("a\xffb"))
	callErr(t, "invalid text", err, CodeInvalidResponse, []string{"getItems"})
}
