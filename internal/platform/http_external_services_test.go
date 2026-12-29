package platform

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http/httptest"
	"strings"
	"testing"
)

// Tests of the External Services Setup endpoints (Plan 105 Task 29).
// Requests go through a runtime store, as the credential Setup tests do.
// The test documents hold svcMarker in an example value; every answer but
// the downloads (which are the documents) is kept, and each test checks at
// its end that none holds the marker, printing only whether one did.

const svcMarker = "setup-marker-105-"

const svcNamed = `{"name":"Svc","label":"Svc","kind":"SecuredEndpoint","url":"https://api.example.com/v1","externalCredential":"SetupExt"}`

type svcFixture struct {
	*credFixture
}

// newSvcFixture is a credential fixture with the Named Credential Svc and,
// with worker set, a metadata worker for the tenant's deploys.
func newSvcFixture(t *testing.T, worker bool) *svcFixture {
	t.Helper()
	c := newCredFixture(t)
	t.Cleanup(func() {
		if strings.Contains(c.bodies.String(), svcMarker) {
			t.Errorf("an answer holds the document marker: %v", true)
		}
	})
	if worker {
		startRuleWorker(t, c.f.s, c.f.tenant)
	}
	c.want("POST", "externalCredentials", fmt.Sprintf(setupExtBasic, ""), 201)
	c.want("POST", "namedCredentials", svcNamed, 201)
	return &svcFixture{c}
}

// jsonText is v as JSON text; a string is taken as it is.
func jsonText(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return string(b)
}

// svcText is an answer for a failure message, or a note when it would show
// a marker.
func svcText(s string) string {
	if strings.Contains(s, svcMarker) || strings.Contains(s, credMarker) {
		return "(answer withheld: it holds a marker)"
	}
	return s
}

// do sends body (a string or a value to encode) as the administrator and
// fails unless the status is status. It returns the decoded answer.
func (c *svcFixture) do(method, path string, body any, status int) map[string]any {
	c.t.Helper()
	code, out := c.send(c.f.readFixture, method, path, jsonText(body))
	if code != status {
		c.t.Fatalf("%s %s: %d, want %d: %s", method, path, code, status, svcText(out))
	}
	var v map[string]any
	if out != "" && json.Unmarshal([]byte(out), &v) != nil {
		c.t.Fatalf("%s %s: not a JSON object", method, path)
	}
	return v
}

// list returns the registration list.
func (c *svcFixture) list() []any {
	c.t.Helper()
	code, out := c.send(c.f.readFixture, "GET", "externalServices", "")
	var l []any
	if code != 200 || json.Unmarshal([]byte(out), &l) != nil {
		c.t.Fatalf("list: %d %s", code, svcText(out))
	}
	return l
}

// fail sends as the administrator and checks the status and error code,
// returning the message.
func (c *svcFixture) fail(method, path string, body any, status int, code string) string {
	c.t.Helper()
	got, out := c.send(c.f.readFixture, method, path, jsonText(body))
	var items []map[string]any
	if got != status || json.Unmarshal([]byte(out), &items) != nil || len(items) != 1 || items[0]["errorCode"] != code {
		c.t.Fatalf("%s %s: %d %s, want %d %s", method, path, got, svcText(out), status, code)
	}
	msg, _ := items[0]["message"].(string)
	return msg
}

func getOp(id string, schema map[string]any) map[string]any {
	return map[string]any{"get": map[string]any{"operationId": id, "responses": map[string]any{"200": map[string]any{
		"description": "ok", "content": map[string]any{"application/json": map[string]any{"schema": schema}}}}}}
}

func testDoc(paths map[string]any) string {
	return jsonText(map[string]any{"openapi": "3.0.3", "info": map[string]any{"title": "Orders", "version": "1"}, "paths": paths})
}

// ordersDoc has getA (an object with the marker in an example) and, with
// withB, getB.
func ordersDoc(withB bool) string {
	paths := map[string]any{"/a": getOp("getA", map[string]any{"type": "object", "properties": map[string]any{
		"id": map[string]any{"type": "string", "example": svcMarker + "a"}}})}
	if withB {
		paths["/b"] = getOp("getB", map[string]any{"type": "string"})
	}
	return testDoc(paths)
}

const ordersYAML = "openapi: 3.0.3\ninfo:\n  title: Orders\n  version: \"1\"\npaths:\n  /a:\n    get:\n      operationId: getA\n" +
	"      responses:\n        \"200\":\n          description: ok\n          content:\n            application/json:\n" +
	"              schema:\n                type: string\n"

