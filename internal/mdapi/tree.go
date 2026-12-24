package mdapi

import (
	"bytes"
	"encoding/xml"
	"slices"
)

func (n *Node) Marshal() []byte {
	var b bytes.Buffer
	b.WriteString(xml.Header)
	e := xml.NewEncoder(&b)
	e.Indent("", "    ")
	n.encode(e, true)
	e.Flush()
	return b.Bytes()
}

func (n *Node) encode(e *xml.Encoder, root bool) {
	s := xml.StartElement{Name: xml.Name{Local: n.Name}, Attr: slices.Clone(n.Attr)}
	if root {
		s.Attr = append(s.Attr, xml.Attr{Name: xml.Name{Local: "xmlns"}, Value: metadataNS})
	}
	e.EncodeToken(s)
	if n.Text != "" {
		e.EncodeToken(xml.CharData(n.Text))
	}
	for _, c := range n.Children {
		c.encode(e, false)
	}
	e.EncodeToken(s.End())
}

func (n *Node) Child(name string) *Node {
	for _, c := range n.Children {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func (n *Node) Value(name string) string {
	if c := n.Child(name); c != nil {
		return c.Text
	}
	return ""
}

type mergeKey struct {
	name, identity string
	position       int
}

var permissionIdentities = map[string]string{
	"objectPermissions": "object", "fieldPermissions": "field",
	"recordTypeVisibilities": "recordType", "layoutAssignments": "layout",
	"userPermissions": "name", "customPermissions": "name",
	"tabVisibilities": "tab", "tabSettings": "tab", "applicationVisibilities": "application",
	"classAccesses": "apexClass", "pageAccesses": "apexPage",
	"externalCredentialPrincipalAccesses": "externalCredentialPrincipal",
}

func keys(nodes []*Node) []mergeKey {
	out := make([]mergeKey, 0, len(nodes))
	counts := map[mergeKey]int{}
	for _, n := range nodes {
		k := mergeKey{name: n.Name}
		k.identity = n.Value("fullName")
		if n.Name == "layoutSections" {
			k.identity = n.Value("label")
		} else if identity, ok := permissionIdentities[n.Name]; ok {
			k.identity = n.Value(identity)
			if n.Name == "layoutAssignments" && n.Value("recordType") != "" {
				k.identity = n.Value("recordType")
			}
		}
		pos := counts[k]
		counts[k]++
		k.position = pos
		out = append(out, k)
	}
	return out
}

// Merge calls liveOwned for missing children. Paths are relative to the root.
// A keyed element contributes its name followed by its identity value (for
// example, ["fields", "Compat_P35_Txt__c"]); unkeyed elements contribute their name.
func Merge(remainder, live *Node, liveOwned func([]string) bool) *Node {
	return mergeNodes(remainder, live, nil, liveOwned)
}

func mergeNodes(r, l *Node, path []string, owned func([]string) bool) *Node {
	if r == nil {
		return l
	}
	if l == nil {
		return r
	}
	n := *l
	n.Attr = slices.Clone(r.Attr)
	for _, a := range l.Attr {
		i := slices.IndexFunc(n.Attr, func(b xml.Attr) bool { return b.Name == a.Name })
		if i < 0 {
			n.Attr = append(n.Attr, a)
		} else {
			n.Attr[i] = a
		}
	}
	n.Children = nil
	index := map[mergeKey]int{}
	for i, k := range keys(l.Children) {
		index[k] = i
	}
	used := make([]bool, len(l.Children))
	for i, k := range keys(r.Children) {
		c := r.Children[i]
		p := slices.Concat(path, []string{c.Name})
		if k.identity != "" {
			p = append(p, k.identity)
		}
		if j, ok := index[k]; ok {
			n.Children = append(n.Children, mergeNodes(c, l.Children[j], p, owned))
			used[j] = true
		} else if owned == nil || !owned(p) {
			n.Children = append(n.Children, c)
		}
	}
	for i, c := range l.Children {
		if !used[i] {
			n.Children = append(n.Children, c)
		}
	}
	return &n
}
