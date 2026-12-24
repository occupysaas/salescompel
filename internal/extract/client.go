// Package extract reads a Salesforce org and writes a SalesCompel bundle.
package extract

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync/atomic"
	"time"
)

const (
	metadataNS    = "http://soap.sforce.com/2006/04/metadata"
	soapEnvNS     = "http://schemas.xmlsoap.org/soap/envelope/"
	maxRetries    = 3
	maxErrorBytes = 64 << 10
)

// retryDelay is the base backoff (1x, 2x, 4x). Tests set it to 0.
var retryDelay = time.Second

// ErrUnauthorized matches any failure caused by a missing or expired session.
var ErrUnauthorized = errors.New("unauthorized")

// ErrLimit matches a REQUEST_LIMIT_EXCEEDED failure.
var ErrLimit = errors.New("request limit exceeded")

// ErrConnection matches a call that could not reach the source.
var ErrConnection = errors.New("connection error")

// APIError is a failed source call. It carries no message text, token or
// query text: Op is the request path with ids and query removed.
type APIError struct {
	Status int
	Code   string
	Op     string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("%s: %d %s", e.Op, e.Status, e.Code)
}

// Is makes errors.Is(err, ErrUnauthorized), ErrLimit and ErrConnection work.
func (e *APIError) Is(target error) bool {
	switch target {
	case ErrUnauthorized:
		return e.Status == http.StatusUnauthorized || e.Code == "INVALID_SESSION_ID"
	case ErrLimit:
		return e.Code == "REQUEST_LIMIT_EXCEEDED"
	case ErrConnection:
		return e.Code == "CONNECTION_ERROR"
	}
	return false
}

// refusal returns the code of an API error that says the source won't give
// this: the step records it as inaccessible and the run goes on. A lost
// session, a request limit, cancellation and a failure that may pass (no
// connection, a server error or a broken response) are not refusals: they
// stop the run, which can then be resumed, so the step is read again.
func refusal(err error) (string, bool) {
	var ae *APIError
	if !errors.As(err, &ae) || errors.Is(err, ErrUnauthorized) || errors.Is(err, ErrLimit) || temporary(ae) {
		return "", false
	}
	return ae.Code, true
}

func temporary(ae *APIError) bool {
	switch ae.Code {
	case "CONNECTION_ERROR", "SERVER_ERROR", "BAD_RESPONSE":
		return true
	}
	return ae.Status >= 500
}

// Client talks to one org with one access token.
type Client struct {
	base    string
	token   string
	version string
	hc      *http.Client
	// skew is the source's clock minus this machine's, in nanoseconds, from
	// the Date header of the latest answer; haveSkew says one was read.
	skew     atomic.Int64
	haveSkew atomic.Bool
}

// clockTolerance is the clock difference SourceTime ignores. Bundle times
// are cut to the minute and a delta reads 15 minutes back, so less than a
// minute changes nothing; it also keeps a slow answer from looking like a
// clock that is off.
const clockTolerance = time.Minute

// SourceTime converts a time read from this machine's clock to the source's
// clock, when the two differ by clockTolerance or more.
func (c *Client) SourceTime(local time.Time) time.Time {
	skew := time.Duration(c.skew.Load())
	if !c.haveSkew.Load() || (skew > -clockTolerance && skew < clockTolerance) {
		return local
	}
	return local.Add(skew)
}

// NewClient validates instanceURL (https, or http on 127.0.0.1 / localhost)
// and returns a client. A nil hc means a default client.
func NewClient(instanceURL, token, apiVersion string, hc *http.Client) (*Client, error) {
	u, err := url.Parse(instanceURL)
	if err != nil || u.Host == "" || u.User != nil {
		return nil, errors.New("instance URL is not valid")
	}
	host := u.Hostname()
	// The private export origin is valid only with an explicitly in-process transport.
	local := false
	if hc != nil && instanceURL == "http://salescompel.internal" {
		_, local = hc.Transport.(interface{ ServesInProcess() })
	}
	if !local && u.Scheme != "https" && !(u.Scheme == "http" && (host == "127.0.0.1" || host == "localhost")) {
		return nil, errors.New("instance URL must be https (http only for 127.0.0.1 and localhost)")
	}
	if hc == nil {
		// Keep the default dial, TLS and proxy settings; add hang protection.
		tr := http.DefaultTransport.(*http.Transport).Clone()
		tr.ResponseHeaderTimeout = 10 * time.Minute
		hc = &http.Client{Transport: tr}
	}
	// Never follow a redirect: it could replay the token to another host.
	cp := *hc
	cp.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	hc = &cp
	return &Client{base: u.Scheme + "://" + u.Host, token: token, version: apiVersion, hc: hc}, nil
}

