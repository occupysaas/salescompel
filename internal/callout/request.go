package callout

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// Runtime sends callouts through Named Credentials (spec "Callout runtime"
// 1 to 4): it loads the credential, builds the URL, the headers, the body
// and the Authorization header, fetches an OAuth token when one is needed,
// and sends the request through Client. Set its fields before the first Do;
// it is safe for concurrent use.
type Runtime struct {
	Client *Client
	Source Source
	// Now is the clock for the callout's deadline and the token cache; nil
	// means time.Now.
	Now func() time.Time

	mu     sync.Mutex
	tokens map[tokenKey]tokenEntry
}

// Call is one callout through a credential.
type Call struct {
	Tenant, User string
	// Credential is the Named Credential's name, Path the text that follows
	// callout:<Name>: empty, or starting with / or ? (ParseCalloutURL).
	Credential, Method, Path string
	Header                   http.Header
	Body                     []byte
	// Timeout of the whole callout, token request included; zero means
	// Limits.DefaultTimeout.
	Timeout time.Duration
	// Budget is shared with the caller's other callouts; nil means a fresh
	// one. A token request and a repeated request count toward it.
	Budget *Budget
}

// calloutMethods are the methods a callout may use (assumed: the methods
// Apex HttpRequest documents, without TRACE).
var calloutMethods = map[string]bool{
	http.MethodGet: true, http.MethodPost: true, http.MethodPut: true,
	http.MethodPatch: true, http.MethodDelete: true, http.MethodHead: true,
}

const calloutScheme = "callout:"

// ParseCalloutURL splits callout:<Name><rest> into the credential's name and
// the rest, which is empty or starts with / or ? (D104-31). An error is an
// *Error of kind config that holds none of s.
func ParseCalloutURL(s string) (name, rest string, err error) {
	if len(s) < len(calloutScheme) || !strings.EqualFold(s[:len(calloutScheme)], calloutScheme) {
		return "", "", &Error{Kind: KindConfig}
	}
	s = s[len(calloutScheme):]
	i := strings.IndexAny(s, "/?")
	if i < 0 {
		i = len(s)
	}
	name, rest = s[:i], s[i:]
	if !validName(name) {
		return "", "", &Error{Kind: KindConfig}
	}
	if !checkRest(rest) {
		return "", "", &Error{Credential: name, Kind: KindConfig}
	}
	return name, rest, nil
}

// validName reports whether s is a credential API name: a letter, then
// letters, digits and underscores.
func validName(s string) bool {
	if s == "" || len(s) > 255 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		letter := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z')
		if !letter && (i == 0 || (c < '0' || c > '9') && c != '_') {
			return false
		}
	}
	return true
}

// checkRest reports whether the text after callout:<Name> may extend the
// credential's URL (Review Focus 3). The host can't change: buildURL also
// checks it. Within the path it refuses @, a leading //, . and ..
// segments (also percent-encoded), an encoded /, \ or @, and an encoded
// percent sign (%25), which a server that decodes twice could read as one
// of these. Anywhere it refuses a backslash, a fragment, controls, spaces,
// non-ASCII bytes and a percent sign that doesn't start a valid escape. It
// does not know how the endpoint maps the path it accepts.
func checkRest(rest string) bool {
	if rest == "" {
		return true
	}
	if rest[0] != '/' && rest[0] != '?' {
		return false
	}
	path, _, _ := strings.Cut(rest, "?")
	for i := 0; i < len(rest); i++ {
		switch c := rest[i]; {
		case c <= ' ' || c >= 0x7f || c == '#' || c == '\\':
			return false
		case c == '@' && i < len(path):
			return false
		case c == '%':
			if i+2 >= len(rest) || !isHex(rest[i+1]) || !isHex(rest[i+2]) {
				return false
			}
		}
	}
	// The query may hold an encoded /, \ or @ (an e-mail address as a
	// parameter): buildURL parses the result again and keeps the host.
	path = strings.ToLower(path)
	for _, bad := range []string{"%2f", "%5c", "%40", "%25"} {
		if strings.Contains(path, bad) {
			return false
		}
	}
	if strings.HasPrefix(path, "//") {
		return false
	}
	for _, seg := range strings.Split(path, "/") {
		if s := strings.ReplaceAll(seg, "%2e", "."); s == "." || s == ".." {
			return false
		}
	}
	return true
}

