package callout

import (
	"context"
	"net/http"
	"sync"
	"testing"
	"time"
)

type countWatch struct {
	mu                 sync.Mutex
	begins, ends, open int
}

func (w *countWatch) Begin() { w.mu.Lock(); w.begins++; w.open++; w.mu.Unlock() }
func (w *countWatch) End()   { w.mu.Lock(); w.ends++; w.open--; w.mu.Unlock() }

func (w *countWatch) counts() (int, int, int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.begins, w.ends, w.open
}

// TestWatchSpansCallout: a Watch on the context is told when a callout
// begins, it is still open while the endpoint answers, and it is told when
// the callout ends. A callout refused before it is sent tells it nothing.
func TestWatchSpansCallout(t *testing.T) {
	t.Parallel()
	w := &countWatch{}
	var during int
	srv := startServer(t, http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		_, _, during = w.counts()
		rw.Write([]byte("ok"))
	}), true)
	c := testClient(t, "127.0.0.1/32", srv)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	ctx = WithWatch(ctx, w)
	req, err := http.NewRequest(http.MethodGet, srv.URL+"/", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := c.Exchange(ctx, Outbound{Tenant: "t1", Credential: "Test_Cred", Request: req})
	if err != nil {
		t.Fatalf("kind %s", kindOf(err))
	}
	resp.Release()
	if b, e, open := w.counts(); b != 1 || e != 1 || open != 0 || during != 1 {
		t.Fatalf("begins %d ends %d open %d during %d", b, e, open, during)
	}
	bad, err := http.NewRequest(http.MethodGet, "ftp://example.com/", nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.Exchange(ctx, Outbound{Tenant: "t1", Credential: "Test_Cred", Request: bad}); kindOf(err) != KindAddress {
		t.Fatalf("kind %s", kindOf(err))
	}
	if b, e, _ := w.counts(); b != 1 || e != 1 {
		t.Fatalf("a refused callout was watched: begins %d ends %d", b, e)
	}
}
