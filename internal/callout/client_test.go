// Tests of Exchange's limits and errors, without a database: response, request
// and header sizes, one deadline over the whole callout, the shared count
// and time budget, the per-tenant running limit, error text and NewClient.
// Listeners are TLS servers on 127.0.0.1, opened through an allowlist in the
// policy value. No test compares elapsed time to a limit: deadlines are
// reached by listeners that never finish, budget time comes from a fake
// clock, and each test guards itself with a deadline of seconds. Tests print
// only whether a marker was found.
package callout

import (
	"bytes"
	"compress/gzip"
	"context"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestResponseTooLarge(t *testing.T) {
	t.Parallel()
	const capBytes = 1024
	srv := startServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/exact":
			w.Write(bytes.Repeat([]byte("a"), capBytes))
		case "/over":
			w.Write(bytes.Repeat([]byte("a"), capBytes+1))
		case "/gzip":
			var buf bytes.Buffer
			zw := gzip.NewWriter(&buf)
			zw.Write(make([]byte, 64*capBytes))
			zw.Close()
			w.Header().Set("Content-Encoding", "gzip")
			w.Write(buf.Bytes())
		}
	}), true)
	c := testClient(t, "127.0.0.1/32", srv)
	c.Limits.MaxResponseBytes = capBytes
	resp, err := get(t, c, "t1", srv.URL+"/exact", nil)
	if err != nil || len(resp.Body) != capBytes {
		t.Fatalf("exactly the cap: want success, got kind %s", kindOf(err))
	}
	for _, path := range []string{"/over", "/gzip"} {
		_, err := get(t, c, "t1", srv.URL+path, nil)
		if kindOf(err) != KindSize {
			t.Errorf("%s: want size, got %s", path, kindOf(err))
		}
	}
}

