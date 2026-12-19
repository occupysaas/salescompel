package richtext

import (
	"html"
	"net/url"
	"strings"
)

// Nonnegative tokens are author bytes. Each negative token addresses an
// entire literal segment, including an empty one. Only author bytes can
// match tag syntax, and entity decoding stops at each segment reference.
type tokens []int

func tokenize(parts []Segment) tokens {
	var src tokens
	for i, part := range parts {
		if part.Literal {
			src = append(src, -1-i)
			continue
		}
		for j := 0; j < len(part.Text); j++ {
			src = append(src, int(part.Text[j]))
		}
	}
	return src
}

func (s tokens) decoded(parts []Segment) string {
	var out strings.Builder
	var author strings.Builder
	for _, c := range s {
		if c >= 0 {
			author.WriteByte(byte(c))
		} else {
			out.WriteString(html.UnescapeString(author.String()))
			author.Reset()
			out.WriteString(parts[-1-c].Text)
		}
	}
	out.WriteString(html.UnescapeString(author.String()))
	return out.String()
}

// An attribute or tag name is recognized only when wholly authored.
func (s tokens) name() string {
	var name strings.Builder
	for _, c := range s {
		if c < 0 {
			return ""
		}
		name.WriteByte(byte(c))
	}
	return strings.ToLower(name.String())
}

func (s tokens) prefix(text string) bool {
	if len(s) < len(text) {
		return false
	}
	for i := range len(text) {
		if s[i] != int(text[i]) {
			return false
		}
	}
	return true
}

func space(c int) bool  { return c == ' ' || c == '\t' || c == '\r' || c == '\n' || c == '\f' }
func letter(c int) bool { return c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' }

type markup struct {
	name                 string
	closing, selfClosing bool
	attrs                tokens
}

// tag consumes an authored tag or comment. Inside quoted attributes only
// the same authored quote ends the value. Slots never need inspecting.
func (s tokens) tag() (markup, int) {
	var m markup
	if s.prefix("<!--") {
		for i := 4; i < len(s); i++ {
			if s[i:].prefix("-->") {
				return m, i + 3
			}
		}
		return m, len(s)
	}
	i := 1
	if s[i:].prefix("/") {
		m.closing = true
		i++
	}
	if i == len(s) || !letter(s[i]) {
		return m, 0
	}
	start := i
	for i < len(s) && (letter(s[i]) || s[i] >= '0' && s[i] <= '9' || s[i] == ':' || s[i] == '-') {
		i++
	}
	m.name = s[start:i].name()
	if i < len(s) && !space(s[i]) && s[i] != '>' && !s[i:].prefix("/>") {
		return m, 0
	}
	start = i
	var quote int
	for ; i < len(s); i++ {
		c := s[i]
		if quote != 0 {
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			quote = c
		case '<':
			return m, 0
		case '>':
			m.selfClosing = i > start && s[i-1] == '/'
			m.attrs = s[start:i]
			return m, i + 1
		}
	}
	return m, 0
}

func (s tokens) skipSpace() tokens {
	for len(s) > 0 && space(s[0]) {
		s = s[1:]
	}
	return s
}

func (s tokens) attributeValue() (tokens, tokens) {
	s = s.skipSpace()
	if len(s) == 0 || s[0] != '=' {
		return nil, s
	}
	s = s[1:].skipSpace()
	if len(s) == 0 {
		return nil, s
	}
	if quote := s[0]; quote == '"' || quote == '\'' {
		for i := 1; i < len(s); i++ {
			if s[i] == quote {
				return s[1:i], s[i+1:]
			}
		}
		return s[1:], nil
	}
	i := 0
	for i < len(s) && !space(s[i]) {
		i++
	}
	return s[:i], s[i:]
}

func (s tokens) linkHref(parts []Segment) string {
	for len(s) > 0 {
		i := 0
		for i < len(s) && !space(s[i]) && s[i] != '=' && s[i] != '/' {
			i++
		}
		if i == 0 {
			s = s[1:]
			continue
		}
		attr := s[:i]
		var v tokens
		v, s = s[i:].attributeValue()
		if len(attr) == 4 && attr.name() == "href" {
			href := strings.TrimSpace(v.decoded(parts))
			u, err := url.Parse(href)
			if err == nil && (u.Scheme == "http" || u.Scheme == "https" || u.Scheme == "mailto") {
				return href
			}
			break
		}
	}
	return ""
}
