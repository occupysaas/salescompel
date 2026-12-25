// Tests of the guarded dial and the transport, without a database: the
// address check runs on the address actually dialed (changing DNS answers,
// several answers), schemes and plain http, private token endpoints,
// redirects, proxy variables and TLS. Refusals happen in the dialer's
// Control function before any connect, so refused cases send nothing on the
// network; listeners count every connection they accept.
package callout

import (
	"crypto/tls"
	"crypto/x509"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
)

func TestDialerChecksDialedAddress(t *testing.T) {
	t.Parallel()
	srv := startServer(t, http.HandlerFunc(okHandler), true)
	url := "https://example.com:" + srv.port() + "/"

	// A name answering only loopback, nothing allowlisted.
	c := testClient(t, "", srv)
	c.Resolver = &fakeResolver{answers: [][]netip.Addr{addrs("127.0.0.1")}}
	if _, err := get(t, c, "t1", url, nil); kindOf(err) != KindAddress {
		t.Errorf("loopback answer: want address, got %s", kindOf(err))
	}

	// Several answers: an allowed address that refuses the connection, then
	// the listener's address, which the policy refuses.
	c = testClient(t, "127.0.0.2/32", srv)
	c.Resolver = &fakeResolver{answers: [][]netip.Addr{addrs("127.0.0.2", "127.0.0.1")}}
	if _, err := get(t, c, "t1", url, nil); kindOf(err) != KindAddress {
		t.Errorf("allowed then refused answer: want address, got %s", kindOf(err))
	}
	c = testClient(t, "", srv)
	c.Resolver = &fakeResolver{answers: [][]netip.Addr{addrs("203.0.113.5", "127.0.0.1")}}
	if _, err := get(t, c, "t1", url, nil); kindOf(err) != KindAddress {
		t.Errorf("two refused answers: want address, got %s", kindOf(err))
	}

	// A resolver whose second answer is 127.0.0.1: the first is dialed (and
	// refused by nobody listening), the second is refused in Control.
	c = testClient(t, "127.0.0.2/32", srv)
	c.Resolver = &fakeResolver{answers: [][]netip.Addr{addrs("127.0.0.2"), addrs("127.0.0.1")}}
	if _, err := get(t, c, "t1", url, nil); kindOf(err) != KindTransport {
		t.Errorf("first answer: want transport, got %s", kindOf(err))
	}
	if _, err := get(t, c, "t1", url, nil); kindOf(err) != KindAddress {
		t.Errorf("second answer: want address, got %s", kindOf(err))
	}
	if n := srv.conns.Load(); n != 0 {
		t.Fatalf("listener accepted %d connections from refused dials", n)
	}

	// A refused answer before an allowed one: the allowed one connects, and
	// the dialer's own Control runs only after the check passed.
	var controls atomic.Int32
	c = testClient(t, "127.0.0.1/32", srv)
	c.Resolver = &fakeResolver{answers: [][]netip.Addr{addrs("203.0.113.5", "127.0.0.1")}}
	c.Dialer = &net.Dialer{Control: func(string, string, syscall.RawConn) error {
		controls.Add(1)
		return nil
	}}
	resp, err := get(t, c, "t1", url, nil)
	if err != nil || resp.Status != http.StatusOK {
		t.Fatalf("allowed answer: got kind %s", kindOf(err))
	}
	if controls.Load() != 1 || srv.conns.Load() != 1 {
		t.Errorf("own Control ran %d times, %d connections; want 1 and 1", controls.Load(), srv.conns.Load())
	}

	// An IP literal is never resolved.
	r := &fakeResolver{}
	c = testClient(t, "127.0.0.1/32", srv)
	c.Resolver = r
	if _, err := get(t, c, "t1", srv.URL, nil); err != nil || r.count() != 0 {
		t.Errorf("IP literal: kind %s, %d lookups", kindOf(err), r.count())
	}
}

