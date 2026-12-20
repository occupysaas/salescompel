// Package richtext parses authored screen text into the nodes the browser can render.
package richtext

import "strings"

type Node struct {
	Tag      string `json:"tag,omitempty"`
	Text     string `json:"text,omitempty"`
	Href     string `json:"href,omitempty"`
	Children []Node `json:"children,omitempty"`
}

type Segment struct {
	Text    string
	Literal bool
}

type frame struct {
	name string
	node Node
}

// Parse interprets tags only in authored segments. The stack spans merge slots
// so literal text can appear inside formatting without changing its structure.
func Parse(parts []Segment) []Node {
	stack := []frame{{}}
	var pending strings.Builder
	flush := func() {
		if pending.Len() > 0 {
			p := &stack[len(stack)-1].node
			p.Children = append(p.Children, Node{Text: pending.String()})
			pending.Reset()
		}
	}
	pop := func() {
		top := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		p := &stack[len(stack)-1].node
		if top.node.Tag == "" {
			p.Children = append(p.Children, top.node.Children...)
		} else {
			p.Children = append(p.Children, top.node)
		}
	}
	var skip string
	src := tokenize(parts)
	last := 0
	for i := 0; i < len(src); {
		if src[i] != '<' {
			i++
			continue
		}
		tag, size := src[i:].tag()
		if size == 0 {
			i++
			continue
		}
		if skip == "" {
			pending.WriteString(src[last:i].decoded(parts))
		}
		i += size
		last = i
		name := tag.name
		if name == "" {
			continue
		} // comment
		closing := tag.closing
		if skip != "" {
			if closing && name == skip {
				skip = ""
			}
			continue
		}
		if closing {
			for j := len(stack) - 1; j > 0; j-- {
				if stack[j].name == name {
					flush()
					for len(stack) > j {
						pop()
					}
					break
				}
			}
			continue
		}
		if name == "script" || name == "style" {
			skip = name
			continue
		}
		f := frame{name: name}
		switch name {
		case "strong":
			f.node.Tag = "b"
		case "em":
			f.node.Tag = "i"
		case "p", "br", "b", "i", "u", "ul", "ol", "li", "a":
			f.node.Tag = name
		case "img", "hr", "input", "link", "meta", "wbr":
			continue
		}
		if name == "a" {
			f.node.Href = tag.attrs.linkHref(parts)
		}
		flush()
		stack = append(stack, f)
		if name == "br" || tag.selfClosing {
			pop()
		}
	}
	if skip == "" {
		pending.WriteString(src[last:].decoded(parts))
	}
	flush()
	for len(stack) > 1 {
		pop()
	}
	return stack[0].node.Children
}
