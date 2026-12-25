package graphql

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

type tokenKind int

const (
	tokEOF tokenKind = iota
	tokName
	tokInt
	tokFloat
	tokString
	tokPunct
)

type token struct {
	kind tokenKind
	text string
	pos  Pos
}

// lexer turns a GraphQL document into tokens. Commas, whitespace, comments and
// BOMs are ignored, as the GraphQL specification says.
type lexer struct {
	src  string
	off  int
	line int
	col  int
}

func newLexer(src string) *lexer {
	return &lexer{src: strings.TrimPrefix(src, "\ufeff"), line: 1, col: 1}
}

func (l *lexer) errorf(pos Pos, format string, args ...any) error {
	return &SyntaxError{Pos: pos, Message: fmt.Sprintf(format, args...)}
}

func (l *lexer) peekByte() byte {
	if l.off >= len(l.src) {
		return 0
	}
	return l.src[l.off]
}

func (l *lexer) advance() byte {
	c := l.src[l.off]
	l.off++
	if c == '\n' {
		l.line++
		l.col = 1
	} else if c != '\r' {
		l.col++
	}
	return c
}

func (l *lexer) skipIgnored() {
	for l.off < len(l.src) {
		switch c := l.peekByte(); c {
		case ' ', '\t', '\r', '\n', ',':
			l.advance()
		case '#':
			for l.off < len(l.src) && l.peekByte() != '\n' && l.peekByte() != '\r' {
				l.advance()
			}
		default:
			return
		}
	}
}