func isHex(c byte) bool {
	return (c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')
}

// buildURL extends the credential's URL by rest, which checkRest accepted:
// the path is joined without doubling the slash, the query appended after
// the credential's own. The result must keep the credential's scheme, host
// (in any case) and port, and hold no userinfo or fragment.
func buildURL(base, rest string) (string, bool) {
	u, err := url.Parse(base)
	if err != nil || u.Opaque != "" || u.User != nil || u.Host == "" || u.Fragment != "" || strings.Contains(base, "#") {
		return "", false
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "https" && scheme != "http" {
		return "", false
	}
	restPath, restQuery, _ := strings.Cut(rest, "?")
	path := u.EscapedPath()
	if restPath != "" {
		path = strings.TrimSuffix(path, "/") + restPath
	}
	query := u.RawQuery
	if restQuery != "" {
		if query != "" {
			query += "&"
		}
		query += restQuery
	}
	final := scheme + "://" + u.Host + path
	if query != "" {
		final += "?" + query
	}
	f, err := url.Parse(final)
	if err != nil || f.User != nil || f.Fragment != "" || f.Scheme != scheme ||
		!strings.EqualFold(f.Hostname(), u.Hostname()) || f.Port() != u.Port() {
		return "", false
	}
	return final, true
}

// prepared is a callout ready to send, but for a bearer token.
type prepared struct {
	method string
	url    string
	header http.Header
	body   []byte
	// oauth is set when the request needs an OAuth bearer token.
	oauth bool
}

func (r *Runtime) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

// Do sends one callout through the credential call.Credential. The answer of
// the endpoint, whatever its status, is the Response; every error is an
// *Error that names the credential, the method, the kind and a status, and
// never a URL, query, header, body, token or secret.
func (r *Runtime) Do(ctx context.Context, call Call) (*Response, error) {
	method := call.Method
	if method == "" {
		method = http.MethodGet
	}
	if !calloutMethods[method] {
		method = ""
	}
	name := ""
	if validName(call.Credential) {
		name = call.Credential
	}
	fail := func(kind string) error { return &Error{Credential: name, Method: method, Kind: kind} }
	if r == nil || r.Client == nil || r.Source == nil || name == "" || method == "" || call.Tenant == "" || !checkRest(call.Path) {
		return nil, fail(KindConfig)
	}
	lim := r.Client.Limits
	timeout := call.Timeout
	if timeout == 0 {
		timeout = lim.DefaultTimeout
	}
	if timeout <= 0 || timeout < lim.MinTimeout || timeout > lim.MaxTimeout {
		return nil, fail(KindConfig)
	}
	// One deadline over the token request, the callout and its repeat.
	deadline := r.now().Add(timeout)
	budget := call.Budget
	if budget == nil {
		budget = NewBudget()
	}

	ld, err := r.Source.Load(ctx, call.Tenant, call.User, name)
	if err != nil || ld == nil {
		ld.Clear()
		return nil, fail(KindConfig)
	}
	defer ld.Clear()
	p, err := prepare(ld, call, name, method)
	if err != nil {
		return nil, err
	}
	if !p.oauth {
		// Nothing reads a secret after this point.
		ld.Clear()
		return r.send(ctx, call.Tenant, name, p, "", deadline, budget)
	}
	key, stamp := tokenKeyOf(call.Tenant, ld), tokenStamp(ld)
	token, err := r.token(ctx, ld, call.Tenant, name, method, key, stamp, deadline, budget, false)
	if err != nil {
		return nil, err
	}
	resp, err := r.send(ctx, call.Tenant, name, p, token, deadline, budget)
	if err != nil || !refreshStatus(ld, resp.Status) {
		return resp, err
	}
	// A 401 or an AdditionalRefreshStatusCode: one new token, one repeat
	// (D104-34; the repeat is assumed). The second answer is returned as it is.
	r.dropToken(key, token)
	token, err = r.token(ctx, ld, call.Tenant, name, method, key, stamp, deadline, budget, true)
	ld.Clear()
	if err != nil {
		return nil, err
	}
	return r.send(ctx, call.Tenant, name, p, token, deadline, budget)
}

// prepare checks the credential and builds the URL, headers and body, and a
// Basic Authorization header.
func prepare(ld *Loaded, call Call, name, method string) (*prepared, error) {
	fail := func(kind string) error { return &Error{Credential: name, Method: method, Kind: kind} }
	nc := &ld.Named
	if nc.CalloutStatus != statusEnabled {
		return nil, fail(KindConfig)
	}
	switch nc.Kind {
	case kindSecured:
		if ld.External == nil {
			return nil, fail(KindConfig)
		}
		switch ld.External.Protocol {
		case protoNone, protoBasic, protoCustom, protoOauth:
		default:
			return nil, fail(KindConfig)
		}
		// Every SecuredEndpoint callout runs as a principal (D104-32).
		if ld.Principal == nil {
			return nil, &Error{Credential: name, Method: method, Kind: KindAccess, External: ld.External.Name}
		}
	case kindLegacy:
		switch nc.Protocol {
		case "", protoNone, protoPassword:
		default:
			return nil, fail(KindConfig)
		}
	default:
		return nil, fail(KindConfig)
	}
	target, ok := buildURL(nc.URL, call.Path)
	if !ok {
		return nil, fail(KindConfig)
	}
	values := credentialValues(ld)
	header, ok := buildHeaders(ld, call.Header, values)
	if !ok {
		return nil, fail(KindConfig)
	}
	body, ok := buildBody(ld, call.Body, values)
	if !ok {
		return nil, fail(KindConfig)
	}
	p := &prepared{method: method, url: target, header: header, body: body}
	if err := authorize(ld, p); err != nil {
		return nil, fail(err.Kind)
	}
	return p, nil
}

// send sends p with what remains of the deadline. A non-empty token is sent
// as a bearer token.
func (r *Runtime) send(ctx context.Context, tenant, name string, p *prepared, token string, deadline time.Time, budget *Budget) (*Response, error) {
	remaining := deadline.Sub(r.now())
	if remaining <= 0 || remaining < r.Client.Limits.MinTimeout {
		return nil, &Error{Credential: name, Method: p.method, Kind: KindTimeout}
	}
	var body io.Reader
	if p.body != nil {
		body = bytes.NewReader(p.body)
	}
	req, err := http.NewRequestWithContext(ctx, p.method, p.url, body)
	if err != nil {
		return nil, &Error{Credential: name, Method: p.method, Kind: KindConfig}
	}
	req.Header = p.header.Clone()
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	return r.Client.Exchange(ctx, Outbound{Tenant: tenant, Credential: name, Request: req, Timeout: remaining, Budget: budget})
}