func TestPortsAndSchemes(t *testing.T) {
	t.Parallel()
	plain := startServer(t, http.HandlerFunc(okHandler), false)
	r := &fakeResolver{answers: [][]netip.Addr{addrs("127.0.0.1")}}
	c := testClient(t, "", nil)
	c.Resolver = r
	for _, url := range []string{
		plain.URL + "/", "http://plain.test:" + plain.port() + "/",
		"ftp://127.0.0.1:" + plain.port() + "/", "gopher://plain.test/",
	} {
		if _, err := get(t, c, "t1", url, nil); kindOf(err) != KindAddress {
			t.Errorf("not allowlisted: want address, got %s", kindOf(err))
		}
	}
	if r.count() != 0 || plain.conns.Load() != 0 {
		t.Errorf("refused before dialing: %d lookups, %d connections", r.count(), plain.conns.Load())
	}

	// A name over http with only another range allowlisted: refused in Control.
	c = testClient(t, "127.0.0.2/32", nil)
	c.Resolver = &fakeResolver{answers: [][]netip.Addr{addrs("127.0.0.1")}}
	if _, err := get(t, c, "t1", "http://plain.test:"+plain.port()+"/", nil); kindOf(err) != KindAddress {
		t.Errorf("name over http outside the range: want address, got %s", kindOf(err))
	}
	if plain.conns.Load() != 0 {
		t.Error("refused plain http dial connected")
	}

	// Allowlisted listener by range and by host name.
	c = testClient(t, "127.0.0.1/32", nil)
	if resp, err := get(t, c, "t1", plain.URL+"/", nil); err != nil || resp.Status != http.StatusOK {
		t.Errorf("allowlisted range over http: kind %s", kindOf(err))
	}
	// An allowlisted name never opens loopback by itself: its answer is
	// refused in Control, and only a range entry beside it opens the address.
	before := plain.conns.Load()
	c = testClient(t, "Plain.Test.", nil)
	loop := &fakeResolver{answers: [][]netip.Addr{addrs("127.0.0.1")}}
	c.Resolver = loop
	_, err := get(t, c, "t1", "http://plain.test:"+plain.port()+"/", nil)
	if kindOf(err) != KindAddress || !strings.HasSuffix(err.Error(), ": "+reasonSpecial) || loop.count() != 1 {
		t.Errorf("allowlisted host answering loopback: want special-purpose refusal after one lookup, got %v after %d", err, loop.count())
	}
	if plain.conns.Load() != before {
		t.Error("allowlisted host answering loopback connected")
	}
	sub := &fakeResolver{answers: [][]netip.Addr{addrs("127.0.0.1")}}
	c.Resolver = sub
	if _, err := get(t, c, "t1", "http://sub.plain.test:"+plain.port()+"/", nil); kindOf(err) != KindAddress || sub.count() != 0 {
		t.Errorf("subdomain of an allowlisted host: want address before lookup, got %s after %d lookups", kindOf(err), sub.count())
	}
	c = testClient(t, "Plain.Test.,127.0.0.1", nil)
	c.Resolver = &fakeResolver{answers: [][]netip.Addr{addrs("127.0.0.1")}}
	if resp, err := get(t, c, "t1", "http://plain.test:"+plain.port()+"/", nil); err != nil || resp.Status != http.StatusOK {
		t.Errorf("allowlisted host and address over http: kind %s", kindOf(err))
	}
}

func TestTokenURLPrivateRefused(t *testing.T) {
	t.Parallel()
	srv := startServer(t, http.HandlerFunc(okHandler), true)
	c := testClient(t, "", srv)
	c.Resolver = &fakeResolver{answers: [][]netip.Addr{addrs("10.0.0.5")}}
	for _, url := range []string{
		"https://169.254.169.254/latest/token", "https://10.0.0.1/oauth/token",
		"https://[fd00::1]/token", "https://[::ffff:127.0.0.1]:" + srv.port() + "/token",
		"https://token.internal/oauth2/token", srv.URL + "/token",
	} {
		req, _ := http.NewRequest(http.MethodPost, url, strings.NewReader("grant_type=client_credentials"))
		if _, err := sendReq(t, c, "t1", req, 0, nil); kindOf(err) != KindAddress {
			t.Errorf("private token endpoint: want address, got %s", kindOf(err))
		}
	}
	if srv.conns.Load() != 0 {
		t.Error("a private token endpoint was reached")
	}
}

func TestNoRedirects(t *testing.T) {
	t.Parallel()
	target := startServer(t, http.HandlerFunc(okHandler), true)
	redirect := startServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/landed", http.StatusFound)
	}), true)
	c := testClient(t, "127.0.0.1/32", redirect)
	resp, err := get(t, c, "t1", redirect.URL+"/start", nil)
	if err != nil || resp.Status != http.StatusFound || resp.Header.Get("Location") == "" {
		t.Fatalf("want the 302 as the response, got kind %s", kindOf(err))
	}
	if target.conns.Load() != 0 {
		t.Error("the redirect target was reached")
	}
}

