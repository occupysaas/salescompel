package callout

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"sync"
	"time"
)

// Client sends callouts. Set its fields before the first Exchange: the
// transport is built once from them. The address guard is not a field; the
// client always wraps whatever Dialer it has.
type Client struct {
	// Resolver looks up host names; nil means net.DefaultResolver.
	Resolver Resolver
	// Policy decides which addresses may be reached.
	Policy Policy
	// Dialer is the plain dialer below the guard; nil means a zero Dialer.
	Dialer *net.Dialer
	// Now is the clock for the time budget; nil means time.Now.
	Now func() time.Time
	// Roots are the trusted certificate authorities; nil means the system's.
	Roots *x509.CertPool
	// Limits bounds every callout. A zero value refuses every callout.
	Limits Limits
	// After is the timer for the wait on an in-flight slot; nil means
	// time.After. It runs on the same clock as Now.
	After func(time.Duration) <-chan time.Time

	once sync.Once
	hc   *http.Client

	slotOnce sync.Once
	slots    chan struct{}

	mu      sync.Mutex
	running map[string]int
}

// NewClient returns a client with production values. It reads only EnvAllow
// through lookup; an error names the variable, never its value.
func NewClient(lookup func(string) (string, bool)) (*Client, error) {
	if lookup == nil {
		return nil, errors.New("callout: no environment lookup for " + EnvAllow)
	}
	value, _ := lookup(EnvAllow)
	policy, err := ParseAllow(value)
	if err != nil {
		return nil, err
	}
	return &Client{
		Resolver: net.DefaultResolver,
		Policy:   policy,
		Dialer:   &net.Dialer{},
		Now:      time.Now,
		Limits:   DefaultLimits(),
	}, nil
}

// Outbound is one request to send.
type Outbound struct {
	// Tenant is the organization the callout runs for.
	Tenant string
	// Credential names the credential, for errors only.
	Credential string
	// Request is the request to send. Exchange reads and closes its body and
	// sends a copy; the Host field is ignored, the URL's host is used.
	Request *http.Request
	// Timeout of this callout; zero means Limits.DefaultTimeout.
	Timeout time.Duration
	// Budget shared with other callouts; nil means a fresh one.
	Budget *Budget
	// MaxResponseBytes caps this response's body; zero (or less) means
	// Limits.MaxResponseBytes, and a value above it is clamped to it.
	MaxResponseBytes int64
}

// Response is a callout's answer with its whole body. It holds one of the
// process's in-flight slots until Release.
type Response struct {
	Status int
	Header http.Header
	Body   []byte

	release func()
}

// Release frees the response's in-flight slot. The caller calls it once it
// has read the body; a second call, and a call on nil, do nothing.
func (r *Response) Release() {
	if r != nil && r.release != nil {
		r.release()
	}
}

// Exchange sends one request within the limits and returns the whole response.
// A 3xx comes back as the response; redirects are never followed. Every
// error is an *Error.
func (c *Client) Exchange(ctx context.Context, o Outbound) (*Response, error) {
	req := o.Request
	method := ""
	if req != nil {
		method = req.Method
		if method == "" {
			method = http.MethodGet
		}
	}
	fail := func(kind, reason string, status int) error {
		return &Error{Credential: o.Credential, Method: method, Status: status, Kind: kind, reason: reason}
	}
	if req == nil || req.URL == nil || req.URL.Host == "" || req.URL.User != nil || o.Tenant == "" {
		return nil, fail(KindConfig, "", 0)
	}
	host := req.URL.Hostname()
	plain := false
	switch strings.ToLower(req.URL.Scheme) {
	case "https":
	case "http":
		plain = true
		if !c.plainAllowed(host) {
			return nil, fail(KindAddress, reasonPlain, 0)
		}
	default:
		return nil, fail(KindAddress, reasonScheme, 0)
	}

	lim := c.Limits
	timeout := o.Timeout
	if timeout == 0 {
		timeout = lim.DefaultTimeout
	}
	if timeout < lim.MinTimeout || timeout > lim.MaxTimeout || timeout <= 0 {
		return nil, fail(KindConfig, "", 0)
	}
	// A Range request turns off the transport's gzip decoding, so the size
	// limit could no longer count decoded bytes.
	if hasHeader(req.Header, "Range") {
		return nil, fail(KindConfig, "", 0)
	}
	body, err := readRequestBody(req, lim.MaxRequestBytes)
	if err != nil {
		var ce *Error
		if errors.As(err, &ce) {
			return nil, fail(ce.Kind, "", 0)
		}
		return nil, fail(KindConfig, "", 0)
	}

	if !c.acquire(o.Tenant, lim.PerTenant) {
		return nil, fail(KindLimit, "", 0)
	}
	defer c.release(o.Tenant)
	if w := watching(ctx); w != nil {
		w.Begin()
		defer w.End()
	}
	// The process-wide slot: wait for one until the callout's deadline, then
	// send with what is left of it (D105-12).
	free, timeout, kind := c.takeSlot(ctx, timeout, lim.MinTimeout)
	if kind != "" {
		return nil, fail(kind, "", 0)
	}
	kept := false
	defer func() {
		if !kept {
			free()
		}
	}()
	budget := o.Budget
	if budget == nil {
		budget = NewBudget()
	}
	timeout, ok := budget.start(lim, timeout)
	if !ok {
		return nil, fail(KindLimit, "", 0)
	}
	start := c.now()
	defer func() { budget.finish(timeout, c.now().Sub(start)) }()

	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	deadline, _ := ctx.Deadline()
	ctx = context.WithValue(ctx, dialKey{}, dialInfo{plainHTTP: plain, deadline: deadline})

	out := req.Clone(ctx)
	out.Host = ""
	// The transport then asks for gzip itself and decodes it, so the size
	// limit counts decoded bytes. Clone copied the header map.
	for name := range out.Header {
		if strings.EqualFold(name, "Accept-Encoding") {
			delete(out.Header, name)
		}
	}
	out.Body, out.GetBody, out.ContentLength = nil, nil, int64(len(body))
	if body != nil {
		out.Body = io.NopCloser(bytes.NewReader(body))
		out.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(body)), nil }
	}

	resp, err := c.client().Do(out)
	if err != nil {
		return nil, c.mapError(ctx, err, fail, 0)
	}
	defer resp.Body.Close()
	maxBody := lim.MaxResponseBytes
	if o.MaxResponseBytes > 0 && o.MaxResponseBytes < maxBody {
		maxBody = o.MaxResponseBytes
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return nil, c.mapError(ctx, err, fail, resp.StatusCode)
	}
	if int64(len(data)) > maxBody {
		return nil, fail(KindSize, "", resp.StatusCode)
	}
	kept = true
	return &Response{Status: resp.StatusCode, Header: resp.Header, Body: data, release: free}, nil
}

