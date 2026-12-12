package bulk

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"
)

func uploadFault(in, lineEnding string) string {
	_, err := scanUpload(strings.NewReader(in), ',', lineEnding, "")
	var fe *FileError
	if errors.As(err, &fe) {
		return fe.Message
	} else if err != nil {
		return "error: " + err.Error()
	}
	return ""
}

// F48-16: a row at a limit passes, one over it fails the file.
func TestUploadRowLimits(t *testing.T) {
	field := func(n int) string { return strings.Repeat("x", n) }
	// Four fields that add up to the longest row.
	row := func(extra int) string {
		return strings.Join([]string{field(100_000), field(100_000), field(100_000), field(100_000 + extra)}, ",")
	}
	const tooLong = "InvalidBatch : Row 1 has a field with more than 131072 characters"
	for _, c := range []struct{ name, in, want string }{
		{"field", "A\n" + field(maxFieldChars) + "\n", ""},
		{"field over", "A\n" + field(maxFieldChars+1) + "\n", tooLong},
		{"field over without line ending", "A\n" + field(maxFieldChars+1), tooLong},
		{"field over in second row", "A\n\nok\n" + field(maxFieldChars+1) + "\n", strings.Replace(tooLong, "1", "2", 1)},
		{"quoted field", "A\n\"" + field(maxFieldChars-1) + "\"\"\"\n", ""},
		{"quoted field over", "A\n\"" + field(maxFieldChars) + "\"\"\"\n", tooLong},
		{"quoted field ending in a line break", "A\n\"" + field(maxFieldChars) + "\n\"\n", tooLong},
		{"wide characters", "A\n" + strings.Repeat("\U0001F600", maxFieldChars) + "\n", ""},
		{"wide characters over", "A\n" + strings.Repeat("\U0001F600", maxFieldChars+1) + "\n", tooLong},
		{"no character start", "A\n" + strings.Repeat("\x80", 4*maxFieldChars+1) + "\n", tooLong},
		{"row", "A,B,C,D\n" + row(0) + "\n", ""},
		{"row over", "A,B,C,D\n" + row(1) + "\n", "InvalidBatch : Row 1 has more than 400000 characters"},
		{"fields", "A\n" + strings.Repeat(",", maxRowFields-1) + "\n", ""},
		{"fields over", "A\n" + strings.Repeat(",", maxRowFields) + "\n", "InvalidBatch : Row 1 has more than 5000 fields"},
		{"header", field(maxHeaderChars) + "\n", ""},
		{"header over", field(maxHeaderChars+1) + "\n", "InvalidBatch : The header has more than 32000 characters"},
	} {
		if got := uploadFault(c.in, "LF"); got != c.want {
			t.Errorf("%s: %q, want %q", c.name, got, c.want)
		}
		if strings.Contains(c.in, "\"") {
			continue // the line break inside a quoted cell stays as it is
		}
		if got := uploadFault(strings.ReplaceAll(c.in, "\n", "\r\n"), "CRLF"); got != c.want {
			t.Errorf("%s with CRLF: %q, want %q", c.name, got, c.want)
		}
	}
	// The server's own result files are read without the limits.
	if err := Validate(strings.NewReader("A\n"+field(maxRowChars+1)+"\n"), ',', "LF"); err != nil {
		t.Error("unlimited reader:", err)
	}
}

// endless gives head once and then repeat for ever, and counts what was read.
type endless struct {
	head, repeat string
	read         int
}

func (e *endless) Read(p []byte) (int, error) {
	if e.read > 64<<20 {
		return 0, io.EOF // an unlimited reader must not fill the memory
	}
	for i := range p {
		if n := e.read + i; n < len(e.head) {
			p[i] = e.head[n]
		} else {
			p[i] = e.repeat[(n-len(e.head))%len(e.repeat)]
		}
	}
	e.read += len(p)
	return len(p), nil
}

// F48-16: the reader gives up soon after a limit, however long the row is.
func TestUploadReaderStopsAtLimit(t *testing.T) {
	for _, c := range []struct{ name, head, repeat string }{
		{"field", "A\n", "x"}, {"open quote", "A\n\"", "x"}, {"quotes", "A\n\"", "\"\""}, {"fields", "A\n", ","},
		{"carriage returns", "A\n", "\r"}, {"no character start", "A\n", "\x80"}, {"header", "", "x"}, {"header fields", "", ","},
	} {
		in := &endless{head: c.head, repeat: c.repeat}
		_, err := scanUpload(in, ',', "LF", "")
		var fe *FileError
		if !errors.As(err, &fe) || fe.Message == msgUnclosedQuote || in.read > 1<<20 {
			t.Errorf("%s: %v after %d bytes", c.name, err, in.read)
		}
	}
}

// F48-16: the job fails before any row runs, and the upload can be fetched
// again as it was.
func TestOversizedRowFailsJob(t *testing.T) {
	f := setupIngest(t)
	body := "Name,Description\nfine,x\nbig," + strings.Repeat("x", maxFieldChars+1) + "\n"
	j := f.job(JobSpec{Operation: "insert", LineEnding: "LF"}, body)
	f.process(&j)
	got := f.get(j.ID)
	if got.State != StateFailed || got.ErrorMessage != "InvalidBatch : Row 2 has a field with more than 131072 characters" || got.RecordsProcessed != 0 {
		t.Fatalf("job %s %q %d", got.State, got.ErrorMessage, got.RecordsProcessed)
	}
	if n := len(f.rec.calls("create")); n != 0 {
		t.Fatal("rows ran:", n)
	}
	if f.results(j.ID, ResultUnprocessed) != body {
		t.Fatal("unprocessed is not the upload")
	}
	if s := f.results(j.ID, ResultSuccessful); s != "\"sf__Id\",\"sf__Created\",Name,Description\n" {
		t.Fatalf("successful %q", s)
	}
}

func TestKeySet(t *testing.T) {
	s := newKeySet()
	// 300,000 keys, every third of them again, and one key over and over.
	for i := range 300_000 {
		s.add(fmt.Sprint("k", i))
		s.add("same")
		if i%3 == 0 {
			s.add(fmt.Sprint("k", i))
		}
	}
	held := 0
	for _, b := range s.buckets {
		held += cap(b)
	}
	if held > 2*300_000+256*2*minBucket {
		t.Errorf("%d entries held for 300,001 keys", held)
	}
	s.finish()
	for i := range 300_000 {
		if got := s.repeated(fmt.Sprint("k", i)); got != (i%3 == 0) {
			t.Fatalf("k%d repeated: %v", i, got)
		}
	}
	if !s.repeated("same") || s.repeated("never added") || (*keySet)(nil).repeated("same") {
		t.Error("same, unknown or nil set")
	}
}