// TestProxyIgnored is not parallel: it sets proxy variables.
func TestProxyIgnored(t *testing.T) {
	var hits atomic.Int32
	proxy := startServer(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusBadGateway)
	}), false)
	for _, name := range []string{"HTTP_PROXY", "HTTPS_PROXY", "ALL_PROXY", "http_proxy", "https_proxy", "all_proxy"} {
		t.Setenv(name, proxy.URL)
	}
	t.Setenv("NO_PROXY", "")
	t.Setenv("no_proxy", "")
	srv := startServer(t, http.HandlerFunc(okHandler), true)
	env := map[string]string{EnvAllow: "127.0.0.1/32"}
	c, err := NewClient(func(name string) (string, bool) {
		v, ok := env[name]
		return v, ok
	})
	if err != nil {
		t.Fatal(err)
	}
	pool := x509.NewCertPool()
	pool.AddCert(srv.Certificate())
	c.Roots = pool
	// A name, not a loopback literal, so a proxy-reading transport would use it.
	c.Resolver = &fakeResolver{answers: [][]netip.Addr{addrs("127.0.0.1")}}
	for _, url := range []string{"https://example.com:" + srv.port() + "/", srv.URL + "/"} {
		resp, err := get(t, c, "t1", url, nil)
		if err != nil || resp.Status != http.StatusOK {
			t.Errorf("direct call: kind %s", kindOf(err))
		}
	}
	if hits.Load() != 0 || proxy.conns.Load() != 0 {
		t.Error("the proxy was used")
	}
}

func TestTLSRefusals(t *testing.T) {
	t.Parallel()
	old := httptestTLS(t, &tls.Config{MinVersion: tls.VersionTLS10, MaxVersion: tls.VersionTLS11})
	c := testClient(t, "127.0.0.1/32", old)
	if _, err := get(t, c, "t1", old.URL, nil); kindOf(err) != KindTransport {
		t.Errorf("TLS 1.1 server: want transport, got %s", kindOf(err))
	}
	srv := startServer(t, http.HandlerFunc(okHandler), true)
	untrusted := testClient(t, "127.0.0.1/32", nil)
	untrusted.Roots = x509.NewCertPool()
	if _, err := get(t, untrusted, "t1", srv.URL, nil); kindOf(err) != KindTransport {
		t.Errorf("untrusted certificate: want transport, got %s", kindOf(err))
	}
	// The certificate does not name this host.
	named := testClient(t, "127.0.0.1/32", srv)
	named.Resolver = &fakeResolver{answers: [][]netip.Addr{addrs("127.0.0.1")}}
	if _, err := get(t, named, "t1", "https://other.test:"+srv.port()+"/", nil); kindOf(err) != KindTransport {
		t.Errorf("wrong host name: want transport, got %s", kindOf(err))
	}

	// White-box: the transport Exchange uses.
	hc := c.client()
	tr, ok := hc.Transport.(*http.Transport)
	if !ok {
		t.Fatal("client transport is not an *http.Transport")
	}
	if tr == http.DefaultTransport {
		t.Error("client uses http.DefaultTransport")
	}
	if tr.TLSClientConfig == nil || tr.TLSClientConfig.MinVersion != tls.VersionTLS12 || tr.TLSClientConfig.InsecureSkipVerify {
		t.Error("TLS config: want TLS 1.2 minimum with certificate checks on")
	}
	if tr.Proxy != nil {
		t.Error("transport has a proxy function")
	}
	if hc.CheckRedirect == nil || hc.Timeout != 0 {
		t.Error("client: want CheckRedirect set and no client timeout")
	}
	if !tr.DisableKeepAlives || tr.MaxResponseHeaderBytes != c.Limits.MaxHeaderBytes || tr.DialContext == nil {
		t.Error("transport: want no keep-alives, the header limit and the guarded dial")
	}
}

func httptestTLS(t *testing.T, cfg *tls.Config) *testServer {
	t.Helper()
	s := newServer(http.HandlerFunc(okHandler))
	s.TLS = cfg
	s.StartTLS()
	t.Cleanup(s.Close)
	return s
}