func isNameStart(c byte) bool { return c == '_' || c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' }
func isDigit(c byte) bool     { return c >= '0' && c <= '9' }
func isNameByte(c byte) bool  { return isNameStart(c) || isDigit(c) }

func (l *lexer) next() (token, error) {
	l.skipIgnored()
	pos := Pos{Line: l.line, Column: l.col}
	if l.off >= len(l.src) {
		return token{kind: tokEOF, pos: pos}, nil
	}
	c := l.peekByte()
	switch {
	case isNameStart(c):
		start := l.off
		for l.off < len(l.src) && isNameByte(l.peekByte()) {
			l.advance()
		}
		return token{kind: tokName, text: l.src[start:l.off], pos: pos}, nil
	case isDigit(c) || c == '-':
		return l.number(pos)
	case c == '"':
		return l.string(pos)
	case strings.ContainsRune("!$&():=@[]{|}", rune(c)):
		l.advance()
		return token{kind: tokPunct, text: string(c), pos: pos}, nil
	case c == '.':
		if strings.HasPrefix(l.src[l.off:], "...") {
			for range 3 {
				l.advance()
			}
			return token{kind: tokPunct, text: "...", pos: pos}, nil
		}
	}
	return token{}, l.errorf(pos, "unexpected character %q", string(rune(c)))
}

func (l *lexer) number(pos Pos) (token, error) {
	start := l.off
	kind := tokInt
	if l.peekByte() == '-' {
		l.advance()
	}
	if !isDigit(l.peekByte()) {
		return token{}, l.errorf(pos, "invalid number")
	}
	if l.peekByte() == '0' {
		l.advance()
	} else {
		for l.off < len(l.src) && isDigit(l.peekByte()) {
			l.advance()
		}
	}
	if l.peekByte() == '.' {
		kind = tokFloat
		l.advance()
		if !isDigit(l.peekByte()) {
			return token{}, l.errorf(pos, "invalid number")
		}
		for l.off < len(l.src) && isDigit(l.peekByte()) {
			l.advance()
		}
	}
	if c := l.peekByte(); c == 'e' || c == 'E' {
		kind = tokFloat
		l.advance()
		if c := l.peekByte(); c == '+' || c == '-' {
			l.advance()
		}
		if !isDigit(l.peekByte()) {
			return token{}, l.errorf(pos, "invalid number")
		}
		for l.off < len(l.src) && isDigit(l.peekByte()) {
			l.advance()
		}
	}
	if l.off < len(l.src) && (isNameByte(l.peekByte()) || l.peekByte() == '.') {
		return token{}, l.errorf(pos, "invalid number")
	}
	return token{kind: kind, text: l.src[start:l.off], pos: pos}, nil
}

func (l *lexer) string(pos Pos) (token, error) {
	if strings.HasPrefix(l.src[l.off:], `"""`) {
		return l.blockString(pos)
	}
	l.advance() // opening quote
	var b strings.Builder
	for {
		if l.off >= len(l.src) {
			return token{}, l.errorf(pos, "unterminated string")
		}
		c := l.advance()
		switch c {
		case '"':
			return token{kind: tokString, text: b.String(), pos: pos}, nil
		case '\n', '\r':
			return token{}, l.errorf(pos, "unterminated string")
		case '\\':
			if l.off >= len(l.src) {
				return token{}, l.errorf(pos, "unterminated string")
			}
			r, err := l.escape(pos)
			if err != nil {
				return token{}, err
			}
			b.WriteString(r)
		default:
			b.WriteByte(c)
		}
	}
}

// escape reads one escape sequence after the backslash.
func (l *lexer) escape(pos Pos) (string, error) {
	c := l.advance()
	switch c {
	case '"':
		return `"`, nil
	case '\\':
		return `\`, nil
	case '/':
		return "/", nil
	case 'b':
		return "\b", nil
	case 'f':
		return "\f", nil
	case 'n':
		return "\n", nil
	case 'r':
		return "\r", nil
	case 't':
		return "\t", nil
	case 'u':
		r, err := l.hex4(pos)
		if err != nil {
			return "", err
		}
		if r >= 0xD800 && r <= 0xDBFF {
			if !strings.HasPrefix(l.src[l.off:], `\u`) {
				return "", l.errorf(pos, "invalid unicode escape")
			}
			l.advance()
			l.advance()
			low, err := l.hex4(pos)
			if err != nil {
				return "", err
			}
			if low < 0xDC00 || low > 0xDFFF {
				return "", l.errorf(pos, "invalid unicode escape")
			}
			r = (r-0xD800)<<10 | (low - 0xDC00) + 0x10000
		}
		if r >= 0xD800 && r <= 0xDFFF || r > utf8.MaxRune {
			return "", l.errorf(pos, "invalid unicode escape")
		}
		return string(rune(r)), nil
	}
	return "", l.errorf(pos, "invalid escape sequence \\%s", string(c))
}

func (l *lexer) hex4(pos Pos) (rune, error) {
	if l.off+4 > len(l.src) {
		return 0, l.errorf(pos, "invalid unicode escape")
	}
	var r rune
	for range 4 {
		c := l.advance()
		r <<= 4
		switch {
		case c >= '0' && c <= '9':
			r |= rune(c - '0')
		case c >= 'a' && c <= 'f':
			r |= rune(c-'a') + 10
		case c >= 'A' && c <= 'F':
			r |= rune(c-'A') + 10
		default:
			return 0, l.errorf(pos, "invalid unicode escape")
		}
	}
	return r, nil
}

// blockString reads a """ ... """ string with indentation stripped as the
// specification's BlockStringValue does.
func (l *lexer) blockString(pos Pos) (token, error) {
	l.off += 3
	l.col += 3
	start := l.off
	end := -1
	for l.off < len(l.src) {
		if strings.HasPrefix(l.src[l.off:], `"""`) {
			end = l.off
			l.off += 3
			l.col += 3
			break
		}
		if strings.HasPrefix(l.src[l.off:], `\"""`) {
			l.off += 4
			l.col += 4
			continue
		}
		l.advance()
	}
	if end < 0 {
		return token{}, l.errorf(pos, "unterminated block string")
	}
	raw := strings.ReplaceAll(l.src[start:end], `\"""`, `"""`)
	return token{kind: tokString, text: blockStringValue(raw), pos: pos}, nil
}

// blockStringValue applies the specification's common-indent removal.
func blockStringValue(raw string) string {
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	common := -1
	for i, line := range lines {
		if i == 0 {
			continue
		}
		indent := len(line) - len(strings.TrimLeft(line, " \t"))
		if indent < len(line) && (common < 0 || indent < common) {
			common = indent
		}
	}
	if common > 0 {
		for i := 1; i < len(lines); i++ {
			if len(lines[i]) >= common {
				lines[i] = lines[i][common:]
			} else {
				lines[i] = strings.TrimLeft(lines[i], " \t")
			}
		}
	}
	for len(lines) > 0 && strings.TrimSpace(lines[0]) == "" {
		lines = lines[1:]
	}
	for len(lines) > 0 && strings.TrimSpace(lines[len(lines)-1]) == "" {
		lines = lines[:len(lines)-1]
	}
	return strings.Join(lines, "\n")
}
