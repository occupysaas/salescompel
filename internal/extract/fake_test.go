package extract

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

// fake is a source org stand-in shared by the extract tests.
//
//	f := newFake(t)
//	f.handle("GET /services/data/v65.0/sobjects", h) // http.ServeMux pattern
//	f.URL                                            // base URL for NewClient
//	f.calls()                                        // "METHOD /path" per request, in order
//	f.expectToken("tok")                             // non-SOAP calls without that Bearer token get 401
type fake struct {
	URL string

	mu    sync.Mutex
	log   []string
	token string
	mux   *http.ServeMux
}

func newFake(t *testing.T) *fake {
	t.Helper()
	f := &fake{mux: http.NewServeMux()}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.log = append(f.log, r.Method+" "+r.URL.Path)
		tok := f.token
		f.mu.Unlock()
		if tok != "" && !strings.HasPrefix(r.URL.Path, "/services/Soap/") &&
			r.Header.Get("Authorization") != "Bearer "+tok {
			w.WriteHeader(http.StatusUnauthorized)
			fmt.Fprint(w, `[{"message":"m","errorCode":"INVALID_SESSION_ID"}]`)
			return
		}
		f.mux.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	f.URL = srv.URL
	return f
}

func (f *fake) handle(pattern string, h http.HandlerFunc) { f.mux.HandleFunc(pattern, h) }

func (f *fake) expectToken(tok string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.token = tok
}

func (f *fake) calls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.log...)
}
