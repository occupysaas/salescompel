package extract

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"
)

func init() { retryDelay = 0 }

func mustClient(t *testing.T, f *fake, tok string) *Client {
	t.Helper()
	c, err := NewClient(f.URL, tok, "65.0", nil)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestNewClientURLRule(t *testing.T) {
	for _, u := range []string{"https://x", "http://127.0.0.1:8080", "http://localhost"} {
		if _, err := NewClient(u, "t", "65.0", nil); err != nil {
			t.Errorf("%s rejected: %v", u, err)
		}
	}
	for _, u := range []string{"http://example.com", "ftp://x", "", "https://", "http://localhost.evil.com",
		"http://127.0.0.1@evil.com", "https://u@x", "http://127.0.0.1.evil.com"} {
		if _, err := NewClient(u, "t", "65.0", nil); err == nil {
			t.Errorf("%q accepted", u)
		}
	}
}

func TestBearerHeader(t *testing.T) {
	f := newFake(t)
	f.expectToken("tok-1")
	f.handle("GET /services/data/v65.0/sobjects", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"ok":true}`)
	})
	var out struct{ OK bool }
	if err := mustClient(t, f, "tok-1").GetJSON(context.Background(), "sobjects", &out); err != nil || !out.OK {
		t.Fatalf("err=%v out=%v", err, out)
	}
	err := mustClient(t, f, "wrong").GetJSON(context.Background(), "sobjects", &out)
	if !errors.Is(err, ErrUnauthorized) {
		t.Fatalf("want unauthorized, got %v", err)
	}
}

func TestRetries(t *testing.T) {
	for _, tc := range []struct {
		fails   int
		wantErr bool
		calls   int
	}{{2, false, 3}, {4, true, 4}} {
		f := newFake(t)
		n := 0
		f.handle("GET /services/data/v65.0/x", func(w http.ResponseWriter, r *http.Request) {
			n++
			if n <= tc.fails {
				w.WriteHeader(503)
				return
			}
			fmt.Fprint(w, `{}`)
		})
		var out map[string]any
		err := mustClient(t, f, "t").GetJSON(context.Background(), "x", &out)
		if (err != nil) != tc.wantErr || len(f.calls()) != tc.calls {
			t.Errorf("fails=%d err=%v calls=%d", tc.fails, err, len(f.calls()))
		}
	}
}

func TestNoRetryOn400(t *testing.T) {
	f := newFake(t)
	f.handle("GET /services/data/v65.0/x", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(400)
		fmt.Fprint(w, `[{"message":"secret text","errorCode":"MALFORMED_QUERY"}]`)
	})
	var out map[string]any
	err := mustClient(t, f, "t").GetJSON(context.Background(), "x", &out)
	var ae *APIError
	if !errors.As(err, &ae) || ae.Code != "MALFORMED_QUERY" || ae.Status != 400 {
		t.Fatalf("got %v", err)
	}
	if strings.Contains(err.Error(), "secret") || len(f.calls()) != 1 {
		t.Fatalf("err=%v calls=%v", err, f.calls())
	}
}

func TestUnauthorized(t *testing.T) {
	f := newFake(t)
	f.handle("GET /services/data/v65.0/x", func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(401) })
	err := mustClient(t, f, "t").GetJSON(context.Background(), "x", new(any))
	if !errors.Is(err, ErrUnauthorized) || len(f.calls()) != 1 {
		t.Fatalf("err=%v calls=%v", err, f.calls())
	}
}

func TestLimit(t *testing.T) {
	f := newFake(t)
	f.handle("GET /services/data/v65.0/x", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(403)
		fmt.Fprint(w, `[{"errorCode":"REQUEST_LIMIT_EXCEEDED","message":"m"}]`)
	})
	err := mustClient(t, f, "t").GetJSON(context.Background(), "x", new(any))
	if !errors.Is(err, ErrLimit) || errors.Is(err, ErrUnauthorized) || len(f.calls()) != 1 {
		t.Fatalf("err=%v calls=%v", err, f.calls())
	}
}

func TestErrorHidesTokenAndQuery(t *testing.T) {
	f := newFake(t)
	f.handle("GET /services/data/v65.0/query", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(400)
		fmt.Fprint(w, `[{"message":"bad SELECT Secret tok-SECRET","errorCode":"MALFORMED_QUERY"}]`)
	})
	c := mustClient(t, f, "tok-SECRET")
	err := c.GetJSON(context.Background(), "query?q=SELECT+Secret", new(any))
	if err == nil {
		t.Fatal("want error")
	}
	for _, bad := range []string{"tok-SECRET", "SELECT", "Secret"} {
		if strings.Contains(err.Error(), bad) {
			t.Errorf("error %q contains %q", err, bad)
		}
	}
	// Connection errors must not leak the URL either.
	f2 := newFake(t)
	c2 := mustClient(t, f2, "tok-SECRET")
	c2.base = "http://127.0.0.1:1"
	err = c2.GetJSON(context.Background(), "query?q=SELECT+Secret", new(any))
	if err == nil || strings.Contains(err.Error(), "Secret") || strings.Contains(err.Error(), "SELECT") {
		t.Errorf("connection error %v", err)
	}
}

func TestOpName(t *testing.T) {
	got := opName("/services/data/v65.0/sobjects/StaticResource/081000000000001AAA/Body?x=1")
	want := "/services/data/v65.0/sobjects/StaticResource/{id}/Body"
	if got != want {
		t.Fatalf("got %s", got)
	}
	if opName("sobjects/ContentDocument/describe") != "sobjects/ContentDocument/describe" {
		t.Fatal("object name treated as id")
	}
}

type testReq struct {
	XMLName xml.Name `xml:"checkRetrieveStatus"`
	ID      string   `xml:"asyncProcessId"`
}

func TestSOAPSessionHeader(t *testing.T) {
	f := newFake(t)
	var got string
	f.handle("POST /services/Soap/m/65.0", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = string(b)
		fmt.Fprint(w, `<?xml version="1.0"?><soapenv:Envelope xmlns:soapenv="http://schemas.xmlsoap.org/soap/envelope/" xmlns="http://soap.sforce.com/2006/04/metadata"><soapenv:Body><checkRetrieveStatusResponse><result><done>true</done></result></checkRetrieveStatusResponse></soapenv:Body></soapenv:Envelope>`)
	})
	var out struct {
		Done string `xml:"result>done"`
	}
	if err := mustClient(t, f, "tok<&1").SOAP(context.Background(), testReq{ID: "09S1"}, &out); err != nil {
		t.Fatal(err)
	}
	if out.Done != "true" {
		t.Fatalf("out=%+v", out)
	}
	for _, want := range []string{"<SessionHeader><sessionId>tok&lt;&amp;1</sessionId></SessionHeader>",
		`xmlns="http://soap.sforce.com/2006/04/metadata"`, "<asyncProcessId>09S1</asyncProcessId>"} {
		if !strings.Contains(got, want) {
			t.Errorf("request lacks %q:\n%s", want, got)
		}
	}
}

func TestSOAPFault(t *testing.T) {
	for _, tc := range []struct {
		code       string
		wantUnauth bool
	}{{"sf:INVALID_SESSION_ID", true}, {"sf:UNKNOWN_EXCEPTION", false}} {
		f := newFake(t)
		f.handle("POST /services/Soap/m/65.0", func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(500)
			fmt.Fprintf(w, `<soapenv:Envelope xmlns:soapenv="http://schemas.xmlsoap.org/soap/envelope/"><soapenv:Body><soapenv:Fault><faultcode>%s</faultcode><faultstring>echo tok-X</faultstring></soapenv:Fault></soapenv:Body></soapenv:Envelope>`, tc.code)
		})
		err := mustClient(t, f, "t").SOAP(context.Background(), testReq{}, new(struct{}))
		var ae *APIError
		if !errors.As(err, &ae) || errors.Is(err, ErrUnauthorized) != tc.wantUnauth {
			t.Fatalf("%s: err=%v", tc.code, err)
		}
		if strings.Contains(err.Error(), "tok-X") || len(f.calls()) != 1 {
			t.Errorf("%s: err=%v calls=%v", tc.code, err, f.calls())
		}
		if !tc.wantUnauth && ae.Code != "UNKNOWN_EXCEPTION" {
			t.Errorf("code %s", ae.Code)
		}
	}
}

func TestGzip(t *testing.T) {
	f := newFake(t)
	f.handle("GET /services/data/v65.0/x", func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
			t.Error("no Accept-Encoding gzip")
		}
		var buf bytes.Buffer
		zw := gzip.NewWriter(&buf)
		zw.Write([]byte(`{"n":7}`))
		zw.Close()
		w.Header().Set("Content-Encoding", "gzip")
		w.Write(buf.Bytes())
	})
	var out struct{ N int }
	if err := mustClient(t, f, "t").GetJSON(context.Background(), "x", &out); err != nil || out.N != 7 {
		t.Fatalf("err=%v out=%v", err, out)
	}
}

func TestRedirectsRefused(t *testing.T) {
	for _, custom := range []bool{false, true} {
		other := newFake(t)
		other.handle("/", func(w http.ResponseWriter, r *http.Request) {})
		f := newFake(t)
		f.handle("POST /services/Soap/m/65.0", func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, other.URL+"/services/Soap/m/65.0", http.StatusTemporaryRedirect)
		})
		f.handle("GET /services/data/v65.0/x", func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, other.URL+"/x", http.StatusFound)
		})
		var hc *http.Client
		if custom {
			hc = &http.Client{}
		}
		c, err := NewClient(f.URL, "tok", "65.0", hc)
		if err != nil {
			t.Fatal(err)
		}
		var ae *APIError
		err = c.SOAP(context.Background(), testReq{}, new(struct{}))
		if !errors.As(err, &ae) || ae.Code != "REDIRECT" {
			t.Fatalf("soap custom=%v err=%v", custom, err)
		}
		err = c.GetJSON(context.Background(), "x", new(any))
		if !errors.As(err, &ae) || ae.Code != "REDIRECT" {
			t.Fatalf("get custom=%v err=%v", custom, err)
		}
		if n := len(other.calls()); n != 0 {
			t.Fatalf("custom=%v: other host got %d requests", custom, n)
		}
		if n := len(f.calls()); n != 2 {
			t.Fatalf("custom=%v: redirects retried, calls=%v", custom, f.calls())
		}
	}
}

func TestDefaultTransportKeepsDialTimeouts(t *testing.T) {
	c, err := NewClient("https://x", "t", "65.0", nil)
	if err != nil {
		t.Fatal(err)
	}
	tr, ok := c.hc.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("transport %T", c.hc.Transport)
	}
	if tr.ResponseHeaderTimeout != 10*time.Minute || tr.TLSHandshakeTimeout == 0 || tr.DialContext == nil || tr.Proxy == nil {
		t.Fatalf("transport %+v", tr)
	}
}
