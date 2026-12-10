package platform

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
)

type handlerTransport struct {
	handler  http.Handler
	progress io.Writer
}

func (handlerTransport) ServesInProcess() {}

// InProcessTransport serves client requests directly through h.
func InProcessTransport(h http.Handler) http.RoundTripper { return handlerTransport{handler: h} }

type streamingResponse struct {
	recorder *httptest.ResponseRecorder
	writer   *io.PipeWriter
	ready    chan *http.Response
	reader   *io.PipeReader
	sent     bool
}

func (s *streamingResponse) Header() http.Header { return s.recorder.Header() }
func (s *streamingResponse) WriteHeader(code int) {
	if s.sent {
		return
	}
	s.recorder.WriteHeader(code)
	res := s.recorder.Result()
	res.Body = s.reader
	s.sent = true
	s.ready <- res
}
func (s *streamingResponse) Write(p []byte) (int, error) {
	if !s.sent && s.Header().Get("Content-Type") == "" {
		s.Header().Set("Content-Type", http.DetectContentType(p))
	}
	s.WriteHeader(http.StatusOK)
	return s.writer.Write(p)
}
func (s *streamingResponse) Flush() { s.WriteHeader(http.StatusOK) }

func (t handlerTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	ctx := req.Context()
	r, w := io.Pipe()
	resp := &streamingResponse{recorder: httptest.NewRecorder(), reader: r, writer: w, ready: make(chan *http.Response, 1)}
	incoming := req.Clone(ctx)
	incoming.RequestURI = req.URL.RequestURI()
	if incoming.Body == nil {
		incoming.Body = http.NoBody
	}
	stop := context.AfterFunc(ctx, func() { r.CloseWithError(ctx.Err()) })
	go func() {
		defer stop()
		defer incoming.Body.Close()
		defer func() {
			if recover() != nil {
				if t.progress != nil {
					fmt.Fprintln(t.progress, "in-process HTTP handler panicked")
				}
				w.CloseWithError(fmt.Errorf("in-process HTTP handler aborted"))
				close(resp.ready)
				return
			}
			resp.WriteHeader(http.StatusOK)
			w.Close()
		}()
		t.handler.ServeHTTP(resp, incoming)
	}()
	select {
	case res := <-resp.ready:
		if res == nil {
			return nil, io.ErrUnexpectedEOF
		}
		res.Request = req
		return res, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
