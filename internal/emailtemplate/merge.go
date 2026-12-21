package emailtemplate

import (
	"html"
	"strings"
)

// Token is one Classic merge field, {!Object.Field} or {!Object.Field, default}.
// Start and End are the byte offsets of the whole field in the scanned text,
// End exclusive. Object and Field keep the case they were written in; matching
// them to the catalog is the caller's job. A name with more than one dot has
// the Field "" (only one relationship hop is merged); a name without a dot has
// the whole name as Object and the Field "".
type Token struct {
	Object, Field, Default string

	Start, End int
}

// Tokens returns the merge fields of s in order. A field starts at "{!" and
// ends at the next "}"; an opening without a closing brace is left as text,
// and so is everything after it. Lightning {{{…}}} text holds no "{!" and so
// gives no token.
func Tokens(s string) []Token {
	var out []Token
	for i := 0; i < len(s); {
		j := strings.Index(s[i:], "{!")
		if j < 0 {
			break
		}
		start := i + j
		k := strings.IndexByte(s[start+2:], '}')
		if k < 0 {
			break
		}
		end := start + 2 + k + 1
		out = append(out, token(s[start+2:end-1], start, end))
		i = end
	}
	return out
}

// token splits the text between "{!" and "}": the first comma starts the
// default, and the first dot of the name splits object and field.
func token(inner string, start, end int) Token {
	name, def, _ := strings.Cut(inner, ",")
	obj, field, _ := strings.Cut(strings.TrimSpace(name), ".")
	field = strings.TrimSpace(field)
	if strings.Contains(field, ".") {
		field = ""
	}
	return Token{Object: strings.TrimSpace(obj), Field: field, Default: strings.TrimSpace(def), Start: start, End: end}
}

// Merge replaces each merge field of s with escape(value(t)), or with
// escape(t.Default) when the value is "". It makes one pass over the fields
// of s itself: text that a value brings in is never scanned, so a value that
// holds "{!User.Email}" comes out as written. A nil escape leaves values as
// they are; a nil value gives every field its default.
func Merge(s string, value func(Token) string, escape func(string) string) string {
	return merge(s, value, escape, escape)
}

// MergeHTML merges an HTML part. A value is escaped; a default is already
// HTML, as written in the template, so its entities are decoded before it is
// escaped: "Friends &amp; Family" and "Friends & Family" both come out as
// "Friends &amp; Family", never as raw markup or a doubly escaped entity.
func MergeHTML(s string, value func(Token) string) string {
	return merge(s, value, html.EscapeString, func(d string) string { return html.EscapeString(html.UnescapeString(d)) })
}

func merge(s string, value func(Token) string, escapeValue, escapeDefault func(string) string) string {
	toks := Tokens(s)
	if len(toks) == 0 {
		return s
	}
	var b strings.Builder
	last := 0
	for _, t := range toks {
		b.WriteString(s[last:t.Start])
		v := ""
		if value != nil {
			v = value(t)
		}
		escape := escapeValue
		if v == "" {
			v, escape = t.Default, escapeDefault
		}
		if escape != nil {
			v = escape(v)
		}
		b.WriteString(v)
		last = t.End
	}
	b.WriteString(s[last:])
	return b.String()
}

// subjectBreaks turns a CRLF pair into one space, and a lone CR or LF into one
// space each.
var subjectBreaks = strings.NewReplacer("\r\n", " ", "\r", " ", "\n", " ")

// SubjectSafe makes a value safe for a Subject header: every CR and LF becomes
// a space (a CRLF pair one space), so a merged value can't start a new header.
func SubjectSafe(v string) string {
	return subjectBreaks.Replace(v)
}
