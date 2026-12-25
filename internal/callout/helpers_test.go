// Helpers shared by the tests of this package: a fake resolver, TLS
// listeners on 127.0.0.1, a client allowed to reach them, and short ways to
// send a request and read an error's kind.
package callout

import (
	"context"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type fakeResolver struct {
	mu      sync.Mutex
	answers [][]netip.Addr
	calls   int
	block   bool
}

func (r *fakeResolver) LookupNetIP(ctx context.Context, _, host string) ([]netip.Addr, error) {
	r.mu.Lock()
	r.calls++
	n, block := r.calls, r.block
	r.mu.Unlock()
	if block {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	if len(r.answers) == 0 {
		return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
	}
	return r.answers[min(n, len(r.answers))-1], nil
}

func (r *fakeResolver) count() int {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.calls
}

func addrs(list ...string) []netip.Addr {
	out := make([]netip.Addr, len(list))
	for i, s := range list {
		out[i] = netip.MustParseAddr(s)
	}
	return out
}

type testServer struct {
	*httptest.Server
	conns atomic.Int32
}

// newServer returns an unstarted server on 127.0.0.1 that counts the
// connections it accepts.
func newServer(h http.Handler) *testServer {
	s := &testServer{Server: httptest.NewUnstartedServer(h)}
	s.Config.ConnState = func(_ net.Conn, st http.ConnState) {
		if st == http.StateNew {
			s.conns.Add(1)
		}
	}
	return s
}

func startServer(t *testing.T, h http.Handler, tlsOn bool) *testServer {
	t.Helper()
	s := newServer(h)
	if tlsOn {
		s.StartTLS()
	} else {
		s.Start()
	}
	t.Cleanup(s.Close)
	return s
}

func (s *testServer) port() string {
	return strconv.Itoa(s.Listener.Addr().(*net.TCPAddr).Port)
}

func okHandler(w http.ResponseWriter, _ *http.Request) { io.WriteString(w, "ok") }

// testClient returns a client that trusts srv's certificate and opens what
// allow names.
func testClient(t *testing.T, allow string, srv *testServer) *Client {
	t.Helper()
	p, err := ParseAllow(allow)
	if err != nil {
		t.Fatal(err)
	}
	c := &Client{Resolver: &fakeResolver{}, Policy: p, Dialer: &net.Dialer{}, Now: time.Now, Limits: DefaultLimits()}
	if srv != nil {
		pool := x509.NewCertPool()
		pool.AddCert(srv.Certificate())
		c.Roots = pool
	}
	return c
}

func sendReq(t *testing.T, c *Client, tenant string, req *http.Request, timeout time.Duration, b *Budget) (*Response, error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	return c.Exchange(ctx, Outbound{Tenant: tenant, Credential: "Test_Cred", Request: req, Timeout: timeout, Budget: b})
}

func get(t *testing.T, c *Client, tenant, url string, b *Budget) (*Response, error) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	return sendReq(t, c, tenant, req, 0, b)
}

func kindOf(err error) string {
	var ce *Error
	if errors.As(err, &ce) {
		return ce.Kind
	}
	return "not *Error"
}
