package bulk

import (
	"io"
	"strings"
	"testing"
)

// A body that ends cleanly may end on a short chunk; one that is cut short
// (net/http reports io.ErrUnexpectedEOF) must fail.
func TestReadChunkTruncatedBody(t *testing.T) {
	buf := make([]byte, 8)
	n, e := readChunk(&eofTracker{r: strings.NewReader("abc")}, buf)
	if n != 3 || e != io.EOF {
		t.Fatalf("clean short chunk: n=%d err=%v", n, e)
	}
	n, e = readChunk(&eofTracker{r: &failingBody{n: 3, err: io.ErrUnexpectedEOF}}, buf)
	if n != 3 || e != io.ErrUnexpectedEOF {
		t.Fatalf("truncated body: n=%d err=%v", n, e)
	}
}
