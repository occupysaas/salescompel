package workflow

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"

	"salescompel/internal/mdapi"
)

// Elements retains the wire representation of each immediate child. Copy
// inherited namespace declarations so each fragment can be moved independently.
func Elements(raw []byte, visit func(tag, name, source string) error) error {
	raw = bytes.TrimPrefix(raw, []byte{0xef, 0xbb, 0xbf})
	dec := xml.NewDecoder(bytes.NewReader(raw))
	depth := 0
	var inherited []xml.Attr
	for {
		start := dec.InputOffset()
		tok, err := dec.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
		switch el := tok.(type) {
		case xml.StartElement:
			if depth == 0 {
				if el.Name.Local != "Workflow" {
					return fmt.Errorf("expected Workflow")
				}
				depth++
				for _, a := range el.Attr {
					if a.Name.Space == "xmlns" || a.Name == (xml.Name{Local: "xmlns"}) {
						inherited = append(inherited, a)
					}
				}
				continue
			}
			end := dec.InputOffset()
			var item struct {
				Name string `xml:"fullName"`
			}
			if err := dec.DecodeElement(&item, &el); err != nil {
				return err
			}
			source := string(raw[start:dec.InputOffset()])
			source = inheritNamespaces(source, int(end-start), inherited, el.Attr)
			if err := visit(el.Name.Local, item.Name, source); err != nil {
				return err
			}
		case xml.EndElement:
			depth--
		}
	}
}

func inheritNamespaces(source string, openingEnd int, inherited, own []xml.Attr) string {
	var attrs bytes.Buffer
	for _, a := range inherited {
		// Generated Workflow documents already declare the Metadata API
		// namespace. Its children can keep their original opening tag.
		if a.Name == (xml.Name{Local: "xmlns"}) && a.Value == "http://soap.sforce.com/2006/04/metadata" {
			continue
		}
		if slices.ContainsFunc(own, func(local xml.Attr) bool { return local.Name == a.Name }) {
			continue
		}
		attrs.WriteByte(' ')
		if a.Name.Space == "xmlns" {
			attrs.WriteString("xmlns:")
		}
		attrs.WriteString(a.Name.Local)
		attrs.WriteString("=\"")
		xml.EscapeText(&attrs, []byte(a.Value))
		attrs.WriteByte('"')
	}
	if attrs.Len() == 0 {
		return source
	}
	at := openingEnd - 1
	if source[at-1] == '/' {
		at--
	}
	return source[:at] + attrs.String() + source[at:]
}

// RenderElement validates exactly one stored element and changes only the
// direct active value, preserving the remaining bytes (including comments).
func RenderElement(source, tag string, active *bool) (string, error) {
	root, err := mdapi.ParseTree(tag, []byte(source))
	if err != nil {
		return "", err
	}
	if root.Name != tag || root.Value("fullName") == "" {
		return "", fmt.Errorf("expected named workflow element %s", tag)
	}
	dec := xml.NewDecoder(strings.NewReader(source))
	var out strings.Builder
	var last int64
	depth := 0
	seenActive := false
	for {
		before := dec.InputOffset()
		tok, err := dec.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", err
		}
		switch el := tok.(type) {
		case xml.StartElement:
			if depth == 0 && before != 0 {
				return "", fmt.Errorf("unexpected content before %s", tag)
			}
			if active != nil && depth == 1 && el.Name.Local == "active" {
				seenActive = true
				openingEnd := dec.InputOffset()
				var value bool
				if err := dec.DecodeElement(&value, &el); err != nil {
					return "", err
				}
				if value != *active {
					end := dec.InputOffset()
					out.WriteString(source[last:before])
					replacement, err := activeElement(source[before:end], int(openingEnd-before), *active)
					if err != nil {
						return "", err
					}
					out.WriteString(replacement)
					last = end
				}
				continue
			}
			depth++
		case xml.EndElement:
			depth--
			if depth == 0 {
				if dec.InputOffset() != int64(len(source)) {
					return "", fmt.Errorf("unexpected content after %s", tag)
				}
				if active != nil && !seenActive {
					out.WriteString(source[last:before])
					fmt.Fprintf(&out, "<active>%t</active>", *active)
					last = before
				}
			}
		}
	}
	out.WriteString(source[last:])
	return out.String(), nil
}

// activeElement receives an already delimited boolean element. Replace its
// character data and retain its qualified name, attributes and comments.
func activeElement(element string, openingEnd int, active bool) (string, error) {
	value := strconv.FormatBool(active)
	if openingEnd == len(element) {
		opening := element[:openingEnd-2]
		name := strings.Fields(opening[1:])[0]
		return opening + ">" + value + "</" + name + ">", nil
	}
	dec := xml.NewDecoder(strings.NewReader(element))
	var out strings.Builder
	written := false
	for {
		start := dec.InputOffset()
		tok, err := dec.Token()
		if err == io.EOF {
			return out.String(), nil
		}
		if err != nil {
			return "", err
		}
		switch tok.(type) {
		case xml.CharData:
			if !written {
				out.WriteString(value)
				written = true
			}
		case xml.EndElement:
			if !written {
				out.WriteString(value)
				written = true
			}
			out.WriteString(element[start:dec.InputOffset()])
		default:
			out.WriteString(element[start:dec.InputOffset()])
		}
	}
}
