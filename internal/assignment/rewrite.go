package assignment

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"strings"
)

// child is one direct child element of an <assignmentRule>, by byte offset:
// the element spans [start,end) and its content [open,close).
type child struct {
	start, open, close, end int
	text                    []byte
}

// ruleSpan is one rule's <fullName> and every <active> it holds: Parse
// refuses a second <active>, but a file stored before Plan 76 never passed
// it, so each one is set (D76-02).
type ruleSpan struct {
	name    *child
	actives []*child
}

type edit struct {
	start, end int
	with       string
}

// RewriteActive returns the file with each <assignmentRule>'s <active> texts
// set to active[fullName] (names match in any case; a name not in the map is
// false). A rule without <active> that is active gets <active>true</active>
// right after its </fullName>, with the indentation of <fullName>. Only those
// bytes change: comments, white space and every other element stay as they
// are. When every state already matches, or the file does not parse,
// RewriteActive returns content itself.
func RewriteActive(content []byte, active map[string]bool) []byte {
	want := make(map[string]bool, len(active))
	for name, on := range active {
		want[strings.ToLower(name)] = want[strings.ToLower(name)] || on
	}
	dec := xml.NewDecoder(bytes.NewReader(content))
	var edits []edit
	var rule *ruleSpan
	var open *child // the <fullName> or <active> being read
	depth := 0
	for {
		before := int(dec.InputOffset())
		tok, err := dec.Token()
		if err != nil {
			if depth == 0 && errors.Is(err, io.EOF) {
				break
			}
			return content
		}
		after := int(dec.InputOffset())
		switch t := tok.(type) {
		case xml.StartElement:
			depth++
			switch {
			case depth == 2 && t.Name.Local == "assignmentRule":
				rule = &ruleSpan{}
			case depth == 3 && rule != nil && t.Name.Local == "fullName" && rule.name == nil:
				rule.name = &child{start: before, open: after}
				open = rule.name
			case depth == 3 && rule != nil && t.Name.Local == "active":
				a := &child{start: before, open: after}
				rule.actives = append(rule.actives, a)
				open = a
			}
		case xml.CharData:
			if open != nil {
				open.text = append(open.text, t...)
			}
		case xml.EndElement:
			if depth == 3 && open != nil {
				open.close, open.end = before, after
				open = nil
			}
			if depth == 2 && rule != nil {
				edits = append(edits, ruleEdits(content, rule, want)...)
				rule = nil
			}
			depth--
		}
	}
	if len(edits) == 0 {
		return content
	}
	var out bytes.Buffer
	last := 0
	for _, e := range edits {
		out.Write(content[last:e.start])
		out.WriteString(e.with)
		last = e.end
	}
	out.Write(content[last:])
	return out.Bytes()
}

// ruleEdits returns the changes one rule needs, in file order.
func ruleEdits(content []byte, r *ruleSpan, want map[string]bool) []edit {
	if r.name == nil {
		return nil
	}
	on := want[strings.ToLower(string(r.name.text))]
	value := "false"
	if on {
		value = "true"
	}
	if len(r.actives) == 0 {
		if !on {
			return nil
		}
		qname := tagName(content[r.name.start:r.name.open])
		prefix := ""
		if i := strings.IndexByte(qname, ':'); i >= 0 {
			prefix = qname[:i+1]
		}
		element := "<" + prefix + "active>true</" + prefix + "active>"
		return []edit{{r.name.end, r.name.end, indent(content, r.name.start) + element}}
	}
	var edits []edit
	for _, a := range r.actives {
		if current, ok := parseBool(string(a.text)); ok && current == on {
			continue
		}
		startTag := content[a.start:a.open]
		if bytes.HasSuffix(startTag, []byte("/>")) {
			qname := tagName(startTag)
			edits = append(edits, edit{a.start, a.end, string(startTag[:len(startTag)-2]) + ">" + value + "</" + qname + ">"})
			continue
		}
		edits = append(edits, edit{a.open, a.close, value})
	}
	return edits
}

// tagName returns the qualified name of a start tag such as <md:active x="1">.
func tagName(tag []byte) string {
	s := strings.TrimPrefix(string(tag), "<")
	if i := strings.IndexAny(s, " \t\r\n/>"); i >= 0 {
		s = s[:i]
	}
	return s
}

// indent returns the white space before offset back to and including the
// last line break, or all of it when there is none.
func indent(content []byte, offset int) string {
	i := offset
	for i > 0 && strings.IndexByte(" \t\r\n", content[i-1]) >= 0 {
		i--
	}
	ws := content[i:offset]
	if j := bytes.LastIndexByte(ws, '\n'); j >= 0 {
		ws = ws[j:]
	}
	return string(ws)
}