// createOrders is the body that creates Orders with getA active.
func createOrders() map[string]any {
	return map[string]any{"name": "Orders", "label": "Orders", "namedCredential": "Svc", "schema": ordersDoc(true),
		"operations": []any{map[string]any{"name": "getA", "active": true}}}
}

// operation returns the operation name of a view, or nil.
func operation(view map[string]any, name string) map[string]any {
	for _, o := range credList(view["operations"]) {
		if credObj(o)["name"] == name {
			return credObj(o)
		}
	}
	return nil
}

func TestExternalServiceSetupCRUD(t *testing.T) {
	c := newSvcFixture(t, true)
	got := c.do("POST", "externalServices", createOrders(), 201)
	if got["sourceVersion"] != "3.0.3" || got["sourceFormat"] != "json" || got["activeOperations"] != float64(1) ||
		operation(got, "getA")["active"] != true || operation(got, "getB") == nil || operation(got, "getB")["active"] != false {
		t.Fatalf("created %s", svcText(jsonText(got)))
	}
	t.Run("reads", func(t *testing.T) {
		if l := c.list(); len(l) != 1 || credObj(l[0])["name"] != "Orders" || credObj(l[0])["operations"] != float64(2) {
			t.Errorf("list %s", svcText(jsonText(l)))
		}
		if got := c.do("GET", "externalServices/orders", "", 200); got["name"] != "Orders" {
			t.Errorf("detail %s", svcText(jsonText(got)))
		}
		c.fail("GET", "externalServices/Missing", "", 404, "NOT_FOUND")
		c.fail("GET", "externalServices/Orders/other", "", 404, "NOT_FOUND")
	})
	t.Run("duplicate", func(t *testing.T) {
		c.fail("POST", "externalServices", createOrders(), 400, "DUPLICATE_VALUE")
	})
	t.Run("update", func(t *testing.T) {
		both := map[string]any{"operations": []any{map[string]any{"name": "getA", "active": true}, map[string]any{"name": "getB", "active": true}}}
		if got := c.do("PATCH", "externalServices/Orders", both, 200); got["activeOperations"] != float64(2) {
			t.Errorf("activated %s", svcText(jsonText(got)))
		}
		c.fail("PATCH", "externalServices/Orders", map[string]any{"name": "Other"}, 400, "FIELD_INTEGRITY_EXCEPTION")
		got := c.do("PATCH", "externalServices/Orders", map[string]any{"label": "Orders 2"}, 200)
		if got["label"] != "Orders 2" || got["activeOperations"] != float64(2) {
			t.Errorf("relabelled %s", svcText(jsonText(got)))
		}
	})
	t.Run("yaml", func(t *testing.T) {
		got := c.do("POST", "externalServices", map[string]any{"name": "OrdersYaml", "label": "Y", "namedCredential": "Svc", "schema": ordersYAML}, 201)
		if got["sourceFormat"] != "yaml" {
			t.Errorf("yaml %s", svcText(jsonText(got)))
		}
	})
	t.Run("delete", func(t *testing.T) {
		c.do("DELETE", "externalServices/Orders", "", 204)
		c.fail("GET", "externalServices/Orders", "", 404, "NOT_FOUND")
	})
}

// TestExternalServiceSetupForbidden: without Modify All Data every route
// answers 403, nothing more is stored and the stored registration stays.
func TestExternalServiceSetupForbidden(t *testing.T) {
	c := newSvcFixture(t, true)
	c.do("POST", "externalServices", createOrders(), 201)
	plain := c.f.newUser("plain", "Standard User")
	other := createOrders()
	other["name"] = "Other"
	body := jsonText(other)
	infer := `{"name":"Shop","httpCallout":{"label":"Get","method":"GET","path":"/x","responseSample":"{}"}}`
	for _, r := range []struct{ method, path, body string }{
		{"GET", "externalServices", ""},
		{"POST", "externalServices", body},
		{"POST", "externalServices/validate", body},
		{"POST", "externalServices/httpCallout/infer", infer},
		{"GET", "externalServices/Orders", ""},
		{"PATCH", "externalServices/Orders", `{"label":"Taken"}`},
		{"DELETE", "externalServices/Orders", ""},
		{"GET", "externalServices/Orders/document", ""},
		{"GET", "externalServices/Orders/source", ""},
	} {
		if code, _ := c.send(plain, r.method, r.path, r.body); code != 403 {
			t.Errorf("%s %s without Modify All Data: %d, want 403", r.method, r.path, code)
		}
	}
	if l := c.list(); len(l) != 1 {
		t.Errorf("%d registrations stored, want 1", len(l))
	}
	if got := c.do("GET", "externalServices/Orders", "", 200); got["label"] != "Orders" {
		t.Errorf("Orders after the refused writes: label %v", got["label"])
	}
}