// plainAllowed decides before any network whether http may be tried: to an
// allowlisted host name, to an IP literal in an allowlisted range, or to a
// name when ranges are allowlisted, in which case the dial's address check
// refuses any address outside them.
func (c *Client) plainAllowed(host string) bool {
	if c.Policy.HostAllowed(host) {
		return true
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		return c.Policy.inNets(ip)
	}
	return c.Policy.hasNets()
}

// hasHeader reports whether h holds name under any spelling of its case.
func hasHeader(h http.Header, name string) bool {
	for k := range h {
		if strings.EqualFold(k, name) {
			return true
		}
	}
	return false
}

// readRequestBody reads the whole request body, refusing one larger than
// limit.
func readRequestBody(req *http.Request, limit int64) ([]byte, error) {
	if req.Body == nil || req.Body == http.NoBody {
		return nil, nil
	}
	defer req.Body.Close()
	body, err := io.ReadAll(io.LimitReader(req.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > limit {
		return nil, &Error{Kind: KindSize}
	}
	return body, nil
}

// mapError turns a transport error into an *Error without its text.
func (c *Client) mapError(ctx context.Context, err error, fail func(string, string, int) error, status int) error {
	var ce *Error
	if errors.As(err, &ce) {
		return fail(ce.Kind, ce.reason, status)
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) || errors.Is(err, context.DeadlineExceeded) ||
		errors.Is(err, os.ErrDeadlineExceeded) {
		return fail(KindTimeout, "", status)
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return fail(KindTimeout, "", status)
	}
	// The transport reports an oversized response header only as text.
	if msg := err.Error(); strings.Contains(msg, "server response headers exceeded") ||
		strings.Contains(msg, "response header list larger than advertised limit") {
		return fail(KindSize, "", status)
	}
	return fail(KindTransport, "", status)
}

// client builds the HTTP client once: a fresh transport with no proxy, the
// guarded dial, TLS 1.2 or later with certificate checks, and no redirects.
func (c *Client) client() *http.Client {
	c.once.Do(func() {
		headerBytes := c.Limits.MaxHeaderBytes
		if headerBytes <= 0 {
			headerBytes = DefaultLimits().MaxHeaderBytes
		}
		t := &http.Transport{
			Proxy:                  nil,
			DialContext:            c.dialContext,
			TLSClientConfig:        &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: c.Roots},
			MaxResponseHeaderBytes: headerBytes,
			ForceAttemptHTTP2:      true,
			DisableKeepAlives:      true,
		}
		c.hc = &http.Client{
			Transport: t,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
	})
	return c.hc
}

func (c *Client) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}

// acquire takes one of the tenant's running slots, or reports false at once.
func (c *Client) acquire(tenant string, limit int) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.running == nil {
		c.running = map[string]int{}
	}
	if c.running[tenant] >= limit {
		return false
	}
	c.running[tenant]++
	return true
}

func (c *Client) release(tenant string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.running[tenant] <= 1 {
		delete(c.running, tenant)
		return
	}
	c.running[tenant]--
}
