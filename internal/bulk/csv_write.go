package bulk

import (
	"io"
	"strings"
)

// Writer writes CSV in a job's delimiter and line ending.
type Writer struct {
	w     io.Writer
	delim string
	le    string
}

// NewWriter writes to w with the job's delimiter and line ending ("LF" or "CRLF").
func NewWriter(w io.Writer, delimiter rune, lineEnding string) *Writer {
	le := "\n"
	if lineEnding == "CRLF" {
		le = "\r\n"
	}
	return &Writer{w: w, delim: string(delimiter), le: le}
}

func (w *Writer) quote(s string) string { return `"` + strings.ReplaceAll(s, `"`, `""`) + `"` }

// minimal quotes a cell only when it has to be.
func (w *Writer) minimal(s string, alone bool) string {
	if s == "" && alone || strings.ContainsAny(s, "\"\r\n") || strings.Contains(s, w.delim) {
		return w.quote(s)
	}
	return s
}

func (w *Writer) line(parts []string) error {
	_, err := io.WriteString(w.w, strings.Join(parts, w.delim)+w.le)
	return err
}

func (w *Writer) all(cells []string) []string {
	out := make([]string, len(cells))
	for i, c := range cells {
		out[i] = w.quote(c)
	}
	return out
}

// Write writes one row, quoting only the cells that need it.
func (w *Writer) Write(cells []string) error {
	out := make([]string, len(cells))
	for i, c := range cells {
		out[i] = w.minimal(c, len(cells) == 1)
	}
	return w.line(out)
}

// WriteQuoted writes one row with every cell quoted: query export rows and
// header (D32-26) and result-file data rows (D32-11).
func (w *Writer) WriteQuoted(cells []string) error { return w.line(w.all(cells)) }

// WriteResultHeader writes a result-file header: the sf__ names quoted, then
// the uploaded names unquoted (D32-11).
func (w *Writer) WriteResultHeader(prefix, header []string) error {
	out := w.all(prefix)
	for _, h := range header {
		out = append(out, w.minimal(h, false))
	}
	return w.line(out)
}

// WriteRaw writes the quoted sf__ cells and then the row's original bytes.
func (w *Writer) WriteRaw(prefix []string, raw []byte) error {
	return w.line(append(w.all(prefix), string(raw)))
}
