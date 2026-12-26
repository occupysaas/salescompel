// Tests over HTTP/2 and of the decoded-size rules, without a database: the
// header and body limits and the dialed-address check hold on an HTTP/2
// listener (the handler records that HTTP/2 was used), a caller's
// Accept-Encoding cannot turn off decoding, and a Range request is refused.
// Listeners are TLS servers on 127.0.0.1 opened through an allowlist in the
// policy value.
package callout

import (
	"bytes"
	"compress/gzip"
	"io"
	"net/http"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
)

// protoCount records how many requests a handler served, and how many of
// them over HTTP/2.
type protoCount struct {
	all, h2 atomic.Int32
}

// sizeHandler answers /exact with capBytes bytes, /over with one more,
// /gzip with a small gzip body that decodes to 64 times the cap, /big with
// one 8000-byte header, and /many with eight headers of 1000 bytes each.
func sizeHandler(capBytes int, pc *protoCount) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		pc.all.Add(1)
		if r.ProtoMajor == 2 {
			pc.h2.Add(1)
		}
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
		case "/big":
			w.Header().Set("X-Big", strings.Repeat("h", 8000))
			io.WriteString(w, "ok")
		case "/many":
			for i := 0; i < 8; i++ {
				w.Header().Set("X-Part-"+string(rune('a'+i)), strings.Repeat("h", 1000))
			}
			io.WriteString(w, "ok")
		default:
			io.WriteString(w, "ok")
		}
	}
}

// startH2 starts a TLS listener that offers HTTP/2.
func startH2(t *testing.T, h http.Handler) *testServer {
	t.Helper()
	s := newServer(h)
	s.EnableHTTP2 = true
	s.StartTLS()
	t.Cleanup(s.Close)
	return s
}

func TestHTTP2Limits(t *testing.T) {
	t.Parallel()
	const capBytes = 1024
	var pc protoCount
	srv := startH2(t, sizeHandler(capBytes, &pc))
	c := testClient(t, "127.0.0.1/32", srv)
	c.Limits.MaxResponseBytes = capBytes
	c.Limits.MaxHeaderBytes = 4096

	resp, err := get(t, c, "t1", srv.URL+"/exact", nil)
	if err != nil || len(resp.Body) != capBytes {
		t.Fatalf("exactly the cap: want success, got kind %s", kindOf(err))
	}
	for _, path := range []string{"/over", "/gzip", "/many"} {
		if _, err := get(t, c, "t1", srv.URL+path, nil); kindOf(err) != KindSize {
			t.Errorf("%s over HTTP/2: want size, got %s", path, kindOf(err))
		}
	}
	// One header value longer than the whole limit: the HTTP/2 decoder
	// refuses the string itself (COMPRESSION_ERROR) before the list size is
	// counted, so the callout fails as transport, never succeeds.
	if _, err := get(t, c, "t1", srv.URL+"/big", nil); kindOf(err) != KindSize && kindOf(err) != KindTransport {
		t.Errorf("/big over HTTP/2: want size or transport, got %s", kindOf(err))
	}
	if pc.all.Load() == 0 || pc.h2.Load() != pc.all.Load() {
		t.Fatalf("HTTP/2 served %d of %d requests", pc.h2.Load(), pc.all.Load())
	}

	// A name answering the listener's address, outside the only range.
	before := srv.conns.Load()
	r := testClient(t, "127.0.0.2/32", srv)
	r.Resolver = &fakeResolver{answers: [][]netip.Addr{addrs("127.0.0.1")}}
	if _, err := get(t, r, "t1", "https://example.com:"+srv.port()+"/", nil); kindOf(err) != KindAddress {
		t.Errorf("refused address over HTTP/2: want address, got %s", kindOf(err))
	}
	if srv.conns.Load() != before {
		t.Error("a refused dial reached the HTTP/2 listener")
	}
}

func TestAcceptEncodingAndRange(t *testing.T) {
	t.Parallel()
	const capBytes = 1024
	var pc protoCount
	srv := startServer(t, sizeHandler(capBytes, &pc), true)
	c := testClient(t, "127.0.0.1/32", srv)
	c.Limits.MaxResponseBytes = capBytes

	// A caller's Accept-Encoding, in any case, is dropped: the transport
	// asks for gzip itself and decodes it, so the cap counts decoded bytes.
	for _, name := range []string{"Accept-Encoding", "accept-encoding"} {
		req, _ := http.NewRequest(http.MethodGet, srv.URL+"/gzip", nil)
		req.Header[name] = []string{"gzip"}
		if _, err := sendReq(t, c, "t1", req, 0, nil); kindOf(err) != KindSize {
			t.Errorf("caller Accept-Encoding %q: want size, got %s", name, kindOf(err))
		}
		if len(req.Header[name]) != 1 {
			t.Error("Exchange changed the caller's header")
		}
	}

	before := srv.conns.Load()
	for _, name := range []string{"Range", "range"} {
		req, _ := http.NewRequest(http.MethodGet, srv.URL+"/exact", nil)
		req.Header[name] = []string{"bytes=0-10"}
		if _, err := sendReq(t, c, "t1", req, 0, nil); kindOf(err) != KindConfig {
			t.Errorf("Range header %q: want config, got %s", name, kindOf(err))
		}
	}
	if srv.conns.Load() != before {
		t.Error("a Range request reached the network")
	}
}