// errorCodes lists a validation's errors as code@pointer.
func errorCodes(v map[string]any) []string {
	var out []string
	for _, e := range credList(v["errors"]) {
		out = append(out, fmt.Sprint(credObj(e)["code"], "@", credObj(e)["pointer"]))
	}
	return out
}

// xmlDoc has postX, whose request body is application/xml.
func xmlDoc() string {
	post := map[string]any{"operationId": "postX",
		"requestBody": map[string]any{"content": map[string]any{"application/xml": map[string]any{"schema": map[string]any{
			"type": "object", "properties": map[string]any{"v": map[string]any{"type": "string"}}}}}},
		"responses": map[string]any{"200": map[string]any{"description": "ok", "content": map[string]any{
			"application/json": map[string]any{"schema": map[string]any{"type": "string"}}}}}}
	return testDoc(map[string]any{"/x": map[string]any{"post": post}})
}

func TestExternalServiceSetupValidate(t *testing.T) {
	c := newSvcFixture(t, false)
	body := func(schema string) map[string]any {
		return map[string]any{"name": "Checked", "label": "Checked", "namedCredential": "Svc", "schema": schema}
	}
	allOf := testDoc(map[string]any{"/a": getOp("getA", map[string]any{"allOf": []any{map[string]any{"type": "object",
		"properties": map[string]any{"v": map[string]any{"type": "string", "example": svcMarker + "b"}}}}})})
	got := c.do("POST", "externalServices/validate", body(allOf), 200)
	codes := errorCodes(got)
	if got["valid"] != false || len(codes) == 0 || !strings.HasPrefix(codes[0], "composition@/") {
		t.Errorf("allOf: valid %v errors %v", got["valid"], codes)
	}
	got = c.do("POST", "externalServices/validate", body(xmlDoc()), 200)
	if got["valid"] != false || jsonText(got["mediaTypes"]) != `["application/xml"]` {
		t.Errorf("xml: valid %v mediaTypes %v errors %v", got["valid"], got["mediaTypes"], errorCodes(got))
	}
	bound := body(xmlDoc())
	bound["serviceBinding"] = `{"compatibleMediaTypes":{"application/xml":"application/json"}}`
	if got = c.do("POST", "externalServices/validate", bound, 200); got["valid"] != true || len(credList(got["operations"])) != 1 {
		t.Errorf("bound xml: valid %v errors %v", got["valid"], errorCodes(got))
	}
	missing := body(ordersDoc(true))
	missing["namedCredential"] = "Nope"
	got = c.do("POST", "externalServices/validate", missing, 200)
	if codes := errorCodes(got); got["valid"] != false || len(codes) != 1 || codes[0] != "field@namedCredential" {
		t.Errorf("missing Named Credential: valid %v errors %v", got["valid"], codes)
	}
	c.fail("POST", "externalServices/validate", "not json", 400, "JSON_PARSER_ERROR")
	if l := c.list(); len(l) != 0 {
		t.Errorf("validate stored %d registrations", len(l))
	}
}

func TestExternalServiceSetupInfer(t *testing.T) {
	c := newSvcFixture(t, true)
	callout := map[string]any{"label": "Get Order", "method": "POST", "path": "/orders/{id}",
		"requestSample": `{"qty":1}`, "responseSample": `{"id":"x","price":1.5}`}
	got := c.do("POST", "externalServices/httpCallout/infer", map[string]any{"name": "Shop", "httpCallout": callout}, 200)
	price := ""
	for _, ty := range credList(got["types"]) {
		for _, f := range credList(credObj(ty)["fields"]) {
			if credObj(f)["name"] == "price" {
				price, _ = credObj(f)["type"].(string)
			}
		}
	}
	if got["valid"] != true || operation(got, "Getx20Order") == nil || price != "Double" || got["document"] == nil {
		t.Fatalf("inferred %s", svcText(jsonText(got)))
	}
	empty := map[string]any{"label": "Get Order", "method": "GET", "path": "/orders", "responseSample": `""`}
	got = c.do("POST", "externalServices/httpCallout/infer", map[string]any{"name": "Shop", "httpCallout": empty}, 200)
	if codes := errorCodes(got); got["valid"] != false || len(codes) != 1 || !strings.HasPrefix(codes[0], "body-empty@") || got["document"] != nil {
		t.Errorf("empty body: valid %v errors %v", got["valid"], codes)
	}
	created := c.do("POST", "externalServices", map[string]any{"name": "Shop", "label": "Shop", "namedCredential": "Svc", "httpCallout": callout}, 201)
	// The detail gives the action label, which differs from the registration's.
	if op := operation(created, "Getx20Order"); created["providerType"] != "SchemaInferred" || op["active"] != true || op["label"] != "Get Order" {
		t.Errorf("created %s", svcText(jsonText(created)))
	}
}

