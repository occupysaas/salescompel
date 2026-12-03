package search

import (
	"salescompel/internal/contract"
	"strings"
	"unicode"
	"unicode/utf8"
)

const reserved = `?&|!{}[]()^~*:\"'+-`

// Terms is a validated search expression. Its zero value matches nothing.
type Terms struct{ query string }

func (t Terms) TSQuery() string { return t.query }

// EscapeTerms makes raw input literal before it enters the term parser.
func EscapeTerms(raw string) string {
	var b strings.Builder
	tokenStart := true
	runes := []rune(raw)
	for i, r := range runes {
		if tokenStart {
			end := i
			for end < len(runes) && !unicode.IsSpace(runes[end]) {
				end++
			}
			word := string(runes[i:end])
			if word == "AND" || word == "OR" || word == "NOT" {
				b.WriteByte('\\')
			}
		}
		if strings.ContainsRune(reserved, r) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
		tokenStart = unicode.IsSpace(r)
	}
	return b.String()
}
func malformedTerms() error { return contract.Invalid("MALFORMED_SEARCH", "Malformed search") }
func shortTerms() error {
	return contract.Invalid("INVALID_SEARCH", "search term must be longer than one character")
}

type termToken struct{ kind, query string }

func quoteLexeme(s string) string {
	s = strings.ReplaceAll(strings.ToLower(s), `\`, `\\`)
	return "'" + strings.ReplaceAll(s, "'", "''") + "'"
}

// ParseTerms parses the text inside SOSL braces. All tsquery operators are
// emitted here; even escaped punctuation in lexemes remains quoted data.
func ParseTerms(text string) (Terms, error) {
	tokens, e := lexTerms([]rune(text))
	if e != nil {
		return Terms{}, e
	}
	if len(tokens) == 0 {
		return Terms{}, shortTerms()
	}
	p := termParser{tokens: tokens}
	q, e := p.or()
	if e != nil {
		return Terms{}, e
	}
	if p.at != len(tokens) {
		return Terms{}, malformedTerms()
	}
	return Terms{query: q}, nil
}
func lexTerms(s []rune) ([]termToken, error) {
	var out []termToken
	for i := 0; i < len(s); {
		if unicode.IsSpace(s[i]) {
			i++
			continue
		}
		if s[i] == '(' || s[i] == ')' {
			out = append(out, termToken{kind: string(s[i])})
			i++
			continue
		}
		phrase := s[i] == '"'
		if phrase {
			i++
		}
		var b strings.Builder
		var wildcards []int
		escaped, closed := false, !phrase
		for i < len(s) {
			r := s[i]
			if r == '\\' {
				i++
				if i == len(s) {
					return nil, malformedTerms()
				}
				b.WriteRune(s[i])
				escaped = true
				i++
				continue
			}
			if phrase && r == '"' {
				i++
				closed = true
				break
			}
			if !phrase && (unicode.IsSpace(r) || r == '(' || r == ')') {
				break
			}
			if strings.ContainsRune(reserved, r) {
				if r == '?' {
					return nil, contract.Invalid("MALFORMED_SEARCH", "single-character wildcards are not supported")
				}
				if r != '*' || phrase {
					return nil, malformedTerms()
				}
				wildcards = append(wildcards, b.Len())
			}
			b.WriteRune(r)
			i++
		}
		if !closed {
			return nil, malformedTerms()
		}
		word := b.String()
		if !phrase && !escaped && (word == "AND" || word == "OR" || word == "NOT") {
			out = append(out, termToken{kind: word})
			continue
		}
		if utf8.RuneCountInString(strings.ReplaceAll(word, "*", "")) < 2 {
			return nil, shortTerms()
		}
		q := ""
		if len(wildcards) > 0 && wildcards[0] == 0 {
			q = "('never' & !'never')"
		} else if phrase {
			words := strings.Fields(word)
			parts := make([]string, len(words))
			for j, w := range words {
				parts[j] = quoteLexeme(w)
			}
			q = "(" + strings.Join(parts, " <-> ") + ")"
		} else {
			prefix := len(wildcards) == 1 && wildcards[0] == len(word)-1
			if len(wildcards) > 0 && !prefix {
				return nil, malformedTerms()
			}
			if prefix {
				word = strings.TrimSuffix(word, "*")
			}
			q = quoteLexeme(word)
			if prefix {
				q += ":*"
			}
		}
		out = append(out, termToken{kind: "term", query: q})
	}
	return out, nil
}

type termParser struct {
	tokens []termToken
	at     int
}

func (p *termParser) kind() string {
	if p.at == len(p.tokens) {
		return ""
	}
	return p.tokens[p.at].kind
}
func (p *termParser) or() (string, error) {
	left, e := p.and()
	if e != nil {
		return "", e
	}
	for p.kind() == "OR" {
		p.at++
		right, e := p.and()
		if e != nil {
			return "", e
		}
		left = "(" + left + " | " + right + ")"
	}
	return left, nil
}
func (p *termParser) and() (string, error) {
	left, e := p.atom()
	if e != nil {
		return "", e
	}
	for p.kind() == "AND" || p.kind() == "term" || p.kind() == "(" {
		not := false
		if p.kind() == "AND" {
			p.at++
			if p.kind() == "NOT" {
				p.at++
				not = true
			}
		}
		right, e := p.atom()
		if e != nil {
			return "", e
		}
		if not {
			right = "!" + right
		}
		left = "(" + left + " & " + right + ")"
	}
	return left, nil
}
func (p *termParser) atom() (string, error) {
	switch p.kind() {
	case "term":
		q := p.tokens[p.at].query
		p.at++
		return q, nil
	case "(":
		p.at++
		q, e := p.or()
		if e != nil {
			return "", e
		}
		if p.kind() != ")" {
			return "", malformedTerms()
		}
		p.at++
		return q, nil
	default:
		return "", malformedTerms()
	}
}