// GetJSON GETs path and decodes the JSON response into out. path is relative
// to /services/data/v<ver>/ or absolute starting /services/.
func (c *Client) GetJSON(ctx context.Context, path string, out any) error {
	rc, err := c.GetBody(ctx, path)
	if err != nil {
		return err
	}
	defer rc.Close()
	if err := json.NewDecoder(rc).Decode(out); err != nil {
		return &APIError{Status: 200, Code: "BAD_RESPONSE", Op: opName(path)}
	}
	return nil
}

// GetBody GETs path and returns the response body, gunzipped only when the
// response says content-encoding gzip. The caller closes it.
func (c *Client) GetBody(ctx context.Context, path string) (io.ReadCloser, error) {
	full := c.base + c.restPath(path)
	return c.do(ctx, opName(path), func() (*http.Request, error) {
		return http.NewRequestWithContext(ctx, http.MethodGet, full, nil)
	}, false)
}

// SOAP POSTs body (an XML-marshalable value) in a Metadata API envelope and
// decodes the response Body content into out.
func (c *Client) SOAP(ctx context.Context, body any, out any) error {
	inner, err := xml.Marshal(body)
	if err != nil {
		return err
	}
	var tok bytes.Buffer
	if err := xml.EscapeText(&tok, []byte(c.token)); err != nil {
		return err
	}
	env := `<?xml version="1.0" encoding="UTF-8"?><soapenv:Envelope xmlns:soapenv="` + soapEnvNS +
		`" xmlns="` + metadataNS + `"><soapenv:Header><SessionHeader><sessionId>` + tok.String() +
		`</sessionId></SessionHeader></soapenv:Header><soapenv:Body>` + string(inner) +
		`</soapenv:Body></soapenv:Envelope>`
	full := c.base + "/services/Soap/m/" + c.version
	rc, err := c.do(ctx, "soap", func() (*http.Request, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, full, strings.NewReader(env))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Content-Type", "text/xml; charset=UTF-8")
		req.Header.Set("SOAPAction", `""`)
		return req, nil
	}, true)
	if err != nil {
		return err
	}
	defer rc.Close()
	var resp struct {
		Body struct {
			Inner []byte `xml:",innerxml"`
		} `xml:"Body"`
	}
	if err := xml.NewDecoder(rc).Decode(&resp); err != nil {
		return &APIError{Status: 200, Code: "BAD_RESPONSE", Op: "soap"}
	}
	if err := xml.Unmarshal(resp.Body.Inner, out); err != nil {
		return &APIError{Status: 200, Code: "BAD_RESPONSE", Op: "soap"}
	}
	return nil
}

func (c *Client) restPath(path string) string {
	if strings.HasPrefix(path, "/services/") {
		return path
	}
	return "/services/data/v" + c.version + "/" + strings.TrimPrefix(path, "/")
}

type gzipBody struct {
	*gzip.Reader
	raw io.Closer
}

func (g gzipBody) Close() error {
	g.Reader.Close()
	return g.raw.Close()
}

