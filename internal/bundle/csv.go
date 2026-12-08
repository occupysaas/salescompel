package bundle

import (
	"bufio"
	"bytes"
	"encoding/csv"
	"errors"
	"io"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Header reads the first part's header and checks it against every other part.
func (o *ObjectFile) Header() ([]string, []Problem) {
	s := csvScan{}
	problems, _ := s.scan(o)
	return s.header, problems
}

// Rows streams records across parts with 1-based numbering. The record slice
// is reused after fn returns. A callback error stops the entire scan.
func (o *ObjectFile) Rows(fn func(n int, rec []string) error) ([]Problem, error) {
	s := csvScan{visit: fn}
	return s.scan(o)
}

type csvScan struct {
	header []string
	n      int
	visit  func(int, []string) error
}

func (s *csvScan) scan(o *ObjectFile) ([]Problem, error) {
	var problems []Problem
	for i, part := range o.Parts {
		p, err := s.part(part, i == 0)
		if p != nil {
			problems = append(problems, *p)
		}
		if err != nil {
			return problems, err
		}
	}
	return problems, nil
}

func (s *csvScan) part(part Entry, first bool) (problem *Problem, callbackErr error) {
	src, err := part.Open()
	if err != nil {
		return csvProblem(part.Path, err, 0), nil
	}
	defer func() {
		if err := src.Close(); err != nil && problem == nil && callbackErr == nil {
			problem = csvProblem(part.Path, err, 0)
		}
	}()

	buf := bufio.NewReader(src)
	start, err := buf.Peek(3)
	if err != nil && err != io.EOF {
		return csvProblem(part.Path, err, 0), nil
	}
	if bytes.Equal(start, []byte("\xef\xbb\xbf")) {
		buf.Discard(3)
	}
	lines := csvLineEndings{line: 1}
	r := csv.NewReader(io.TeeReader(buf, &lines))
	r.FieldsPerRecord = 0
	r.LazyQuotes = false
	r.ReuseRecord = true

	header, err := readCSV(r, &lines)
	switch {
	case err == io.EOF:
		header = []string{}
	case err != nil:
		return csvProblem(part.Path, err, 0), nil
	default:
		line, _ := r.FieldPos(0)
		if line != 1 || !validCSVHeader(header) {
			return csvProblem(part.Path, errCSVHeader, 0), nil
		}
	}
	if first {
		s.header = slices.Clone(header)
	} else if s.header != nil && !slices.EqualFunc(s.header, header, strings.EqualFold) {
		return csvProblem(part.Path, errCSVSplit, 0), nil
	}
	if s.visit == nil || len(header) == 0 {
		return nil, nil
	}
	for {
		rec, err := readCSV(r, &lines)
		if err == io.EOF {
			return nil, nil
		}
		s.n++
		if err != nil {
			return csvProblem(part.Path, err, s.n), nil
		}
		if err := s.visit(s.n, rec); err != nil {
			return nil, err
		}
	}
}

var (
	errCSVEncoding = errors.New("entry contains invalid UTF-8 or a NUL byte")
	errCSVHeader   = errors.New("CSV header contains an empty or duplicate name")
	errCSVSplit    = errors.New("CSV header differs between parts")
)

func csvProblem(path string, err error, row int) *Problem {
	p := &Problem{Path: path}
	var parseErr *csv.ParseError
	switch {
	case errors.Is(err, errSizeLimit):
		p.Code, p.Message = "size-limit", errSizeLimit.Error()
	case err == errCSVSplit:
		p.Code, p.Message = "object-split-mismatch", err.Error()
	case err == errCSVEncoding:
		p.Code, p.Message = "encoding-not-utf8", err.Error()
	case err == errCSVHeader || errors.As(err, &parseErr):
		p.Code, p.Message = "csv-malformed", "entry has a malformed CSV header or record"
	default:
		p.Code, p.Message = "archive-corrupt", "entry could not be read"
	}
	if row > 0 && (p.Code == "csv-malformed" || p.Code == "encoding-not-utf8") {
		p.Rows = []int{row}
	}
	p.Message = path + ": " + p.Message
	return p
}

func validCSVHeader(header []string) bool {
	seen := make(map[string]bool, len(header))
	for _, field := range header {
		// Use the same simple case folding as strings.EqualFold across parts.
		key := strings.Map(func(r rune) rune {
			smallest := r
			for next := unicode.SimpleFold(r); next != r; next = unicode.SimpleFold(next) {
				smallest = min(smallest, next)
			}
			return smallest
		}, field)
		if key == "" || seen[key] {
			return false
		}
		seen[key] = true
	}
	return true
}

// encoding/csv normalizes CRLF even inside quoted fields. Track the physical
// lines where a quoted CRLF occurred, including any buffered read-ahead.
type csvLineEndings struct {
	line   int
	quoted bool
	prev   byte
	crlf   map[int]bool
}

func (l *csvLineEndings) Write(p []byte) (int, error) {
	for _, b := range p {
		switch b {
		case '"':
			l.quoted = !l.quoted // the two quotes in an escape cancel out
		case '\n':
			if l.quoted && l.prev == '\r' {
				if l.crlf == nil {
					l.crlf = make(map[int]bool)
				}
				l.crlf[l.line] = true
			}
			l.line++
		}
		l.prev = b
	}
	return len(p), nil
}

func readCSV(r *csv.Reader, lines *csvLineEndings) ([]string, error) {
	rec, err := r.Read()
	if err != nil {
		return nil, err
	}
	for i, field := range rec {
		if !utf8.ValidString(field) || strings.IndexByte(field, 0) >= 0 {
			return nil, errCSVEncoding
		}
		if len(lines.crlf) == 0 || !strings.Contains(field, "\n") {
			continue
		}
		line, _ := r.FieldPos(i)
		var restored strings.Builder
		for before, after, ok := strings.Cut(field, "\n"); ok; before, after, ok = strings.Cut(field, "\n") {
			restored.WriteString(before)
			if lines.crlf[line] {
				restored.WriteByte('\r')
				delete(lines.crlf, line)
			}
			restored.WriteByte('\n')
			field = after
			line++
		}
		restored.WriteString(field)
		rec[i] = restored.String()
	}
	return rec, nil
}
