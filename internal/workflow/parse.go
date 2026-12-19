package workflow

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"strings"

	"salescompel/internal/assignment"
)

var otherTypes = map[string]string{"alerts": "Alert", "outboundMessages": "OutboundMessage", "knowledgePublishes": "KnowledgePublish", "send": "Send", "flowActions": "FlowAction", "flowAutomation": "FlowAutomation"}

func otherKey(kind, name string) string { return kind + ":" + name }

func Parse(object string, content []byte) (Set, error) {
	var doc struct {
		XMLName xml.Name `xml:"Workflow"`
		Rules   []struct {
			Rule
			Items []struct {
				Field      string `xml:"field"`
				Operation  string `xml:"operation"`
				Value      string `xml:"value"`
				ValueField string `xml:"valueField"`
			} `xml:"criteriaItems"`
		} `xml:"rules"`
		Updates []FieldUpdate `xml:"fieldUpdates"`
		Tasks   []Task        `xml:"tasks"`
		Others  []struct {
			XMLName xml.Name
			Name    string `xml:"fullName"`
		} `xml:",any"`
	}
	if err := decodeDocument(content, &doc); err != nil {
		return Set{}, err
	}
	s := empty(object)
	seen := map[string]bool{}
	add := func(kind, name string) error {
		k := otherKey(kind, strings.ToLower(name))
		if strings.TrimSpace(name) == "" || seen[k] {
			return fmt.Errorf("%s: missing or repeated name %q", kind, name)
		}
		seen[k] = true
		return nil
	}
	for i, u := range doc.Updates {
		if err := add("FieldUpdate", u.Name); err != nil {
			return Set{}, err
		}
		u.Position = i
		s.Updates[u.Name] = u
	}
	for _, t := range doc.Tasks {
		if err := add("Task", t.Name); err != nil {
			return Set{}, err
		}
		s.Tasks[t.Name] = t
	}
	for _, a := range doc.Others {
		kind, ok := otherTypes[a.XMLName.Local]
		if !ok {
			continue
		}
		if err := add(kind, a.Name); err != nil {
			return Set{}, err
		}
		s.Others[otherKey(kind, a.Name)] = Other{kind, a.Name}
	}
	for i, w := range doc.Rules {
		r := w.Rule
		if err := add("Rule", r.Name); err != nil {
			return Set{}, err
		}
		r.Position = i
		r.Object = object
		for _, c := range w.Items {
			r.Criteria = append(r.Criteria, assignment.Criterion{Field: c.Field, Operation: c.Operation, Value: c.Value, ValueField: c.ValueField})
		}
		for _, a := range references(r) {
			if a.Type == "Rule" || !seen[otherKey(a.Type, strings.ToLower(a.Name))] {
				return Set{}, fmt.Errorf("rule %q references missing %s %q", r.Name, a.Type, a.Name)
			}
		}
		s.Rules = append(s.Rules, r)
	}
	return s, nil
}

func references(r Rule) []ActionRef {
	out := append([]ActionRef(nil), r.Actions...)
	for _, t := range r.Timed {
		out = append(out, t.Actions...)
	}
	return out
}

// Decode exactly one XML root. Decoder.Decode alone accepts a second document
// and ignores non-whitespace character data outside the root.
func decodeDocument(content []byte, dst any) error {
	dec := xml.NewDecoder(bytes.NewReader(bytes.TrimPrefix(content, []byte{0xef, 0xbb, 0xbf})))
	found := false
	for {
		tok, err := dec.Token()
		if err == io.EOF && found {
			return nil
		}
		if err != nil {
			return err
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if found {
				return fmt.Errorf("unexpected second XML root %q", t.Name.Local)
			}
			if err = dec.DecodeElement(dst, &t); err != nil {
				return err
			}
			found = true
		case xml.CharData:
			if len(bytes.TrimSpace(t)) != 0 {
				return fmt.Errorf("unexpected text outside Workflow root")
			}
		}
	}
}