// TestExternalServiceRouteNames shows that the POST-only paths validate and
// httpCallout do not take a registration's name away: its GET, PATCH and
// DELETE reach the registration, and POST validate still validates.
func TestExternalServiceRouteNames(t *testing.T) {
	c := newSvcFixture(t, true)
	callout := map[string]any{"label": "Get", "method": "GET", "path": "/x", "responseSample": `{"id":"x"}`}
	for _, name := range []string{"validate", "httpCallout"} {
		c.do("POST", "externalServices", map[string]any{"name": name, "label": name, "namedCredential": "Svc", "httpCallout": callout}, 201)
		if got := c.do("GET", "externalServices/"+name, nil, 200); got["name"] != name {
			t.Errorf("GET %s: %s", name, svcText(jsonText(got)))
		}
		if got := c.do("PATCH", "externalServices/"+name, map[string]any{"description": "kept"}, 200); got["description"] != "kept" {
			t.Errorf("PATCH %s: %s", name, svcText(jsonText(got)))
		}
	}
	check := map[string]any{"name": "Checked", "label": "Checked", "namedCredential": "Svc", "httpCallout": callout}
	if got := c.do("POST", "externalServices/validate", check, 200); got["valid"] != true {
		t.Errorf("validate beside a registration named validate: %s", svcText(jsonText(got)))
	}
	c.fail("PUT", "externalServices/validate", check, 405, "METHOD_NOT_ALLOWED")
	for _, name := range []string{"validate", "httpCallout"} {
		c.do("DELETE", "externalServices/"+name, nil, 204)
	}
	c.fail("GET", "externalServices/validate", nil, 404, "NOT_FOUND")
}

// guardReader gives one byte and fails the test when read again.
type guardReader struct {
	t *testing.T
	n int
}

func (g *guardReader) Read(p []byte) (int, error) {
	if g.n >= 1 {
		g.t.Errorf("the body was read past its first byte")
		return 0, io.EOF
	}
	if len(p) == 0 {
		return 0, nil
	}
	p[0] = '{'
	g.n++
	return 1, nil
}

func TestSetupBodyCap(t *testing.T) {
	c := newSvcFixture(t, false)
	r := httptest.NewRequest("POST", externalServicesPath, &guardReader{t: t})
	r.ContentLength = externalServiceBodyLimit + 1
	r.Header.Set("Authorization", "Bearer "+c.f.token)
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	c.f.h.ServeHTTP(w, r)
	var items []map[string]any
	if w.Code != 413 || json.Unmarshal(w.Body.Bytes(), &items) != nil || len(items) != 1 || items[0]["errorCode"] != "REQUEST_ENTITY_TOO_LARGE" {
		t.Errorf("over the cap: %d %s", w.Code, svcText(w.Body.String()))
	}
	// A body of no declared length is cut off at the cap and refused.
	r = httptest.NewRequest("POST", externalServicesPath+"/validate", strings.NewReader(strings.Repeat(" ", externalServiceBodyLimit+1)))
	r.ContentLength = -1
	r.Header.Set("Authorization", "Bearer "+c.f.token)
	r.Header.Set("Content-Type", "application/json")
	w = httptest.NewRecorder()
	c.f.h.ServeHTTP(w, r)
	items = nil
	if w.Code != 413 || json.Unmarshal(w.Body.Bytes(), &items) != nil || len(items) != 1 || items[0]["errorCode"] != "REQUEST_ENTITY_TOO_LARGE" {
		t.Errorf("chunked over the cap: %d %s", w.Code, svcText(w.Body.String()))
	}
	head := strings.TrimSuffix(jsonText(map[string]any{"name": "Big", "label": "Big", "namedCredential": "Svc", "schema": ordersDoc(false)}), "}")
	body := head + strings.Repeat(" ", externalServiceBodyLimit-len(head)-1) + "}"
	if len(body) != externalServiceBodyLimit {
		t.Fatalf("body of %d bytes", len(body))
	}
	if code, out := c.send(c.f.readFixture, "POST", "externalServices/validate", body); code != 200 {
		t.Errorf("at the cap: %d %s", code, svcText(out))
	}
}