// do sends the request with retries on 5xx and connection errors. SOAP
// faults are not retried.
func (c *Client) do(ctx context.Context, op string, mk func() (*http.Request, error), soap bool) (io.ReadCloser, error) {
	var last error
	for attempt := 0; attempt <= maxRetries; attempt++ {
		if attempt > 0 {
			t := time.NewTimer(retryDelay << (attempt - 1))
			select {
			case <-ctx.Done():
				t.Stop()
				return nil, ctx.Err()
			case <-t.C:
			}
		}
		req, err := mk()
		if err != nil {
			return nil, &APIError{Code: "BAD_REQUEST", Op: op}
		}
		req.Header.Set("Authorization", "Bearer "+c.token)
		req.Header.Set("Accept-Encoding", "gzip")
		resp, err := c.hc.Do(req)
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			// The transport error carries the URL and query: drop it.
			last = &APIError{Code: "CONNECTION_ERROR", Op: op}
			continue
		}
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			if d, err := http.ParseTime(resp.Header.Get("Date")); err == nil {
				c.skew.Store(int64(time.Until(d)))
				c.haveSkew.Store(true)
			}
			if strings.EqualFold(resp.Header.Get("Content-Encoding"), "gzip") {
				zr, err := gzip.NewReader(resp.Body)
				if err != nil {
					resp.Body.Close()
					return nil, &APIError{Status: resp.StatusCode, Code: "BAD_RESPONSE", Op: op}
				}
				return gzipBody{zr, resp.Body}, nil
			}
			return resp.Body, nil
		}
		if resp.StatusCode >= 300 && resp.StatusCode < 400 {
			resp.Body.Close()
			return nil, &APIError{Status: resp.StatusCode, Code: "REDIRECT", Op: op}
		}
		aerr := classify(resp, op, soap)
		resp.Body.Close()
		last = aerr
		// A SOAP fault (a code from the body) is not a transient 5xx.
		fault := soap && aerr.Code != "SERVER_ERROR"
		if resp.StatusCode < 500 || fault {
			return nil, aerr
		}
	}
	return nil, last
}

var codeRE = regexp.MustCompile(`^[A-Za-z0-9_]{1,64}$`)

func safeCode(s string) string {
	if codeRE.MatchString(s) {
		return s
	}
	return "UNKNOWN"
}

// classify builds the APIError for a non-2xx response. Only the error code
// is kept, never the message text.
func classify(resp *http.Response, op string, soap bool) *APIError {
	e := &APIError{Status: resp.StatusCode, Op: op}
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, maxErrorBytes))
	if strings.EqualFold(resp.Header.Get("Content-Encoding"), "gzip") {
		if zr, err := gzip.NewReader(bytes.NewReader(raw)); err == nil {
			raw, _ = io.ReadAll(io.LimitReader(zr, maxErrorBytes))
		}
	}
	if soap {
		var f struct {
			Code string `xml:"Body>Fault>faultcode"`
		}
		if xml.Unmarshal(raw, &f) == nil && f.Code != "" {
			code := strings.TrimSpace(f.Code)
			if i := strings.LastIndex(code, ":"); i >= 0 {
				code = code[i+1:]
			}
			e.Code = safeCode(code)
			return e
		}
	} else {
		var list []struct {
			ErrorCode string `json:"errorCode"`
		}
		if json.Unmarshal(raw, &list) == nil && len(list) > 0 && list[0].ErrorCode != "" {
			e.Code = safeCode(list[0].ErrorCode)
			return e
		}
	}
	switch {
	case resp.StatusCode == http.StatusUnauthorized:
		e.Code = "INVALID_SESSION_ID"
	case resp.StatusCode >= 500:
		e.Code = "SERVER_ERROR"
	default:
		e.Code = "HTTP_ERROR"
	}
	return e
}

var idSegRE = regexp.MustCompile(`^[A-Za-z0-9]{15}([A-Za-z0-9]{3})?$`)

// opName turns a request path into a pattern: query text removed and
// 15/18 character ids replaced by {id}.
func opName(path string) string {
	if i := strings.IndexAny(path, "?#"); i >= 0 {
		path = path[:i]
	}
	segs := strings.Split(path, "/")
	for i, s := range segs {
		if idSegRE.MatchString(s) && strings.ContainsAny(s, "0123456789") {
			segs[i] = "{id}"
		}
	}
	return strings.Join(segs, "/")
}
