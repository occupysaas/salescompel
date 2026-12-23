package oidc

import (
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"time"
)

// maxAnswer is the most a provider may send for one request.
const maxAnswer = 1 << 20

// safeURL allows HTTPS, and plain HTTP on this machine only.
func safeURL(u *url.URL) error {
	if u.Host != "" && (u.Scheme == "https" || u.Scheme == "http" && loopback(u.Hostname())) {
		return nil
	}
	return errors.New("a provider's addresses must use HTTPS")
}

// CheckIssuer reports what is wrong with an issuer address.
func CheckIssuer(issuer string) error {
	u, err := url.Parse(issuer)
	if err != nil {
		return errors.New("the issuer is not an address")
	}
	if u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return errors.New("the issuer must be a plain address, without a user, query or fragment")
	}
	return safeURL(u)
}

func loopback(host string) bool {
	ip := net.ParseIP(host)
	return host == "localhost" || ip != nil && ip.IsLoopback()
}

// safeTransport checks every request, also those to the addresses that a
// provider's discovery document names, and cuts off long answers.
type safeTransport struct{ next http.RoundTripper }

func (t safeTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if err := safeURL(r.URL); err != nil {
		return nil, err
	}
	res, err := t.next.RoundTrip(r)
	if err != nil {
		return nil, err
	}
	res.Body = &limitedBody{ReadCloser: res.Body, left: maxAnswer}
	return res, nil
}

// limitedBody fails, rather than ends, when the answer is too long.
type limitedBody struct {
	io.ReadCloser
	left int
}

func (b *limitedBody) Read(p []byte) (int, error) {
	if len(p) > b.left+1 {
		p = p[:b.left+1]
	}
	n, err := b.ReadCloser.Read(p)
	if b.left -= n; b.left < 0 {
		return 0, errors.New("the provider's answer is too long")
	}
	return n, err
}

func safeClient() *http.Client {
	return &http.Client{
		Timeout:   10 * time.Second,
		Transport: safeTransport{http.DefaultTransport},
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return errors.New("a provider must not redirect")
		},
	}
}
