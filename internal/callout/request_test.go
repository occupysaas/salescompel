// Tests of Runtime.Do without a database: the callout URL (Review Focus 3),
// the credential's state and the user's principal, and the helpers the
// other tests of Do share. A fake Source stands in for the tables and keeps
// every Loaded it hands out, so tests can check that the secrets were
// cleared; listeners are TLS servers on 127.0.0.1 opened through an
// allowlist. Tests print only whether a marker was found, never a secret.
package callout

import (
	"context"
	"crypto/x509"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"salescompel/internal/calloutpath"
)

// secretMarker stands for a secret; tests report only whether it was found.
const secretMarker = "Mk7Q2-secret-marker"

const testUser = "005000000000001AAA"

type fakeSource struct {
	mu      sync.Mutex
	tenants map[string]*Loaded
	err     error
	handed  []*Loaded
}

func newSource(tenant string, l *Loaded) *fakeSource {
	return &fakeSource{tenants: map[string]*Loaded{tenant: l}}
}

func (f *fakeSource) Load(_ context.Context, tenant, _, credential string) (*Loaded, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	l := f.tenants[tenant]
	if l == nil || !foldEqual(l.Named.Name, credential) {
		return nil, nil
	}
	cp := copyLoaded(l)
	f.handed = append(f.handed, cp)
	return cp, nil
}

// change edits tenant's credential as a Setup save would.
func (f *fakeSource) change(tenant string, fn func(*Loaded)) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn(f.tenants[tenant])
}

// allCleared reports whether every secret handed out is zeroed.
func (f *fakeSource) allCleared() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, l := range f.handed {
		for _, s := range l.Secrets {
			for _, b := range s.Value {
				if b != 0 {
					return false
				}
			}
		}
	}
	return true
}

func copyLoaded(l *Loaded) *Loaded {
	cp := *l
	cp.Named.Headers = append([]Header(nil), l.Named.Headers...)
	if l.External != nil {
		ec := *l.External
		ec.Parameters = append([]Parameter(nil), l.External.Parameters...)
		cp.External = &ec
	}
	if l.Principal != nil {
		pr := *l.Principal
		cp.Principal = &pr
	}
	cp.Secrets = make([]OpenSecret, len(l.Secrets))
	for i, s := range l.Secrets {
		s.Value = append([]byte(nil), s.Value...)
		cp.Secrets[i] = s
	}
	return &cp
}

func sec(name, value string) OpenSecret {
	return OpenSecret{ID: "0XS00000000000" + strings.ToUpper(name[:1]) + "AAA", Name: name, ChangedAt: time.Unix(1700000000, 0), Value: []byte(value)}
}

// secured is the SecuredEndpoint Api over the External Credential Ext with
// the principal P; generation is off.
func secured(target, protocol string, secrets ...OpenSecret) *Loaded {
	return &Loaded{
		Named:     NamedCredential{ID: "0XA000000000001AAA", Name: "Api", Kind: kindSecured, CalloutStatus: statusEnabled, URL: target, Revision: 1},
		External:  &ExternalCredential{ID: "0pt000000000001AAA", Name: "Ext", Protocol: protocol, Revision: 1},
		Principal: &Principal{ID: "0pu000000000001AAA", Name: "P"},
		Secrets:   secrets,
	}
}

// legacyPassword is the Legacy Password credential Api with generation on.
func legacyPassword(target, username, password string) *Loaded {
	return &Loaded{
		Named: NamedCredential{ID: "0XA000000000002AAA", Name: "Api", Kind: kindLegacy, CalloutStatus: statusEnabled, URL: target,
			GenerateAuthorizationHeader: true, PrincipalType: "NamedUser", Protocol: protoPassword, Username: username, Revision: 1},
		Secrets: []OpenSecret{sec("Password", password)},
	}
}

type seenRequest struct {
	path, query string
	header      http.Header
	body        []byte
}

// echoServer records every request and answers with status(n), n counting
// from 1, and the request body.
type echoServer struct {
	*testServer
	mu     sync.Mutex
	reqs   []seenRequest
	status func(n int) int
}

func startEcho(t *testing.T) *echoServer {
	t.Helper()
	e := &echoServer{}
	e.testServer = startServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		e.mu.Lock()
		e.reqs = append(e.reqs, seenRequest{path: r.URL.EscapedPath(), query: r.URL.RawQuery, header: r.Header.Clone(), body: body})
		n, status := len(e.reqs), e.status
		e.mu.Unlock()
		code := http.StatusOK
		if status != nil {
			code = status(n)
		}
		w.WriteHeader(code)
		w.Write(body)
	}), true)
	return e
}

