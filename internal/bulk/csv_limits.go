package bulk

import (
	"fmt"
	"io"
)

// Salesforce's documented limits for one row of an upload, in characters
// (D48-19). Salesforce's answer to a larger row was not observed: here it is a
// file fault, so the job fails before any row runs and the reader never holds
// more than one row of this size.
const (
	maxFieldChars  = 131_072
	maxRowChars    = 400_000
	maxRowFields   = 5_000
	maxHeaderChars = 32_000
)

// NewUploadReader is NewReader for an upload about to be processed: a row
// over the limits above is a *FileError. NewReader itself has none, because
// the server's own query results may hold larger rows.
func NewUploadReader(r io.Reader, delimiter rune, lineEnding string) *Reader {
	rd := NewReader(r, delimiter, lineEnding)
	rd.limited = true
	return rd
}

// size counts the characters and bytes of text. Invalid UTF-8 can hold fewer
// characters than bytes without end, so bytes have a limit too: four for each
// character allowed.
type size struct{ chars, bytes int }

func (s *size) add(c byte) {
	s.bytes++
	if c&0xC0 != 0x80 {
		s.chars++
	}
}

// drop takes back the CR of a line ending.
func (s *size) drop() { s.bytes--; s.chars-- }

func (s size) over(chars int) bool { return s.chars > chars || s.bytes > 4*chars }

// rowMeter measures the row being read.
type rowMeter struct{ field, row size }

// tooBig returns the fault of a row that is over a limit, cells being the
// fields before the current one, or nil. It runs for every byte.
func (r *Reader) tooBig(m *rowMeter, cells int) *FileError {
	if !r.limited {
		return nil
	}
	rowChars := maxRowChars
	if r.rows == 0 {
		rowChars = maxHeaderChars
	}
	var fault string
	switch {
	case cells >= maxRowFields:
		fault = fmt.Sprintf("more than %d fields", maxRowFields)
	case m.row.over(rowChars):
		fault = fmt.Sprintf("more than %d characters", rowChars)
	case m.field.over(maxFieldChars):
		fault = fmt.Sprintf("a field with more than %d characters", maxFieldChars)
	default:
		return nil
	}
	if r.rows == 0 {
		return &FileError{"InvalidBatch : The header has " + fault}
	}
	return &FileError{fmt.Sprintf("InvalidBatch : Row %d has %s", r.rows, fault)}
}
