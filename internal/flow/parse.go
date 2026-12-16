// Package flow stores flow versions, checks whether the runtime can run one,
// and owns the only Activate and Deactivate (Plan 66). It runs no flow.
package flow

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strconv"
	"strings"
)

// Parsed holds the fields of one flow version that SalesCompel reports, read
// once at deploy. An element the file does not carry is "". Each field is the
// first element of its name, with its XPath string value (the text of every
// element inside it), as the flow storage migration reads it. Unlike the
// migration's xmlparse, Parse refuses a declared encoding other than UTF-8
// and entities from a DTD.
type Parsed struct {
	Label, Description, ProcessType, TriggerType, RecordTriggerType, TriggerObject, RunInMode, APIVersion, Status string
	TriggerOrder                                                                                                  *int
	Elements                                                                                                      []Element
}

// Element is one direct child of <Flow> that the runtime would have to run:
// each one that carries a <name>, and <start>.
type Element struct{ Kind, Name string }

// Parse reads a .flow file. Names are matched on their local part, so a file
// with or without the Metadata API namespace parses the same way.
func Parse(content []byte) (Parsed, error) {
	var p Parsed
	dec := xml.NewDecoder(bytes.NewReader(content))
	root, err := firstElement(dec)
	if err != nil {
		return p, err
	}
	if root.Name.Local != "Flow" {
		return p, fmt.Errorf("root element is %s, not Flow", root.Name.Local)
	}
	seen := map[string]bool{}
	for {
		tok, err := dec.Token()
		if err != nil {
			return p, unexpected(err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			text, kids, err := readNode(dec)
			if err != nil {
				return p, err
			}
			p.take(t.Name.Local, text, kids, !seen[t.Name.Local])
			seen[t.Name.Local] = true
		case xml.EndElement:
			return p, rest(dec)
		}
	}
}

func (p *Parsed) take(kind, text string, kids map[string]string, first bool) {
	fields := map[string]*string{"label": &p.Label, "description": &p.Description, "processType": &p.ProcessType,
		"runInMode": &p.RunInMode, "apiVersion": &p.APIVersion, "status": &p.Status}
	switch f, isField := fields[kind]; {
	case isField:
		if first {
			*f = text
		}
	case kind == "triggerOrder":
		if first {
			p.TriggerOrder = triggerOrder(text)
		}
	case kind == "start":
		if first {
			p.TriggerType, p.RecordTriggerType, p.TriggerObject = kids["triggerType"], kids["recordTriggerType"], kids["object"]
		}
		p.Elements = append(p.Elements, Element{Kind: kind, Name: kids["name"]})
	default:
		if name, ok := kids["name"]; ok {
			p.Elements = append(p.Elements, Element{Kind: kind, Name: name})
		}
	}
}

// triggerOrder reads 1 to 9 decimal digits between XML white space, so the
// number always fits the integer column; anything else is no trigger order.
func triggerOrder(text string) *int {
	s := strings.Trim(text, " \t\n\r")
	if s == "" || len(s) > 9 || strings.Trim(s, "0123456789") != "" {
		return nil
	}
	n, err := strconv.Atoi(s)
	if err != nil {
		return nil
	}
	return &n
}

// DefinitionFile holds the fields of a .flowDefinition file.
type DefinitionFile struct {
	Label, Description  string
	ActiveVersionNumber *int
}

// ErrActiveVersionNumber marks a .flowDefinition file that is well formed but
// whose activeVersionNumber is no number. ParseDefinition still returns its
// label and description then, as the flow storage migration reads them.
var ErrActiveVersionNumber = errors.New("activeVersionNumber is not a number")

// ParseDefinition reads a .flowDefinition file.
func ParseDefinition(content []byte) (DefinitionFile, error) {
	var d DefinitionFile
	dec := xml.NewDecoder(bytes.NewReader(content))
	root, err := firstElement(dec)
	if err != nil {
		return d, err
	}
	if root.Name.Local != "FlowDefinition" {
		return d, fmt.Errorf("root element is %s, not FlowDefinition", root.Name.Local)
	}
	_, kids, err := readNode(dec)
	if err != nil {
		return d, err
	}
	d.Label, d.Description = kids["masterLabel"], kids["description"]
	if err = rest(dec); err != nil {
		return d, err
	}
	if s, ok := kids["activeVersionNumber"]; ok {
		n, err := strconv.Atoi(s)
		if err != nil {
			return d, fmt.Errorf("%w: %q", ErrActiveVersionNumber, s)
		}
		d.ActiveVersionNumber = &n
	}
	return d, nil
}

func firstElement(dec *xml.Decoder) (xml.StartElement, error) {
	for {
		tok, err := dec.Token()
		if err != nil {
			return xml.StartElement{}, unexpected(err)
		}
		if t, ok := tok.(xml.StartElement); ok {
			return t, nil
		}
	}
}

// readNode reads up to the end of the element just started. It returns the
// element's XPath string value (its text and the text of every element inside
// it) and the string value of each direct child, the first one of a name
// winning.
func readNode(dec *xml.Decoder) (string, map[string]string, error) {
	var text []byte
	kids := map[string]string{}
	for {
		tok, err := dec.Token()
		if err != nil {
			return "", nil, unexpected(err)
		}
		switch t := tok.(type) {
		case xml.CharData:
			text = append(text, t...)
		case xml.StartElement:
			s, _, err := readNode(dec)
			if err != nil {
				return "", nil, err
			}
			text = append(text, s...)
			if _, seen := kids[t.Name.Local]; !seen {
				kids[t.Name.Local] = s
			}
		case xml.EndElement:
			return string(text), kids, nil
		}
	}
}

// rest makes sure nothing but comments and white space follows the root.
func rest(dec *xml.Decoder) error {
	for {
		tok, err := dec.Token()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		switch t := tok.(type) {
		case xml.CharData:
			if len(bytes.TrimSpace(t)) > 0 {
				return errors.New("text after the root element")
			}
		case xml.StartElement:
			return errors.New("a second root element")
		}
	}
}

func unexpected(err error) error {
	if errors.Is(err, io.EOF) {
		return io.ErrUnexpectedEOF
	}
	return err
}