func (e *echoServer) setStatus(status func(n int) int) {
	e.mu.Lock()
	e.status = status
	e.mu.Unlock()
}

func (e *echoServer) hits() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.reqs)
}

func (e *echoServer) last() seenRequest {
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.reqs) == 0 {
		return seenRequest{header: http.Header{}}
	}
	return e.reqs[len(e.reqs)-1]
}

// newRuntime returns a runtime whose client trusts servers and opens
// 127.0.0.1.
func newRuntime(t *testing.T, src Source, servers ...*testServer) *Runtime {
	t.Helper()
	c := testClient(t, "127.0.0.1/32", nil)
	pool := x509.NewCertPool()
	for _, s := range servers {
		pool.AddCert(s.Certificate())
	}
	c.Roots = pool
	return &Runtime{Client: c, Source: src}
}

func doCall(t *testing.T, r *Runtime, call Call) (*Response, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if call.Tenant == "" {
		call.Tenant = "t1"
	}
	if call.Credential == "" {
		call.Credential = "Api"
	}
	if call.User == "" {
		call.User = testUser
	}
	return r.Do(ctx, call)
}

// markerIn reports whether err's text holds any of markers.
func markerIn(err error, markers ...string) bool {
	if err == nil {
		return false
	}
	for _, m := range markers {
		if strings.Contains(err.Error(), m) {
			return true
		}
	}
	return false
}

func TestParseCalloutURL(t *testing.T) {
	t.Parallel()
	for in, want := range map[string][2]string{
		"callout:Api":              {"Api", ""},
		"CALLOUT:Api_2/v1/x?a=1":   {"Api_2", "/v1/x?a=1"},
		"callout:Api?x=1&y=%20":    {"Api", "?x=1&y=%20"},
		"callout:Api/a//b/.x/x..":  {"Api", "/a//b/.x/x.."},
		"callout:Api/%41%7e/?q=%3": {"", ""},
	} {
		name, rest, err := ParseCalloutURL(in)
		if want[0] == "" {
			if kindOf(err) != KindConfig {
				t.Errorf("%q: want config, got %s", in, kindOf(err))
			}
			continue
		}
		if err != nil || name != want[0] || rest != want[1] {
			t.Errorf("%q: got %q %q %v", in, name, rest, err)
		}
	}
	for _, in := range []string{
		"callout:Api@evil.example", "callout:Api//evil.example/x", "callout:Api/../x", "callout:Api/a/..",
		"callout:Api/./x", "callout:Api/%2e%2E/x", "callout:Api/%2e/x", "callout:Api/a%2Fevil", "callout:Api/a%2fevil",
		"callout:Api/a%40evil", "callout:Api/a%5Cevil", "callout:Api/a\\evil", "callout:Api/a#evil", "callout:Api/a evil",
		"callout:Api/a\r\nX-evil: 1", "callout:Api/a\x00evil", "callout:Api/a\tevil", "callout:Api:8443/evil",
		"callout:Api.evil/x", "callout:", "callout:/evil", "callout:9Api", "callout:Api/%zzevil", "callout:Api/%2",
		"callout:Api/a@evil?q=1", "callout:Api?q=a\\evil", "https://evil.example/x", "callout:Api/\u00e9evil",
		"callout:Api/%252e%252e/x", "callout:Api/a%252Fevil",
	} {
		_, _, err := ParseCalloutURL(in)
		if kindOf(err) != KindConfig {
			t.Errorf("%q: want config, got %s", in, kindOf(err))
		}
		if markerIn(err, "evil") {
			t.Errorf("%q: the refused text is in the error", in)
		}
	}
}

