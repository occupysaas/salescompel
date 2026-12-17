package formula

import (
	"strings"
	"unicode"
	"unicode/utf8"
)

type lexer struct {
	flow bool
	rest string
	pos  Pos
}

func (l *lexer) peek() rune { r, _ := utf8.DecodeRuneInString(l.rest); return r }
func (l *lexer) take() rune {
	r, size := utf8.DecodeRuneInString(l.rest)
	l.rest = l.rest[size:]
	if r == '\n' {
		l.pos.Line++
		l.pos.Col = 1
	} else {
		l.pos.Col++
	}
	return r
}
func digit(r rune) bool     { return r >= '0' && r <= '9' }
func nameStart(r rune) bool { return r >= 'A' && r <= 'Z' || r >= 'a' && r <= 'z' || r == '_' }
func (l *lexer) next() token {
	for {
		for unicode.IsSpace(l.peek()) {
			l.take()
		}
		if !strings.HasPrefix(l.rest, "/*") {
			break
		}
		start := l.pos
		l.take()
		l.take()
		for l.rest != "" && !strings.HasPrefix(l.rest, "*/") {
			l.take()
		}
		if l.rest == "" {
			return token{invalid, " Found '*'", start}
		}
		l.take()
		l.take()
	}
	pos, src := l.pos, l.rest
	if src == "" {
		return token{end, "", pos}
	}
	r := l.take()
	switch {
	case l.flow && r == '{' && l.peek() == '!':
		return l.mergeToken(pos)
	case r == '$':
		return token{globalReference, "$", pos}
	case nameStart(r):
		for nameStart(l.peek()) || digit(l.peek()) {
			l.take()
		}
		return token{identifier, src[:len(src)-len(l.rest)], pos}
	case digit(r) || r == '.' && digit(l.peek()):
		for digit(l.peek()) {
			l.take()
		}
		if r != '.' && l.peek() == '.' {
			l.take()
			for digit(l.peek()) {
				l.take()
			}
		}
		return token{number, src[:len(src)-len(l.rest)], pos}
	case r == '"' || r == '\'':
		return l.stringToken(r, pos)
	case strings.ContainsRune("(),.", r):
		return token{punctuation, string(r), pos}
	}
	for _, op := range []string{"==", "!=", "<>", "<=", ">=", "&&", "||"} {
		if strings.HasPrefix(src, op) {
			l.take()
			return token{operator, op, pos}
		}
	}
	if strings.ContainsRune("+-*/^&=!<>", r) {
		return token{operator, string(r), pos}
	}
	return token{invalid, "Unexpected character", pos}
}
func (l *lexer) stringToken(quote rune, pos Pos) token {
	var value strings.Builder
	for l.rest != "" {
		at := l.pos
		r := l.take()
		if r == quote {
			return token{quoted, value.String(), pos}
		}
		if r == '\\' {
			if l.rest == "" {
				break
			}
			r = l.take()
			switch r {
			case 'n':
				// The formula value retains both characters (text-backslash-n).
				value.WriteByte('\\')
			case '\'', '"', '\\':
			default:
				return token{invalid, "Unknown string escape", at}
			}
		}
		value.WriteRune(r)
	}
	return token{invalid, "", pos}
}
