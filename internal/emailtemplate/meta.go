// Package emailtemplate reads the -meta.xml files of email templates and
// email folders, and merges Classic {!Object.Field} merge fields (Plan 79).
// It reads no records: the caller supplies every merged value and decides
// which values a sender may see.
package emailtemplate

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strings"
)

// Meta holds the fields of an EmailTemplate -meta.xml file that SalesCompel
// stores. An element the file does not carry is "" (UIType: "Aloha"). Each
// field is the first element of its name, with its string value (the text of
// every element inside it). TextOnly is the text body of an html or custom
// template.
type Meta struct {
	Name, Subject, TextOnly, Type, UIType, Encoding, Description, Letterhead, RelatedEntityType, APIVersion string

	Available, HasAttachments bool
}

// Folder holds the fields of an email folder's -meta.xml file.
type Folder struct{ Name, AccessType, PublicFolderAccess string }

var templateTypes = map[string]bool{"text": true, "html": true, "custom": true, "visualforce": true}

var uiTypes = map[string]bool{"Aloha": true, "SFX": true, "SFX_Sample": true}

// ParseMeta reads an EmailTemplate -meta.xml file. Names are matched on their
// local part, so a file with or without the Metadata API namespace parses the
// same way. Unknown elements are ignored. type is required and must be text,
// html, custom or visualforce; uiType, when given, must be Aloha, SFX or
// SFX_Sample. The enumerated values (type, uiType, encodingKey, apiVersion,
// available) are read without surrounding white space; text values as written.
func ParseMeta(b []byte) (Meta, error) {
	var m Meta
	root, kids, err := readDoc(b)
	if err != nil {
		return m, err
	}
	if root != "EmailTemplate" {
		return m, fmt.Errorf("root element is %s, not EmailTemplate", root)
	}
	m.Name, m.Subject, m.TextOnly = kids["name"], kids["subject"], kids["textOnly"]
	m.Description, m.Letterhead, m.RelatedEntityType = kids["description"], kids["letterhead"], kids["relatedEntityType"]
	m.Type = strings.TrimSpace(kids["type"])
	m.UIType = strings.TrimSpace(kids["uiType"])
	m.Encoding = strings.TrimSpace(kids["encodingKey"])
	m.APIVersion = strings.TrimSpace(kids["apiVersion"])
	m.Available = strings.TrimSpace(kids["available"]) == "true"
	_, att := kids["attachments"]
	_, docs := kids["attachedDocuments"]
	m.HasAttachments = att || docs
	switch {
	case m.Type == "":
		return m, errors.New("email template type is required")
	case !templateTypes[m.Type]:
		return m, fmt.Errorf("unknown email template type %q", m.Type)
	}
	if m.UIType == "" {
		m.UIType = "Aloha"
	} else if !uiTypes[m.UIType] {
		return m, fmt.Errorf("unknown email template uiType %q", m.UIType)
	}
	return m, nil
}

// ParseFolder reads an email folder's -meta.xml file and returns its root
// element name, EmailFolder (Classic) or EmailTemplateFolder (Lightning).
// sharedTo and every other element are ignored. accessType and
// publicFolderAccess are read without surrounding white space and are not
// checked here.
func ParseFolder(b []byte) (Folder, string, error) {
	var f Folder
	root, kids, err := readDoc(b)
	if err != nil {
		return f, "", err
	}
	if root != "EmailFolder" && root != "EmailTemplateFolder" {
		return f, root, fmt.Errorf("root element is %s, not EmailFolder or EmailTemplateFolder", root)
	}
	f.Name = kids["name"]
	f.AccessType = strings.TrimSpace(kids["accessType"])
	f.PublicFolderAccess = strings.TrimSpace(kids["publicFolderAccess"])
	return f, root, nil
}

// readDoc reads a whole document: the root element's local name and the string
// value of each of its direct children, the first one of a name winning.
// Nothing but comments and white space may follow the root.
func readDoc(b []byte) (string, map[string]string, error) {
	dec := xml.NewDecoder(bytes.NewReader(b))
	root, err := firstElement(dec)
	if err != nil {
		return "", nil, err
	}
	_, kids, err := readNode(dec)
	if err != nil {
		return "", nil, err
	}
	if err = rest(dec); err != nil {
		return "", nil, err
	}
	return root.Name.Local, kids, nil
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
// element's string value (its text and the text of every element inside it)
// and the string value of each direct child, the first one of a name winning.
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
