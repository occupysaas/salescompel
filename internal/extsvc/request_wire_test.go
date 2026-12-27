// TestRequestOnTheWire sends a request built from a model through the
// callout runtime to a TLS listener on 127.0.0.1, opened through an
// allowlist, and checks what arrives (Review Focus 2 and 3).
package extsvc_test

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"sync"
	"testing"
	"time"

	"salescompel/internal/callout"
	"salescompel/internal/extsvc"
	"salescompel/internal/openapi"
)

// wireDoc has an absolute server URL whose host must not be used, a path,
// a query and a header parameter, and a JSON body.
const wireDoc = "openapi: 3.0.3\ninfo: {title: t, version: \"1\"}\n" +
	"servers: [{url: \"https://other.example.invalid/api\"}]\npaths:\n" +
	"  \"/orders/{id}\":\n    post:\n      operationId: postOrder\n      parameters:\n" +
	"        - {name: id, in: path, required: true, schema: {type: string}}\n" +
	"        - {name: q, in: query, schema: {type: array, items: {type: string}}}\n" +
	"        - {name: X-Trace, in: header, schema: {type: string}}\n" +
	"      requestBody: {content: {application/json: {schema: {type: object, properties: {n: {type: integer}, s: {type: string}}}}}}\n" +
	"      responses: {\"200\": {description: ok, content: {application/json: {schema: {type: object, properties: {n: {type: integer}, s: {type: string}}}}}}}\n"

// wireSource hands out one SecuredEndpoint credential without
// authentication that points at the listener.
type wireSource struct{ url string }

func (s wireSource) Load(_ context.Context, _, _, credential string) (*callout.Loaded, error) {
	if credential != "Api" {
		return nil, nil
	}
	return &callout.Loaded{
		Named: callout.NamedCredential{ID: "0XA000000000001AAA", Name: "Api", Kind: "SecuredEndpoint",
			CalloutStatus: "Enabled", URL: s.url, Revision: 1},
		External:  &callout.ExternalCredential{ID: "0pt000000000001AAA", Name: "Ext", Protocol: "NoAuthentication", Revision: 1},
		Principal: &callout.Principal{ID: "0pu000000000001AAA", Name: "P"},
	}, nil
}

// seen is what the listener received.
type seen struct {
	method, host, path, query string
	header                    http.Header
	body                      []byte
}

func TestRequestOnTheWire(t *testing.T) {
	t.Parallel()
	var mu sync.Mutex
	var got []seen
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		got = append(got, seen{r.Method, r.Host, r.URL.EscapedPath(), r.URL.RawQuery, r.Header.Clone(), body})
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.Write(body)
	}))
	srv.StartTLS()
	t.Cleanup(srv.Close)

	policy, err := callout.ParseAllow("127.0.0.1/32")
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(srv.Certificate())
	client := &callout.Client{Policy: policy, Dialer: &net.Dialer{}, Now: time.Now, Roots: roots, Limits: callout.DefaultLimits()}
	rt := &callout.Runtime{Client: client, Source: wireSource{url: srv.URL + "/root"}}

	res, err := openapi.Convert([]byte(wireDoc), openapi.Options{})
	if err != nil || len(res.Blockers) > 0 {
		t.Fatalf("Convert: %v %+v", err, res)
	}
	m, blockers, err := extsvc.Build(extsvc.Registration{Name: "Reg", SourceVersion: res.SourceVersion}, res.Document)
	if err != nil || len(blockers) > 0 {
		t.Fatalf("Build: %v %+v", err, blockers)
	}
	o := &m.Operations[0]
	in := map[string]any{"id": "a b", "q": []any{"x&y", "z"}, "body": map[string]any{"n": json.Number("4"), "s": "<v>"}}
	for _, p := range o.Inputs {
		if p.Name == "X-Trace" {
			in[p.FlowName] = "t-1"
		}
	}
	req, err := extsvc.BuildRequest(m, o, in)
	if err != nil {
		t.Fatalf("BuildRequest: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	resp, err := rt.Do(ctx, callout.Call{Tenant: "t1", User: "005000000000001AAA", Credential: "Api",
		Method: req.Method, Path: req.Path, Header: req.Header, Body: req.Body})
	if err != nil {
		t.Fatalf("callout: %v", err)
	}
	defer resp.Release()

	mu.Lock()
	if len(got) != 1 {
		mu.Unlock()
		t.Fatalf("the listener saw %d requests, want 1", len(got))
	}
	w := got[0]
	if w.method != http.MethodPost || w.host != srv.Listener.Addr().String() || w.path != "/root/api/orders/a%20b" || w.query != "q=x%26y&q=z" {
		t.Errorf("wire %s %s %s ? %s", w.method, w.host, w.path, w.query)
	}
	if string(w.body) != `{"n":4,"s":"<v>"}` {
		t.Errorf("wire body %s", w.body)
	}
	for name, want := range map[string]string{"X-Trace": "t-1", "Content-Type": "application/json", "Accept": "application/json"} {
		if w.header.Get(name) != want {
			t.Errorf("wire header %s: %q, want %q", name, w.header.Get(name), want)
		}
	}
	mu.Unlock()

	out, err := extsvc.MapResponse(m, o, resp.Status, resp.Header, resp.Body)
	if err != nil {
		t.Fatalf("MapResponse: %v", err)
	}
	want := map[string]any{"responseCode": json.Number("200"), "200": map[string]any{"n": json.Number("4"), "s": "<v>"}}
	if !reflect.DeepEqual(out, want) {
		t.Errorf("outputs %v, want %v", out, want)
	}

	// Accepted special values stay inside their segment on the wire, and the
	// host stays the credential's.
	for value, path := range map[string]string{
		"?": "/root/api/orders/%3F", "#": "/root/api/orders/%23", "ü": "/root/api/orders/%C3%BC",
		"a;b": "/root/api/orders/a%3Bb", "a b": "/root/api/orders/a%20b",
	} {
		req, err := extsvc.BuildRequest(m, o, map[string]any{"id": value})
		if err != nil {
			t.Fatalf("%q: BuildRequest: %v", value, err)
		}
		resp, err := rt.Do(ctx, callout.Call{Tenant: "t1", User: "005000000000001AAA", Credential: "Api",
			Method: req.Method, Path: req.Path, Header: req.Header, Body: req.Body})
		if err != nil {
			t.Fatalf("%q: callout: %v", value, err)
		}
		resp.Release()
		mu.Lock()
		w := got[len(got)-1]
		mu.Unlock()
		if w.path != path || w.host != srv.Listener.Addr().String() || w.query != "" {
			t.Errorf("%q: wire host %s path %s ? %s, want path %s", value, w.host, w.path, w.query, path)
		}
	}
}
