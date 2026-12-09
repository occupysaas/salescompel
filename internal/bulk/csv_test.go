package bulk

import (
	"bytes"
	"errors"
	"io"
	"reflect"
	"strings"
	"testing"
)

// observedMalformed is one malformed.json case (a map keyed by case name).
type observedMalformed struct {
	Stage        string `json:"stage"`
	ErrorMessage string `json:"errorMessage"`
	Unprocessed  struct {
		Status int    `json:"status"`
		Body   string `json:"body"`
	} `json:"unprocessed"`
	Failed struct {
		Body string `json:"body"`
	} `json:"failed"`
}

func malformed(t *testing.T) map[string]observedMalformed {
	t.Helper()
	var all map[string]observedMalformed
	unmarshal(t, readFixture(t, "malformed.json"), &all)
	return all
}

// Row is one parsed row, for tests.
type Row struct {
	Cells []string
	Raw   []byte
	Err   *RowError
}

// ReadAll parses a whole upload, for tests.
func ReadAll(r io.Reader, delimiter rune, lineEnding string) ([]string, []Row, error) {
	rd := NewReader(r, delimiter, lineEnding)
	header, err := rd.Header()
	if err == io.EOF {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	var rows []Row
	for {
		cells, raw, err := rd.Next()
		if err == io.EOF {
			return header, rows, nil
		}
		if re, ok := err.(*RowError); ok {
			rows = append(rows, Row{Cells: cells, Raw: raw, Err: re})
			continue
		}
		if err != nil {
			return nil, nil, err
		}
		rows = append(rows, Row{Cells: cells, Raw: raw})
	}
}

func TestCSVValidate(t *testing.T) {
	if err := Validate(strings.NewReader("A,B\n1\n2,3\n"), ',', "LF"); err != nil {
		t.Fatal(err)
	}
	if err := Validate(strings.NewReader(""), ',', "LF"); err != nil {
		t.Fatal(err)
	}
	for in, le := range map[string]string{"A\n\"x\n": "LF", "A\r\n1\r\n": "LF", "A\n1\n": "CRLF", "A\n1\n\"y": "LF"} {
		if _, ok := Validate(strings.NewReader(in), ',', le).(*FileError); !ok {
			t.Errorf("%q/%s accepted", in, le)
		}
	}
}

func parse(t *testing.T, in string, delim rune, le string) ([]string, []Row, error) {
	t.Helper()
	return ReadAll(strings.NewReader(in), delim, le)
}

func TestDelimiter(t *testing.T) {
	want := map[string]rune{"COMMA": ',', "TAB": '\t', "PIPE": '|', "SEMICOLON": ';', "CARET": '^', "BACKQUOTE": '`'}
	for n, r := range want {
		if got, err := Delimiter(n); err != nil || got != r {
			t.Errorf("%s: %q %v", n, got, err)
		}
	}
	if _, err := Delimiter("COLON"); err == nil {
		t.Error("COLON accepted")
	}
}

func TestReaderDialects(t *testing.T) {
	rows := [][]string{{"Name", "Description"}, {"a", "b"}, {"c", ""}, {"d", "e f"}}
	for _, d := range []string{"COMMA", "TAB", "PIPE", "SEMICOLON", "CARET", "BACKQUOTE"} {
		for _, le := range []string{"LF", "CRLF"} {
			delim, _ := Delimiter(d)
			var buf bytes.Buffer
			w := NewWriter(&buf, delim, le)
			for _, r := range rows {
				if err := w.Write(r); err != nil {
					t.Fatal(err)
				}
			}
			header, got, err := parse(t, buf.String(), delim, le)
			if err != nil || !reflect.DeepEqual(header, rows[0]) || len(got) != 3 {
				t.Fatalf("%s/%s: %v %v %v", d, le, header, got, err)
			}
			for i, r := range got {
				if r.Err != nil || !reflect.DeepEqual(r.Cells, rows[i+1]) {
					t.Fatalf("%s/%s row %d: %+v", d, le, i, r)
				}
			}
		}
	}
}

var readerFixtures = map[string]struct{ in, le string }{
	"quoted":  {"A,B,C\n\"x,y\",\"line1\nline2\",\"say \"\"hi\"\"\"\n\"café 日本\",plain,\n", "LF"},
	"crlf":    {"A,B\r\n\"a\r\nb\",c\r\nd,e\r\n", "CRLF"},
	"nofinal": {"A,B\nx,y", "LF"},
	"blank":   {"A,B\n\nx,y\n\n\nz,w\n", "LF"},
	"one":     {"A\n\"\"\nx\n", "LF"},
}

func TestReaderQuoted(t *testing.T) {
	r := NewReader(strings.NewReader(readerFixtures["quoted"].in), ',', "LF")
	if h, err := r.Header(); err != nil || !reflect.DeepEqual(h, []string{"A", "B", "C"}) {
		t.Fatal(h, err)
	}
	cells, raw, err := r.Next()
	want := []string{"x,y", "line1\nline2", `say "hi"`}
	if err != nil || !reflect.DeepEqual(cells, want) {
		t.Fatalf("%q %v", cells, err)
	}
	if string(raw) != "\"x,y\",\"line1\nline2\",\"say \"\"hi\"\"\"" {
		t.Fatalf("raw %q", raw)
	}
	cells, raw, err = r.Next()
	if err != nil || !reflect.DeepEqual(cells, []string{"café 日本", "plain", ""}) || string(raw) != "\"café 日本\",plain," {
		t.Fatalf("%q %q %v", cells, raw, err)
	}
	if _, _, err = r.Next(); err != io.EOF {
		t.Fatal(err)
	}
	// CRLF inside quotes is content, not a line ending.
	r = NewReader(strings.NewReader(readerFixtures["crlf"].in), ',', "CRLF")
	r.Header()
	cells, raw, err = r.Next()
	if err != nil || cells[0] != "a\r\nb" || string(raw) != "\"a\r\nb\",c" {
		t.Fatalf("%q %q %v", cells, raw, err)
	}
}

func TestReaderFixturesRaw(t *testing.T) {
	// The header and every row's raw bytes, joined, rebuild the input
	// (blank lines aside).
	for name, f := range readerFixtures {
		r := NewReader(strings.NewReader(f.in), ',', f.le)
		if _, err := r.Header(); err != nil {
			t.Fatal(name, err)
		}
		n := 0
		for {
			_, raw, err := r.Next()
			if err == io.EOF {
				break
			}
			if err != nil || !strings.Contains(f.in, string(raw)) {
				t.Fatalf("%s: %q %v", name, raw, err)
			}
			n++
		}
		if n == 0 {
			t.Fatalf("%s: no rows", name)
		}
	}
}

func TestReaderFaults(t *testing.T) {
	inputs := map[string]struct {
		in, le string
		delim  rune
	}{
		"short-row":                    {"Name,Description\nonly\n", "LF", ','},
		"long-row":                     {"Name,Description\na,b,c\n", "LF", ','},
		"unclosed-quote":               {"Name,Description\n\"P32 Obs M8,x\nP32 Obs M8b,y\n", "LF", ','},
		"wrong-line-ending-crlf-in-lf": {"Name,Description\r\nx,y\r\n", "LF", ','},
		"wrong-line-ending-lf-in-crlf": {"Name,Description\nx,y\n", "CRLF", ','},
	}
	all := malformed(t)
	for name, in := range inputs {
		t.Run(name, func(t *testing.T) {
			o, ok := all[name]
			if !ok {
				t.Fatalf("malformed.json has no %q", name)
			}
			header, rows, err := parse(t, in.in, in.delim, in.le)
			switch o.Stage {
			case "job":
				fe, ok := err.(*FileError)
				if !ok || fe.Message != o.ErrorMessage {
					t.Fatalf("got %v (%T), want FileError %q", err, err, o.ErrorMessage)
				}
				if header != nil || rows != nil {
					t.Fatal("a file fault must leave no rows")
				}
			case "row":
				if err != nil || len(rows) != 1 || rows[0].Err == nil {
					t.Fatalf("got %v %+v", err, rows)
				}
				want := strings.Split(strings.Split(o.Failed.Body, "\n")[1], `","`)[1]
				if got := rows[0].Err.Text(); got != want {
					t.Fatalf("sf__Error %q, want %q", got, want)
				}
			}
		})
	}
}

func TestReaderFixtureCases(t *testing.T) {
	all := malformed(t)
	for _, name := range []string{"unclosed-quote", "bom", "delimiter-mismatch", "unknown-header", "duplicate-header"} {
		o := all[name]
		if o.Unprocessed.Status != 200 {
			t.Fatalf("%s: unprocessed status %d", name, o.Unprocessed.Status)
		}
		body := strings.ReplaceAll(o.Unprocessed.Body, "\nn\n", "\n") // stray line not reproduced (D32-18)
		_, _, err := parse(t, body, ',', "LF")
		if name == "unclosed-quote" {
			if fe, ok := err.(*FileError); !ok || fe.Message != o.ErrorMessage {
				t.Fatalf("%s: %v", name, err)
			}
			continue
		}
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	// D32-18: the BOM stays in the first header.
	h, _, _ := parse(t, all["bom"].Unprocessed.Body[:strings.Index(all["bom"].Unprocessed.Body, "\n")+1], ',', "LF")
	if h[0] != "\ufeffName" || !strings.HasSuffix(all["bom"].ErrorMessage, "\ufeffName") {
		t.Fatalf("header %q", h)
	}
	// Cases that succeed.
	for _, name := range []string{"header-only", "empty-body", "no-trailing-newline", "blank-line"} {
		if all[name].Stage != "none" {
			t.Fatalf("%s stage %s", name, all[name].Stage)
		}
	}
	if h, rows, err := parse(t, "Name\n", ',', "LF"); err != nil || len(h) != 1 || len(rows) != 0 {
		t.Fatal(h, rows, err)
	}
	if h, rows, err := parse(t, "", ',', "LF"); err != nil || h != nil || rows != nil {
		t.Fatal(h, rows, err)
	}
	_, rows, err := parse(t, readerFixtures["blank"].in, ',', "LF")
	if err != nil || len(rows) != 2 {
		t.Fatal(rows, err)
	}
	_, rows, _ = parse(t, readerFixtures["nofinal"].in, ',', "LF")
	if len(rows) != 1 || rows[0].Cells[1] != "y" {
		t.Fatal(rows)
	}
}

func TestWrongLineEnding(t *testing.T) {
	all := malformed(t)
	for name, in := range map[string]struct{ in, le string }{
		"wrong-line-ending-crlf-in-lf": {"A,B\r\n1,2\r\n", "LF"},
		"wrong-line-ending-lf-in-crlf": {"A,B\n1,2\n", "CRLF"},
	} {
		r := NewReader(strings.NewReader(in.in), ',', in.le)
		_, err := r.Header()
		var fe *FileError
		if !errors.As(err, &fe) || fe.Message != all[name].ErrorMessage {
			t.Fatalf("%s: %v", name, err)
		}
		if _, _, err2 := r.Next(); err2 != err {
			t.Fatalf("%s: error not sticky: %v", name, err2)
		}
	}
	if _, _, err := parse(t, "A\r\n1\r\n", ',', "CRLF"); err != nil {
		t.Fatal(err)
	}
}

func TestCSVWriterRoundTrip(t *testing.T) {
	for name, f := range readerFixtures {
		for _, d := range []rune{',', '\t', '|'} {
			in := f.in
			if d != ',' {
				// Re-encode the fixture in this delimiter through the reader.
				var b bytes.Buffer
				h, rows, err := parse(t, in, ',', f.le)
				if err != nil {
					t.Fatal(err)
				}
				w := NewWriter(&b, d, f.le)
				w.Write(h)
				for _, r := range rows {
					w.Write(r.Cells)
				}
				in = b.String()
			}
			h, rows, err := parse(t, in, d, f.le)
			if err != nil {
				t.Fatal(name, err)
			}
			var b bytes.Buffer
			w := NewWriter(&b, d, f.le)
			w.Write(h)
			for _, r := range rows {
				w.Write(r.Cells)
			}
			h2, rows2, err := parse(t, b.String(), d, f.le)
			if err != nil || !reflect.DeepEqual(h, h2) || len(rows) != len(rows2) {
				t.Fatalf("%s %q: %v %v", name, d, err, b.String())
			}
			for i := range rows {
				if !reflect.DeepEqual(rows[i].Cells, rows2[i].Cells) {
					t.Fatalf("%s %q row %d: %q vs %q", name, d, i, rows[i].Cells, rows2[i].Cells)
				}
			}
		}
	}
}

// resultFile rebuilds a results-*.csv fixture with the writer.
func TestWriterResultFiles(t *testing.T) {
	var b bytes.Buffer
	w := NewWriter(&b, ',', "LF")
	w.WriteResultHeader([]string{"sf__Id", "sf__Created"}, []string{"Name", "Description"})
	w.WriteRaw([]string{"0015g00000Ab079EAA", "true"}, []byte(`"P32 Obs C1","x"`))
	w.WriteQuoted([]string{"0015g00000Ab080EAA", "true", "P32 Obs C3", "y"})
	if want := string(readFixture(t, "results-success.csv")); b.String() != want {
		t.Fatalf("got %q want %q", b.String(), want)
	}
	b.Reset()
	w.WriteResultHeader([]string{"sf__Id", "sf__Error"}, []string{"Name", "Description"})
	e := &RowError{Code: "REQUIRED_FIELD_MISSING", Message: "Required fields are missing: [Name]", Fields: []string{"Name"}}
	w.WriteQuoted([]string{"", e.Text(), "", "missing name"})
	if want := string(readFixture(t, "results-failed.csv")); b.String() != want {
		t.Fatalf("got %q want %q", b.String(), want)
	}
	// Job delimiter and line ending (D32-11).
	b.Reset()
	w = NewWriter(&b, '|', "CRLF")
	w.WriteResultHeader([]string{"sf__Id", "sf__Created"}, []string{"Name", "Description"})
	w.WriteQuoted([]string{"0015g00000Ab104EAA", "true", "P32 Obs M10b", "x"})
	if want := "\"sf__Id\"|\"sf__Created\"|Name|Description\r\n\"0015g00000Ab104EAA\"|\"true\"|\"P32 Obs M10b\"|\"x\"\r\n"; b.String() != want {
		t.Fatalf("got %q", b.String())
	}
	// Unprocessed rows are the original bytes.
	b.Reset()
	w = NewWriter(&b, ',', "LF")
	w.WriteRaw(nil, []byte("Name,Bogus__c"))
	w.WriteRaw(nil, []byte("P32 Obs M1,x"))
	if want := string(readFixture(t, "results-unprocessed.csv")); b.String() != want {
		t.Fatalf("got %q want %q", b.String(), want)
	}
}

func TestResultsValuesQuotedCells(t *testing.T) {
	// results-values.csv holds a multi-line cell with quotes; reading it back
	// gives the cells the writer must have been given.
	in := string(readFixture(t, "results-values.csv"))
	h, rows, err := parse(t, in, ',', "LF")
	if err != nil || len(h) != 9 || len(rows) != 4 || rows[0].Err != nil {
		t.Fatal(len(h), len(rows), err)
	}
	if rows[0].Cells[3] != "multi\nline, \"quoted\"" {
		t.Fatalf("%q", rows[0].Cells[3])
	}
	var b bytes.Buffer
	w := NewWriter(&b, ',', "LF")
	w.WriteResultHeader([]string{"sf__Id", "sf__Created"}, h[2:])
	for _, r := range rows {
		w.WriteQuoted(r.Cells)
	}
	if b.String() != in {
		t.Fatalf("round trip differs:\n%s", b.String())
	}
}
