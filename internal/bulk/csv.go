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
	additional    string
}

func (e *RowError) Error() string { return e.Code + ": " + e.Message }

// Text renders the observed sf__Error form: CODE:message:fields --, or
// CODE:message:-- when no field is involved (D32-11).
func (e *RowError) Text() string {
	if len(e.Fields) == 0 {
		return e.Code + ":" + e.Message + ":--" + e.additional
	}
	return e.Code + ":" + e.Message + ":" + strings.Join(e.Fields, ",") + " --" + e.additional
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

	limited bool // see NewUploadReader
	rows    int  // rows read so far, the header included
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

// Validate reads the whole upload and keeps nothing, so memory is bounded by
// the largest single row. It returns the *FileError for an unclosed quote or a
// wrong line ending anywhere in the file (D32-16, D32-17), which fails the job
// before any row runs. Workers run Validate first and then stream the upload
// again with NewReader. Row faults and an empty upload are not errors here.
func Validate(r io.Reader, delimiter rune, lineEnding string) error {
	rd := NewReader(r, delimiter, lineEnding)
	if _, err := rd.Header(); err != nil {
		if err == io.EOF {
			return nil
		}
		return err
	}
	for {
		_, _, err := rd.Next()
		if err == io.EOF {
			return nil
		}
		if _, ok := err.(*RowError); ok {
			continue
		}
		if err != nil {
			return err
		}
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
		var m rowMeter
		var cells []string
		var raw, field []byte
		inQuote, quoted := false, false
		endField := func() {
			cells = append(cells, string(field))
			field, quoted = field[:0:0], false
			m.field = size{}
		}
		add := func(c byte) {
			field = append(field, c)
			m.field.add(c)
			m.row.add(c)
		}
		done := func() ([]string, []byte, error) {
			r.rows++
			return cells, raw, nil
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
				if e := r.tooBig(&m, len(cells)); e != nil {
					return r.fail(e)
				}
				endField()
				return done()
			}
			if err != nil {
				return nil, nil, err
			}
			// The last byte of a line may be the CR of its ending, so a row is
			// judged when the byte after it arrives, without that CR.
			if c != '\n' || inQuote {
				if e := r.tooBig(&m, len(cells)); e != nil {
					return r.fail(e)
				}
			}
			raw = append(raw, c)
			switch {
			case inQuote && c == '"':
				if next, _ := r.br.Peek(1); len(next) == 1 && next[0] == '"' {
					r.br.ReadByte()
					raw = append(raw, '"')
					add('"')
				} else {
					inQuote = false
				}
			case inQuote:
				add(c)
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
					m.field.drop()
					m.row.drop()
				} else {
					raw = raw[:len(raw)-1]
				}
				if len(raw) == 0 {
					continue rows
				}
				if e := r.tooBig(&m, len(cells)); e != nil {
					return r.fail(e)
				}
				endField()
				return done()
			default:
				add(c)
			}
		}
	}
}