func TestCalloutURL(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ base, rest, want string }{
		{"https://h.example.com/v1/", "/x", "https://h.example.com/v1/x"},
		{"https://h.example.com/v1", "/x/", "https://h.example.com/v1/x/"},
		{"https://h.example.com", "", "https://h.example.com"},
		{"https://h.example.com", "/x", "https://h.example.com/x"},
		{"https://h.example.com/v1?k=1", "?q=2", "https://h.example.com/v1?k=1&q=2"},
		{"https://h.example.com/v1?k=1", "/x?q=2", "https://h.example.com/v1/x?k=1&q=2"},
		{"https://h.example.com/v1", "?", "https://h.example.com/v1"},
		{"HTTPS://H.Example.com:8443/a", "/b", "https://H.Example.com:8443/a/b"},
		{"https://h.example.com/a%20b", "/c", "https://h.example.com/a%20b/c"},
		// The query may name an e-mail address or a path; the host stays.
		{"https://h.example.com/v1", "?to=a@evil.example", "https://h.example.com/v1?to=a@evil.example"},
		{"https://h.example.com/v1", "/x?to=a%40evil.example&p=%2F%2Fevil%5C", "https://h.example.com/v1/x?to=a%40evil.example&p=%2F%2Fevil%5C"},
	} {
		if !calloutpath.CheckRest(c.rest) {
			t.Errorf("%s: CheckRest refused it", c.rest)
		}
		got, ok := buildURL(c.base, c.rest)
		if !ok || got != c.want {
			t.Errorf("%s + %s: got %q %v, want %q", c.base, c.rest, got, ok, c.want)
		}
	}
	for _, base := range []string{"https://user:pw@h.example.com/", "https://user@h.example.com", "https://h.example.com/#f",
		"ftp://h.example.com/", "/relative", "https:opaque", "https://"} {
		if _, ok := buildURL(base, "/x"); ok {
			t.Errorf("credential URL %q accepted", base)
		}
	}

	srv := startEcho(t)
	src := newSource("t1", secured(srv.URL+"/base?a=1", protoNone))
	r := newRuntime(t, src, srv.testServer)
	if _, err := doCall(t, r, Call{Path: "/x/y?b=2"}); err != nil {
		t.Fatalf("callout: %s", kindOf(err))
	}
	if got := srv.last(); got.path != "/base/x/y" || got.query != "a=1&b=2" {
		t.Errorf("path %q query %q", got.path, got.query)
	}
	for _, path := range []string{"@evil", "//evil", "/../", "/a/%2E%2e", "/%2Fevil", "/%40evil", "/a\\evil", "x", "/a#evil", ":8443", ":8443/x"} {
		if _, err := doCall(t, r, Call{Path: path}); kindOf(err) != KindConfig || markerIn(err, "evil") {
			t.Errorf("path %q: want config without the path, got %s", path, kindOf(err))
		}
	}
	src.change("t1", func(l *Loaded) { l.Named.URL = strings.Replace(srv.URL, "https://", "https://user@", 1) })
	if _, err := doCall(t, r, Call{}); kindOf(err) != KindConfig {
		t.Errorf("credential URL with userinfo: want config, got %s", kindOf(err))
	}
	if n := srv.hits(); n != 1 {
		t.Errorf("the endpoint was reached %d times, want 1", n)
	}
}

func TestCalloutCredentialState(t *testing.T) {
	t.Parallel()
	srv := startEcho(t)
	src := newSource("t1", secured(srv.URL, protoNone))
	r := newRuntime(t, src, srv.testServer)
	if _, err := doCall(t, r, Call{Method: http.MethodPost, Body: []byte("x")}); err != nil {
		t.Fatalf("enabled credential: %s", kindOf(err))
	}
	if _, err := doCall(t, r, Call{Credential: "Missing"}); kindOf(err) != KindConfig {
		t.Errorf("missing credential: want config, got %s", kindOf(err))
	}
	if _, err := doCall(t, r, Call{Method: "TRACE"}); kindOf(err) != KindConfig {
		t.Errorf("TRACE: want config, got %s", kindOf(err))
	}
	if _, err := doCall(t, r, Call{Timeout: 10 * time.Minute}); kindOf(err) != KindConfig {
		t.Errorf("timeout over the maximum: want config, got %s", kindOf(err))
	}
	src.change("t1", func(l *Loaded) { l.Named.CalloutStatus = "Disabled" })
	if _, err := doCall(t, r, Call{}); kindOf(err) != KindConfig {
		t.Errorf("disabled credential: want config, got %s", kindOf(err))
	}
	src.change("t1", func(l *Loaded) { l.Named.CalloutStatus = statusEnabled; l.Principal = nil })
	_, err := doCall(t, r, Call{})
	var ce *Error
	if !errors.As(err, &ce) || ce.Kind != KindAccess || ce.External != "Ext" || !strings.Contains(err.Error(), "external credential Ext") {
		t.Errorf("no principal: want access naming Ext, got %v", err)
	}
	src.change("t1", func(l *Loaded) { l.Principal = &Principal{ID: "0pu000000000001AAA", Name: "P"}; l.External = nil })
	if _, err := doCall(t, r, Call{}); kindOf(err) != KindConfig {
		t.Errorf("SecuredEndpoint without its External Credential: want config, got %s", kindOf(err))
	}
	src.err = errors.New("load failed " + secretMarker)
	if _, err := doCall(t, r, Call{}); kindOf(err) != KindConfig || markerIn(err, secretMarker) {
		t.Errorf("source error: want config without its text, got %s", kindOf(err))
	}
	if n := srv.hits(); n != 1 {
		t.Errorf("the endpoint was reached %d times, want 1", n)
	}
}
