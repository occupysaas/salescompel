package mdapi

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"strings"
)

const maxMetadataElements = 200_000
const tooManyElements = "too many XML elements"
const metadataNS = "http://soap.sforce.com/2006/04/metadata"

type ParseError struct {
	Line, Column int
	Msg          string
}

func (e *ParseError) Error() string {
	return fmt.Sprintf("line %d, column %d: %s", e.Line, e.Column, e.Msg)
}

type Node struct {
	Name      string
	Attr      []xml.Attr
	Text      string
	Children  []*Node
	Line, Col int
}

func ParseTree(path string, data []byte) (*Node, error) {
	remaining := maxMetadataElements
	return parseXML(data, 5<<20, &remaining, nil)
}

type frame struct {
	node *Node
	text strings.Builder
}

func parseXML(data []byte, maxBytes int64, remaining *int, check func(depth int, name xml.Name) error) (*Node, error) {
	if int64(len(data)) > maxBytes {
		return nil, &ParseError{1, 1, "XML exceeds size limit"}
	}
	d := xml.NewDecoder(bytes.NewReader(data))
	d.Strict = true
	d.CharsetReader = func(label string, r io.Reader) (io.Reader, error) {
		if strings.EqualFold(label, "UTF-8") {
			return r, nil
		}
		return nil, fmt.Errorf("unsupported charset %s", label)
	}
	var stack []*frame
	var root *Node
	bad := func(msg string) (*Node, error) { l, c := d.InputPos(); return nil, &ParseError{l, c, msg} }
	for {
		tok, e := d.Token()
		if e == io.EOF {
			break
		}
		if e != nil {
			return bad(e.Error())
		}
		depth := len(stack)
		switch v := tok.(type) {
		case xml.Directive:
			return bad("XML directives are unsupported")
		case xml.StartElement:
			if *remaining == 0 {
				return bad(tooManyElements)
			}
			*remaining--
			if depth >= 64 {
				return bad("XML exceeds nesting limit")
			}
			if check != nil {
				if e := check(depth, v.Name); e != nil {
					return bad(e.Error())
				}
			}
			n := &Node{Name: v.Name.Local}
			for _, a := range v.Attr {
				if a.Name.Space != "xmlns" && a.Name != (xml.Name{Local: "xmlns"}) {
					n.Attr = append(n.Attr, a)
				}
			}
			if depth == 0 {
				if root != nil {
					return bad("multiple root elements")
				}
				root = n
			} else {
				p := stack[depth-1].node
				p.Children = append(p.Children, n)
			}
			stack = append(stack, &frame{node: n})
		case xml.CharData:
			if depth > 0 {
				stack[depth-1].text.Write(v)
			} else if len(bytes.TrimSpace(v)) != 0 {
				return bad("text outside root element")
			}
		case xml.EndElement:
			f := stack[depth-1]
			f.node.Text = f.text.String()
			if len(f.node.Children) > 0 && strings.TrimSpace(f.node.Text) == "" {
				f.node.Text = ""
			}
			f.node.Line, f.node.Col = d.InputPos()
			stack = stack[:depth-1]
		}
	}
	if root == nil {
		return bad("missing root element")
	}
	return root, nil
}
