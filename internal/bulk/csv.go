package bulk

import (
	"bufio"
	"fmt"
	"io"
	"strings"
)

// Delimiter maps a Bulk columnDelimiter name to its character.
func Delimiter(name string) (rune, error) {
	switch name {
	case "COMMA":
		return ',', nil
	case "TAB":
		return '\t', nil
	case "PIPE":
		return '|', nil
	case "SEMICOLON":
		return ';', nil
	case "CARET":
		return '^', nil
	case "BACKQUOTE":
		return '`', nil
	}
	return 0, fmt.Errorf("unknown column delimiter %q", name)
}

// RowError is a fault confined to one row. Text is the sf__Error cell.
type RowError struct {
	Code, Message string
	Fields        []string
}

func (e *RowError) Error() string { return e.Code + ": " + e.Message }

// Text renders the observed sf__Error form: CODE:message:fields --, or
// CODE:message:-- when no field is involved (D32-11).
func (e *RowError) Text() string {
	if len(e.Fields) == 0 {
		return e.Code + ":" + e.Message + ":--"
	}
	return e.Code + ":" + e.Message + ":" + strings.Join(e.Fields, ",") + " --"
}

// FileError is a fault for the rest of the file; the job fails with Message
// as its errorMessage. The texts are those of malformed.json.
type FileError struct{ Message string }

func (e *FileError) Error() string { return e.Message }

const (
	msgUnclosedQuote = "InvalidBatch : Failed to parse CSV. EOF reached before closing an opened quote"
	msgLineEnding    = "ClientInputError : LineEnding is invalid on user data. Current LineEnding setting is "
)

// Reader reads one Bulk upload. It is not built on encoding/csv: that package
// rewrites CRLF inside quoted cells and cannot tell a wrong line ending from
// the right one, and the result files need each row's exact bytes.
type Reader struct {
	br     *bufio.Reader
	delim  byte
	crlf   bool
	header []string
	hdrErr error
	read   bool
	err    error // sticky FileError
}

// NewReader reads r with the job's delimiter and line ending ("LF" or "CRLF").
func NewReader(r io.Reader, delimiter rune, lineEnding string) *Reader {
	return &Reader{br: bufio.NewReaderSize(r, 64<<10), delim: byte(delimiter), crlf: lineEnding == "CRLF"}
}

// Header returns the first row. A leading BOM is not stripped: Salesforce
// keeps it in the first name (D32-18). An empty upload gives io.EOF.
func (r *Reader) Header() ([]string, error) {
	if !r.read {
		r.read = true
		r.header, _, r.hdrErr = r.record()
	}
	return r.header, r.hdrErr
}

// Next returns the next data row and its bytes without the line ending. A
// blank line is skipped. A row whose width differs from the header comes back
// with a *RowError and its cells and bytes. A *FileError ends the file, and
// io.EOF follows the last row.
func (r *Reader) Next() ([]string, []byte, error) {
	if _, err := r.Header(); err != nil {
		return nil, nil, err
	}
	cells, raw, err := r.record()
	if err != nil {
		return nil, nil, err
	}
	if len(cells) != len(r.header) {
		return cells, raw, &RowError{Code: "INVALID_FIELD", Message: fmt.Sprintf(
			"Number of fields in header is different from the row. header = %d row = %d", len(r.header), len(cells))}
	}
	return cells, raw, nil
}

// Row is one parsed upload row; Err is its *RowError, if any.
type Row struct {
	Cells []string
	Raw   []byte
	Err   *RowError
}

// ReadAll parses the whole upload, so that an unclosed quote or a wrong line
// ending anywhere fails the job before any row is attempted (D32-16).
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

func (r *Reader) fail(e *FileError) ([]string, []byte, error) {
	r.err = e
	return nil, nil, e
}

func (r *Reader) lineEndingError() *FileError {
	if r.crlf {
		return &FileError{msgLineEnding + "CRLF"}
	}
	return &FileError{msgLineEnding + "LF"}
}

// record reads one non-blank row.
func (r *Reader) record() ([]string, []byte, error) {
	if r.err != nil {
		return nil, nil, r.err
	}
rows:
	for {
		var cells []string
		var raw, field []byte
		inQuote, quoted := false, false
		endField := func() {
			cells = append(cells, string(field))
			field, quoted = field[:0:0], false
		}
		for {
			c, err := r.br.ReadByte()
			if err == io.EOF {
				if inQuote {
					return r.fail(&FileError{msgUnclosedQuote})
				}
				if len(raw) == 0 {
					return nil, nil, io.EOF
				}
				endField()
				return cells, raw, nil
			}
			if err != nil {
				return nil, nil, err
			}
			raw = append(raw, c)
			switch {
			case inQuote && c == '"':
				if next, _ := r.br.Peek(1); len(next) == 1 && next[0] == '"' {
					r.br.ReadByte()
					raw = append(raw, '"')
					field = append(field, '"')
				} else {
					inQuote = false
				}
			case inQuote:
				field = append(field, c)
			case c == r.delim:
				endField()
			case c == '"' && len(field) == 0 && !quoted:
				inQuote, quoted = true, true
			case c == '\n':
				hadCR := len(raw) >= 2 && raw[len(raw)-2] == '\r'
				if hadCR != r.crlf {
					return r.fail(r.lineEndingError())
				}
				if hadCR {
					raw = raw[:len(raw)-2]
					field = field[:len(field)-1]
				} else {
					raw = raw[:len(raw)-1]
				}
				if len(raw) == 0 {
					continue rows
				}
				endField()
				return cells, raw, nil
			default:
				field = append(field, c)
			}
		}
	}
}
