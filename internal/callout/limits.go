// Package callout sends HTTP requests from the server to outside endpoints.
//
// The network layer in this package decides which addresses a callout may
// reach (policy.go), checks the address actually dialed (dial.go), and keeps
// every callout inside its limits (this file and client.go). Credentials,
// URLs and headers are built on top of it.
package callout

import (
	"fmt"
	"sync"
	"time"
)

// Limits bounds callouts. DefaultLimits holds the production values; tests
// lower them through the Client's Limits field.
type Limits struct {
	// DefaultTimeout applies when a callout names no timeout.
	DefaultTimeout time.Duration
	// MinTimeout and MaxTimeout bound the timeout of one callout.
	MinTimeout, MaxTimeout time.Duration
	// TotalTime bounds the time of all callouts that share a Budget.
	TotalTime time.Duration
	// MaxCallouts bounds the number of callouts that share a Budget.
	MaxCallouts int
	// MaxRequestBytes and MaxResponseBytes bound the request body and the
	// decoded response body.
	MaxRequestBytes, MaxResponseBytes int64
	// MaxHeaderBytes bounds the response header.
	MaxHeaderBytes int64
	// PerTenant bounds the callouts running at once for one tenant in this
	// process. A callout beyond it fails at once; it does not wait.
	PerTenant int
	// InFlight bounds the callouts in flight in this process, over all
	// tenants, to bound the memory of responses (D105-10). A callout beyond it
	// waits for a slot within its own deadline and then fails with KindLimit
	// (D105-12); while it waits it holds its request body, so waiting request
	// bodies are bounded only by PerTenant per tenant. A slot is held until
	// the Response is released.
	InFlight int
}

// DefaultLimits returns the production limits.
func DefaultLimits() Limits {
	return Limits{
		DefaultTimeout:   10 * time.Second,
		MinTimeout:       time.Millisecond,
		MaxTimeout:       120 * time.Second,
		TotalTime:        120 * time.Second,
		MaxCallouts:      100,
		MaxRequestBytes:  12 * 1024 * 1024,
		MaxResponseBytes: 12 * 1024 * 1024,
		MaxHeaderBytes:   64 << 10,
		PerTenant:        20,
		InFlight:         64,
	}
}

// Budget is the count and total time that a group of callouts shares. The
// caller chooses the group. It is safe for concurrent use.
type Budget struct {
	mu    sync.Mutex
	count int
	used  time.Duration
}

// NewBudget returns an empty budget.
func NewBudget() *Budget { return &Budget{} }

// start counts one callout and reserves its timeout, clamped to the
// remaining total time, so that callouts running at once never together
// exceed the total. It returns the reserved timeout, or false when the
// budget is spent.
func (b *Budget) start(l Limits, timeout time.Duration) (time.Duration, bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.count+1 > l.MaxCallouts {
		return 0, false
	}
	remaining := l.TotalTime - b.used
	if remaining <= 0 {
		return 0, false
	}
	b.count++
	if timeout > remaining {
		timeout = remaining
	}
	b.used += timeout
	return timeout, true
}

// Left returns the time left of l.TotalTime: zero when it is spent, never
// negative. Time reserved by callouts still running counts as used.
func (b *Budget) Left(l Limits) time.Duration {
	b.mu.Lock()
	defer b.mu.Unlock()
	return max(l.TotalTime-b.used, 0)
}

// Count returns how many callouts the budget has started.
func (b *Budget) Count() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.count
}

// finish settles a reservation: the time a callout took, clamped to 0 and
// its reserved timeout, replaces the reserved time.
func (b *Budget) finish(reserved, elapsed time.Duration) {
	if elapsed < 0 {
		elapsed = 0
	}
	if elapsed > reserved {
		elapsed = reserved
	}
	b.mu.Lock()
	b.used += elapsed - reserved
	b.mu.Unlock()
}

// Kinds of Error. The set is closed.
const (
	KindAddress   = "address"
	KindTimeout   = "timeout"
	KindSize      = "size"
	KindLimit     = "limit"
	KindAccess    = "access"
	KindConfig    = "config"
	KindToken     = "token"
	KindTransport = "transport"
)

// Fixed phrases for refusals of an address. Only these are ever printed.
const (
	reasonSpecial = "special-purpose address"
	reasonPort    = "port not allowed"
	reasonPlain   = "plain http not allowed"
	reasonScheme  = "scheme not allowed"
)

var kindPhrases = map[string]string{
	KindAddress:   "address not allowed",
	KindTimeout:   "deadline reached",
	KindSize:      "size limit exceeded",
	KindLimit:     "callout limit reached",
	KindAccess:    "no access",
	KindConfig:    "invalid callout settings",
	KindToken:     "token request failed",
	KindTransport: "connection failed",
}

// Error is every error the callout runtime returns. Its text names the
// credential, the method, the kind and the status, and a fixed phrase; it
// never holds a URL, a query, a header, a body, an address or the text of an
// underlying error.
type Error struct {
	Credential string
	Method     string
	Status     int
	Kind       string
	// External names the External Credential of which the user may use no
	// principal (D104-32). It is printed only for KindAccess.
	External string
	// reason is one of the reason constants above, or empty.
	reason string
}

func (e *Error) Error() string {
	s := "callout"
	if e.Credential != "" {
		s += " " + e.Credential
	}
	if e.Method != "" {
		s += " " + e.Method
	}
	kind := e.Kind
	phrase, ok := kindPhrases[kind]
	if !ok {
		kind, phrase = KindTransport, kindPhrases[KindTransport]
	}
	s += ": " + kind
	if e.Status != 0 {
		s += fmt.Sprintf(" (status %d)", e.Status)
	}
	if e.reason != "" {
		phrase = e.reason
	}
	if kind == KindAccess && e.External != "" {
		// The wording is ours; Salesforce's message is not documented (G104-13).
		phrase = "no principal of external credential " + e.External
	}
	return s + ": " + phrase
}

func refusal(reason string) *Error {
	return &Error{Kind: KindAddress, reason: reason}
}
