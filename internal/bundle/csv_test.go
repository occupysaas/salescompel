package bundle

import (
	"archive/zip"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
	"testing/iotest"
)

func csvObject(parts ...string) *ObjectFile {
	o := &ObjectFile{Name: "Account"}
	for _, part := range parts {
		o.Parts = append(o.Parts, Entry{Path: "Account.csv", Open: func() (io.ReadCloser, error) {
			return io.NopCloser(strings.NewReader(part)), nil
		}})
	}
	return o
}

func TestCSVSalesforceShapes(t *testing.T) {
	o := csvObject("\ufeffId,Name\r\n1,first\r\n2,\"a\r\nb, c\"\r\n", "id,NAME\n3,\"x\ny\r\nz\"\"!\"\n")
	checkCSV(t, o, []string{"Id", "Name"}, [][]string{{"1", "first"}, {"2", "a\r\nb, c"}, {"3", "x\ny\r\nz\"!"}})
}

func TestCSVBulkQuotedLF(t *testing.T) {
	checkCSV(t, csvObject("\"Id\",\"Name\"\n\"1\",\"\"\n"), []string{"Id", "Name"}, [][]string{{"1", ""}})
}

func TestCSVEmptyQuery(t *testing.T) {
	for _, part := range []string{"\n", "", "\r\n"} {
		checkCSV(t, csvObject(part), nil, nil)
	}
}

func checkCSV(t *testing.T, o *ObjectFile, header []string, rows [][]string) {
	t.Helper()
	got, problems := o.Header()
	if len(problems) != 0 || !slices.Equal(got, header) {
		t.Fatalf("Header = %q, %v", got, problems)
	}
	count := 0
	problems, err := o.Rows(func(n int, rec []string) error {
		count++
		if n != count || n > len(rows) || !slices.Equal(rec, rows[count-1]) {
			t.Fatalf("unexpected record %d = %q", n, rec)
		}
		return nil
	})
	if err != nil || len(problems) != 0 || count != len(rows) {
		t.Fatalf("Rows = %v, %v (%d records)", problems, err, count)
	}
}

func checkCSVProblem(t *testing.T, o *ObjectFile, code string, rows ...int) {
	t.Helper()
	check := func(ps []Problem) {
		t.Helper()
		if len(ps) != 1 || ps[0].Code != code || ps[0].Path != "Account.csv" || !slices.Equal(ps[0].Rows, rows) {
			t.Fatalf("problems = %+v, want %s rows %v", ps, code, rows)
		}
	}
	if len(rows) == 0 {
		_, ps := o.Header()
		check(ps)
	}
	ps, err := o.Rows(func(int, []string) error { return nil })
	if err != nil {
		t.Fatal(err)
	}
	check(ps)
}

func TestCSVLatin1(t *testing.T) {
	checkCSVProblem(t, csvObject("Name\nCaf\xe9\n"), "encoding-not-utf8", 1)
}

func TestCSVNul(t *testing.T) {
	checkCSVProblem(t, csvObject("Id\n1\x00\n"), "encoding-not-utf8", 1)
	checkCSVProblem(t, csvObject("Id\x00\n"), "encoding-not-utf8")
}

func TestCSVMalformed(t *testing.T) {
	checkCSVProblem(t, csvObject("Name\n\"start\nend\n"), "csv-malformed", 1)
	checkCSVProblem(t, csvObject("Id,Name\n1,\"x\ny\"\n2\n3\n"), "csv-malformed", 2)
	for _, part := range []string{"Name,NAME\n", "\nvalue\n", "Id,\n"} {
		checkCSVProblem(t, csvObject(part), "csv-malformed")
	}
}

func TestCSVSplitMismatch(t *testing.T) {
	checkCSVProblem(t, csvObject("Id,Name\n", "Id,Phone\n"), "object-split-mismatch")
}

func TestCSVCorruptPart(t *testing.T) {
	o := csvObject("")
	o.Parts[0].Open = func() (io.ReadCloser, error) {
		return io.NopCloser(io.MultiReader(strings.NewReader("Id\n1\n"), iotest.ErrReader(zip.ErrChecksum))), nil
	}
	ps, err := o.Rows(func(int, []string) error { return nil })
	if err != nil || len(ps) != 1 || ps[0].Code != "archive-corrupt" {
		t.Fatalf("Rows = %+v, %v", ps, err)
	}
}

func TestCSVCallbackStopsScan(t *testing.T) {
	o := csvObject("Id\n1\n2\n", "Id\n3\n")
	stop := errors.New("stop")
	calls := 0
	ps, err := o.Rows(func(int, []string) error { calls++; return stop })
	if err != stop || calls != 1 || len(ps) != 0 {
		t.Fatalf("Rows = %+v, %v (%d callbacks)", ps, err, calls)
	}
}
