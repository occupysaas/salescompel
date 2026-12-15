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
)

// Parsed holds the fields of one flow version that SalesCompel reports, read
// once at deploy. An element the file does not carry is "".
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
			p.take(t.Name.Local, text, kids)
		case xml.EndElement:
			return p, rest(dec)
		}
	}
}

func (p *Parsed) take(kind, text string, kids map[string]string) {
	switch kind {
	case "label":
		p.Label = text
	case "description":
		p.Description = text
	case "processType":
		p.ProcessType = text
	case "runInMode":
		p.RunInMode = text
	case "apiVersion":
		p.APIVersion = text
	case "status":
		p.Status = text
	case "triggerOrder":
		if n, err := strconv.Atoi(text); err == nil {
			p.TriggerOrder = &n
		}
	case "start":
		p.TriggerType, p.RecordTriggerType, p.TriggerObject = kids["triggerType"], kids["recordTriggerType"], kids["object"]
		p.Elements = append(p.Elements, Element{Kind: kind, Name: kids["name"]})
	default:
		if name, ok := kids["name"]; ok {
			p.Elements = append(p.Elements, Element{Kind: kind, Name: name})
		}
	}
}

// DefinitionFile holds the fields of a .flowDefinition file.
type DefinitionFile struct {
	Label, Description  string
	ActiveVersionNumber *int
}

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
	if s, ok := kids["activeVersionNumber"]; ok {
		n, err := strconv.Atoi(s)
		if err != nil {
			return d, fmt.Errorf("activeVersionNumber %q is not a number", s)
		}
		d.ActiveVersionNumber = &n
	}
	return d, rest(dec)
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
// element's own text and the text of each direct child, the first one of a
// name winning; anything deeper is read and dropped.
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
