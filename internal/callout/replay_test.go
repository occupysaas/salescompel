package callout

import (
	"io"
	"net/http"
	"sync/atomic"
	"testing"
)

// TestCalloutNotResent: a GET the server read and then dropped without an
// answer fails once and is not sent again. Go's transport resends an
// idempotent request on a reused connection that closed; callouts never
// reuse one, so the server sees the request exactly once.
func TestCalloutNotResent(t *testing.T) {
	t.Parallel()
	var dropped atomic.Int32
	srv := startServer(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/drop" {
			io.WriteString(w, "ok")
			return
		}
		dropped.Add(1)
		conn, _, err := http.NewResponseController(w).Hijack()
		if err != nil {
			t.Error(err)
			return
		}
		conn.Close()
	}), true)
	c := testClient(t, "127.0.0.1/32", srv)
	base := "https://127.0.0.1:" + srv.port()
	// A first callout leaves a connection a pooling transport would reuse.
	if resp, err := get(t, c, "t1", base+"/ok", nil); err != nil {
		t.Fatal(err)
	} else {
		resp.Release()
	}
	if resp, err := get(t, c, "t1", base+"/drop", nil); err == nil {
		resp.Release()
		t.Fatal("a dropped callout succeeded")
	}
	if n := dropped.Load(); n != 1 {
		t.Fatalf("the server saw the dropped GET %d times, want 1", n)
	}
	if n := srv.conns.Load(); n != 2 {
		t.Fatalf("connections = %d, want 2 (one per callout)", n)
	}
}