func TestTokenResponseCapped(t *testing.T) {
	t.Parallel()
	const marker = "TOKEN_BODY_MARKER"
	srv := startServer(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"access_token":"`+marker+strings.Repeat("x", 2048)+`"}`)
	}), true)
	c := testClient(t, "127.0.0.1/32", srv)
	c.Limits.MaxResponseBytes = 1024
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/token", strings.NewReader("grant_type=client_credentials"))
	_, err := sendReq(t, c, "t1", req, 0, nil)
	if kindOf(err) != KindSize {
		t.Fatalf("want size, got %s", kindOf(err))
	}
	if strings.Contains(err.Error(), marker) {
		t.Error("token response marker found in the error")
	}
}

// TestPerCallResponseCap: Outbound.MaxResponseBytes accepts a body of
// exactly its size and refuses one byte more, and a value above
// Limits.MaxResponseBytes is clamped to the limit.
func TestPerCallResponseCap(t *testing.T) {
	t.Parallel()
	const limit, perCall = 4096, 1024
	srv := startServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := map[string]int{"/at": perCall, "/over": perCall + 1, "/limit": limit, "/overlimit": limit + 1}[r.URL.Path]
		w.Write(bytes.Repeat([]byte("a"), n))
	}), true)
	c := testClient(t, "127.0.0.1/32", srv)
	c.Limits.MaxResponseBytes = limit
	send := func(path string, maxBytes int64) (*Response, error) {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, srv.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		return c.Exchange(ctx, Outbound{Tenant: "t1", Credential: "Test_Cred", Request: req, MaxResponseBytes: maxBytes})
	}
	if resp, err := send("/at", perCall); err != nil || len(resp.Body) != perCall {
		t.Errorf("exactly the per-call cap: want success, got kind %s", kindOf(err))
	}
	if _, err := send("/over", perCall); kindOf(err) != KindSize {
		t.Errorf("one byte over the per-call cap: want size, got %s", kindOf(err))
	}
	if resp, err := send("/limit", 2*limit); err != nil || len(resp.Body) != limit {
		t.Errorf("a per-call cap above the limit, body at the limit: want success, got kind %s", kindOf(err))
	}
	if _, err := send("/overlimit", 2*limit); kindOf(err) != KindSize {
		t.Errorf("a per-call cap above the limit is not clamped: want size, got %s", kindOf(err))
	}
}

func TestRequestTooLarge(t *testing.T) {
	t.Parallel()
	srv := startServer(t, http.HandlerFunc(okHandler), true)
	c := testClient(t, "127.0.0.1/32", srv)
	c.Limits.MaxRequestBytes = 16
	req, _ := http.NewRequest(http.MethodPost, srv.URL, strings.NewReader(strings.Repeat("b", 17)))
	if _, err := sendReq(t, c, "t1", req, 0, nil); kindOf(err) != KindSize {
		t.Errorf("want size, got %s", kindOf(err))
	}
	if srv.conns.Load() != 0 {
		t.Error("an oversized request reached the network")
	}
	req, _ = http.NewRequest(http.MethodPost, srv.URL, strings.NewReader(strings.Repeat("b", 16)))
	if _, err := sendReq(t, c, "t1", req, 0, nil); err != nil {
		t.Errorf("request at the cap: got kind %s", kindOf(err))
	}
}

func TestHeaderTooLarge(t *testing.T) {
	t.Parallel()
	srv := startServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/big" {
			w.Header().Set("X-Big", strings.Repeat("h", 8000))
		}
		io.WriteString(w, "ok")
	}), true)
	c := testClient(t, "127.0.0.1/32", srv)
	c.Limits.MaxHeaderBytes = 4096
	if _, err := get(t, c, "t1", srv.URL+"/big", nil); kindOf(err) != KindSize {
		t.Errorf("want size, got %s", kindOf(err))
	}
	if _, err := get(t, c, "t1", srv.URL+"/small", nil); err != nil {
		t.Errorf("small header: got kind %s", kindOf(err))
	}
}

func TestCalloutDeadline(t *testing.T) {
	t.Parallel()
	stop := make(chan struct{})
	trickle := startServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		for {
			if _, err := w.Write([]byte("x")); err != nil {
				return
			}
			w.(http.Flusher).Flush()
			select {
			case <-r.Context().Done():
				return
			case <-stop:
				return
			case <-time.After(20 * time.Millisecond):
			}
		}
	}), true)
	t.Cleanup(func() { close(stop) })

	silent, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var held []net.Conn
	var mu sync.Mutex
	go func() {
		for {
			conn, err := silent.Accept()
			if err != nil {
				return
			}
			mu.Lock()
			held = append(held, conn)
			mu.Unlock()
		}
	}()
	t.Cleanup(func() {
		silent.Close()
		mu.Lock()
		for _, conn := range held {
			conn.Close()
		}
		mu.Unlock()
	})

	c := testClient(t, "127.0.0.1/32", trickle)
	cases := map[string]string{
		"trickling body":  trickle.URL,
		"silent listener": "https://" + silent.Addr().String() + "/",
		"slow DNS":        "https://slow.example:443/",
	}
	for name, url := range cases {
		cl := c
		if name == "slow DNS" {
			cl = testClient(t, "", nil)
			cl.Resolver = &fakeResolver{block: true}
		}
		req, _ := http.NewRequest(http.MethodGet, url, nil)
		// The parent has no deadline; only a watchdog of seconds cancels it,
		// so a timeout with the parent still live comes from Outbound.Timeout.
		parent, cancel := context.WithCancel(context.Background())
		done := make(chan struct{})
		go func() {
			select {
			case <-time.After(15 * time.Second):
				cancel()
			case <-done:
			}
		}()
		_, err := cl.Exchange(parent, Outbound{Tenant: "t1", Credential: "Test_Cred", Request: req, Timeout: 300 * time.Millisecond})
		parentErr := parent.Err()
		close(done)
		cancel()
		if kindOf(err) != KindTimeout || parentErr != nil {
			t.Errorf("%s: want timeout with the parent live, got %s (parent ended: %v)", name, kindOf(err), parentErr != nil)
		}
	}
}

func TestCountAndTotalBudget(t *testing.T) {
	t.Parallel()
	srv := startServer(t, http.HandlerFunc(okHandler), true)
	c := testClient(t, "127.0.0.1/32", srv)
	c.Limits.MaxCallouts = 2
	b := NewBudget()
	for i := 0; i < 2; i++ {
		if _, err := get(t, c, "t1", srv.URL, b); err != nil {
			t.Fatalf("call %d: got kind %s", i+1, kindOf(err))
		}
	}
	if _, err := get(t, c, "t1", srv.URL, b); kindOf(err) != KindLimit {
		t.Errorf("third call: want limit, got %s", kindOf(err))
	}
	if n := srv.conns.Load(); n != 2 {
		t.Errorf("connections = %d, want 2", n)
	}
	// A nil budget is a fresh one for each call.
	for i := 0; i < 2; i++ {
		if _, err := get(t, c, "t1", srv.URL, nil); err != nil {
			t.Errorf("nil budget call %d: got kind %s", i+1, kindOf(err))
		}
	}

	// Exchange reads the clock at its start and end, so each call takes 10 s on
	// the fake clock. 20 s in total: each call reserves the default 10 s and
	// uses them, so every real deadline stays 10 s and the third is refused.
	timed := testClient(t, "127.0.0.1/32", srv)
	timed.Limits.TotalTime = 20 * time.Second
	var mu sync.Mutex
	now := time.Unix(1_000_000_000, 0)
	timed.Now = func() time.Time {
		mu.Lock()
		defer mu.Unlock()
		now = now.Add(10 * time.Second)
		return now
	}
	tb := NewBudget()
	for i := 0; i < 2; i++ {
		if _, err := get(t, timed, "t1", srv.URL, tb); err != nil {
			t.Fatalf("timed call %d: got kind %s", i+1, kindOf(err))
		}
	}
	before := srv.conns.Load()
	if _, err := get(t, timed, "t1", srv.URL, tb); kindOf(err) != KindLimit {
		t.Errorf("after the total time: want limit, got %s", kindOf(err))
	}
	if srv.conns.Load() != before {
		t.Error("a call beyond the budget reached the network")
	}
}

func TestConcurrencyPerTenant(t *testing.T) {
	t.Parallel()
	arrived := make(chan struct{}, 8)
	release := make(chan struct{})
	var once sync.Once
	free := func() { once.Do(func() { close(release) }) }
	srv := startServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		arrived <- struct{}{}
		select {
		case <-release:
		case <-r.Context().Done():
		}
		io.WriteString(w, "ok")
	}), true)
	t.Cleanup(free)
	c := testClient(t, "127.0.0.1/32", srv)
	c.Limits.PerTenant = 2

	var wg sync.WaitGroup
	errs := make(chan error, 4)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	run := func(tenant string) {
		req, err := http.NewRequest(http.MethodGet, srv.URL, nil)
		if err != nil {
			t.Fatal(err)
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := c.Exchange(ctx, Outbound{Tenant: tenant, Credential: "Test_Cred", Request: req})
			errs <- err
		}()
	}
	waitArrival := func() {
		select {
		case <-arrived:
		case <-time.After(10 * time.Second):
			t.Fatal("handler not reached")
		}
	}
	run("t1")
	run("t1")
	waitArrival()
	waitArrival()
	if _, err := get(t, c, "t1", srv.URL, nil); kindOf(err) != KindLimit {
		t.Errorf("third running call: want limit, got %s", kindOf(err))
	}
	run("t2")
	waitArrival()
	free()
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Errorf("running call failed: kind %s", kindOf(err))
		}
	}
	if _, err := get(t, c, "t1", srv.URL, nil); err != nil {
		t.Errorf("after release: got kind %s", kindOf(err))
	}
}

func TestSendConfig(t *testing.T) {
	t.Parallel()
	c := testClient(t, "127.0.0.1/32", nil)
	req, _ := http.NewRequest(http.MethodGet, "https://127.0.0.1:1/", nil)
	for _, d := range []time.Duration{-time.Second, 121 * time.Second} {
		if _, err := sendReq(t, c, "t1", req, d, nil); kindOf(err) != KindConfig {
			t.Errorf("timeout %v: want config, got %s", d, kindOf(err))
		}
	}
	if _, err := sendReq(t, c, "", req, 0, nil); kindOf(err) != KindConfig {
		t.Errorf("no tenant: want config, got %s", kindOf(err))
	}
	user, _ := http.NewRequest(http.MethodGet, "https://u:p@127.0.0.1:1/", nil)
	if _, err := sendReq(t, c, "t1", user, 0, nil); kindOf(err) != KindConfig {
		t.Errorf("userinfo: want config, got %s", kindOf(err))
	}
	var zero Client
	if _, err := sendReq(t, &zero, "t1", req, 0, nil); err == nil {
		t.Error("a client with zero limits sent a callout")
	}
}

func TestErrorText(t *testing.T) {
	t.Parallel()
	markers := []string{"QUERY_MARKER", "HEADER_MARKER", "BODY_MARKER", "RESP_MARKER", "10.11.12.13"}
	check := func(name string, err error) {
		t.Helper()
		if err == nil {
			t.Errorf("%s: no error", name)
			return
		}
		for _, m := range markers {
			if strings.Contains(err.Error(), m) {
				t.Errorf("%s: a marker was found in the error text", name)
			}
		}
	}
	kinds := []string{KindAddress, KindTimeout, KindSize, KindLimit, KindAccess, KindConfig, KindToken, KindTransport}
	for _, k := range kinds {
		e := &Error{Credential: "Cred", Method: "POST", Status: 500, Kind: k}
		if !strings.HasPrefix(e.Error(), "callout Cred POST: "+k+" (status 500): ") {
			t.Errorf("kind %s: unexpected text form", k)
		}
		check(k, e)
	}
	c := testClient(t, "", nil)
	req, _ := http.NewRequest(http.MethodPost, "https://10.11.12.13:8443/p?q=QUERY_MARKER", strings.NewReader("BODY_MARKER"))
	req.Header.Set("X-Test", "HEADER_MARKER")
	_, err := sendReq(t, c, "t1", req, 0, nil)
	if kindOf(err) != KindAddress {
		t.Errorf("want address, got %s", kindOf(err))
	}
	check("address", err)

	srv := startServer(t, http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, "RESP_MARKER"+strings.Repeat("r", 64))
	}), true)
	sc := testClient(t, "127.0.0.1/32", srv)
	sc.Limits.MaxResponseBytes = 16
	req, _ = http.NewRequest(http.MethodPost, srv.URL+"/p?q=QUERY_MARKER", strings.NewReader("BODY_MARKER"))
	req.Header.Set("X-Test", "HEADER_MARKER")
	_, err = sendReq(t, sc, "t1", req, 0, nil)
	if kindOf(err) != KindSize {
		t.Errorf("want size, got %s", kindOf(err))
	}
	check("size", err)
}

func TestNewClientEnv(t *testing.T) {
	t.Parallel()
	var asked []string
	lookup := func(env map[string]string) func(string) (string, bool) {
		return func(name string) (string, bool) {
			asked = append(asked, name)
			v, ok := env[name]
			return v, ok
		}
	}
	c, err := NewClient(lookup(map[string]string{EnvAllow: "127.0.0.1/32", "HTTPS_PROXY": "http://127.0.0.1:1"}))
	if err != nil {
		t.Fatal(err)
	}
	if len(asked) != 1 || asked[0] != EnvAllow {
		t.Errorf("NewClient read %d variables, want only %s", len(asked), EnvAllow)
	}
	if c.Resolver != net.DefaultResolver || c.Dialer == nil || c.Now == nil || c.Roots != nil || c.Limits != DefaultLimits() {
		t.Error("NewClient did not set the production values")
	}
	if c.Policy.CheckAddr(netip.MustParseAddr("127.0.0.1"), 8443, false, true) != nil {
		t.Error("NewClient ignored the allowlist")
	}
	_, err = NewClient(lookup(map[string]string{EnvAllow: "ok.example, bad_VALUE_MARKER"}))
	if err == nil || !strings.Contains(err.Error(), EnvAllow) || strings.Contains(err.Error(), "VALUE_MARKER") {
		t.Error("malformed value: want an error naming the variable without the value")
	}
	if _, err := NewClient(nil); err == nil {
		t.Error("nil lookup accepted")
	}
}
