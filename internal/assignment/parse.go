// Package assignment parses assignment rule files, parses boolean filters,
// stores the parsed rules and loads an object's active rule (Plan 76). It runs
// no rule: internal/records does.
package assignment

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

// Criterion is one criteria item of an entry, in file order.
type Criterion struct {
	Field      string `json:"field"`
	Operation  string `json:"operation"`
	Value      string `json:"value"`
	ValueField string `json:"valueField"`
}

// Entry is one rule entry. Order is 1-based in file order. AssignedToType is
// "User" or "Queue".
type Entry struct {
	Order int

	AssignedTo, AssignedToType, BooleanFilter, Formula, Template, NotifyCcRecipients string

	Criteria []Criterion

	// filter is the parsed BooleanFilter when Active filled it from its cache.
	filter *Expr
}

// Filter returns the entry's boolean filter over its criteria items: the one
// Active parsed and cached, else a fresh parse.
func (e Entry) Filter() (Expr, error) {
	if e.filter != nil {
		return *e.filter, nil
	}
	return ParseBooleanFilter(e.BooleanFilter, len(e.Criteria))
}

// Rule is one assignment rule. Position is 0-based in file order.
// DeclaredActive is the file's <active>; Active is whether the rule runs.
type Rule struct {
	ID, Object, Name       string
	Position               int
	Active, DeclaredActive bool
	Entries                []Entry
}

// ErrTwoActive marks a file that declares more than one active rule.
var ErrTwoActive = errors.New("only one assignment rule can be active")

const maxNameLength = 120

// Parse reads an <Object>.assignmentRules file. Names are matched on their
// local part, so a file with or without the Metadata API namespace parses the
// same way. Elements it does not know are ignored. Every rule comes back
// inactive with DeclaredActive as the file says.
func Parse(object string, content []byte) ([]Rule, error) {
	dec := xml.NewDecoder(bytes.NewReader(content))
	root, err := firstElement(dec)
	if err != nil {
		return nil, err
	}
	if root.Name.Local != "AssignmentRules" {
		return nil, fmt.Errorf("root element is %s, not AssignmentRules", root.Name.Local)
	}
	var rules []Rule
	for {
		tok, err := dec.Token()
		if err != nil {
			return nil, unexpected(err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			if t.Name.Local != "assignmentRule" {
				if err = dec.Skip(); err != nil {
					return nil, err
				}
				continue
			}
			r, err := readRule(dec, len(rules))
			if err != nil {
				return nil, err
			}
			r.Object = object
			rules = append(rules, r)
		case xml.EndElement:
			if err = rest(dec); err != nil {
				return nil, err
			}
			return rules, checkRules(object, rules)
		}
	}
}

// readRule reads one <assignmentRule> up to its end.
func readRule(dec *xml.Decoder, position int) (Rule, error) {
	r := Rule{Position: position}
	var named, hasActive bool
	var active string
	for {
		tok, err := dec.Token()
		if err != nil {
			return r, unexpected(err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			switch t.Name.Local {
			case "fullName", "active":
				s, err := readText(dec)
				if err != nil {
					return r, err
				}
				// A second fullName or active is refused: a retrieve rewrites
				// only one <active>, so a repeated one could show a rule
				// active that does not run (D76-02).
				switch {
				case t.Name.Local == "fullName" && named, t.Name.Local == "active" && hasActive:
					return r, fmt.Errorf("assignment rule %d has more than one %s", position+1, t.Name.Local)
				case t.Name.Local == "fullName":
					r.Name, named = s, true
				default:
					active, hasActive = s, true
				}
			case "ruleEntry":
				e, err := readEntry(dec, len(r.Entries)+1)
				if err != nil {
					return r, err
				}
				r.Entries = append(r.Entries, e)
			default:
				if err = dec.Skip(); err != nil {
					return r, err
				}
			}
		case xml.EndElement:
			if strings.TrimSpace(r.Name) == "" {
				return r, fmt.Errorf("assignment rule %d has no fullName", position+1)
			}
			if utf8.RuneCountInString(r.Name) > maxNameLength {
				return r, fmt.Errorf("assignment rule %q: the name is longer than %d characters", r.Name, maxNameLength)
			}
			if hasActive {
				on, ok := parseBool(active)
				if !ok {
					return r, fmt.Errorf("assignment rule %q: active is %q, not true or false", r.Name, active)
				}
				r.DeclaredActive = on
			}
			for _, e := range r.Entries {
				if strings.TrimSpace(e.Formula) != "" && len(e.Criteria) > 0 {
					return r, fmt.Errorf("assignment rule %q: entry %d has both a formula and criteria items", r.Name, e.Order)
				}
				if e.AssignedToType == "" {
					return r, fmt.Errorf("assignment rule %q: entry %d: assignedToType is neither User nor Queue", r.Name, e.Order)
				}
			}
			return r, nil
		}
	}
}

// readEntry reads one <ruleEntry> up to its end. An unknown assignedToType
// comes back as "" for readRule to refuse with the rule's name.
func readEntry(dec *xml.Decoder, order int) (Entry, error) {
	e := Entry{Order: order}
	fields := map[string]*string{"assignedTo": &e.AssignedTo, "booleanFilter": &e.BooleanFilter, "formula": &e.Formula,
		"template": &e.Template, "notifyCcRecipients": &e.NotifyCcRecipients}
	seen := map[string]bool{}
	kind := ""
	for {
		tok, err := dec.Token()
		if err != nil {
			return e, unexpected(err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			name := t.Name.Local
			if name == "criteriaItems" {
				c, err := readCriterion(dec)
				if err != nil {
					return e, err
				}
				e.Criteria = append(e.Criteria, c)
				continue
			}
			f, known := fields[name]
			if !known && name != "assignedToType" {
				if err = dec.Skip(); err != nil {
					return e, err
				}
				continue
			}
			s, err := readText(dec)
			if err != nil {
				return e, err
			}
			if seen[name] {
				continue
			}
			seen[name] = true
			if known {
				*f = s
			} else {
				kind = s
			}
		case xml.EndElement:
			switch k := strings.TrimSpace(kind); {
			case k == "", strings.EqualFold(k, "User"):
				e.AssignedToType = "User"
			case strings.EqualFold(k, "Queue"):
				e.AssignedToType = "Queue"
			}
			return e, nil
		}
	}
}

// readCriterion reads one <criteriaItems> up to its end.
func readCriterion(dec *xml.Decoder) (Criterion, error) {
	var c Criterion
	fields := map[string]*string{"field": &c.Field, "operation": &c.Operation, "value": &c.Value, "valueField": &c.ValueField}
	seen := map[string]bool{}
	for {
		tok, err := dec.Token()
		if err != nil {
			return c, unexpected(err)
		}
		switch t := tok.(type) {
		case xml.StartElement:
			f, known := fields[t.Name.Local]
			if !known {
				if err = dec.Skip(); err != nil {
					return c, err
				}
				continue
			}
			s, err := readText(dec)
			if err != nil {
				return c, err
			}
			if !seen[t.Name.Local] {
				seen[t.Name.Local] = true
				*f = s
			}
		case xml.EndElement:
			return c, nil
		}
	}
}

// checkRules refuses names used twice (in any case) and a second declared-
// active rule.
func checkRules(object string, rules []Rule) error {
	names := map[string]string{}
	active := ""
	for _, r := range rules {
		key := strings.ToLower(r.Name)
		if other, dup := names[key]; dup {
			return fmt.Errorf("assignment rule %q: the name is already used by %q", r.Name, other)
		}
		names[key] = r.Name
		if !r.DeclaredActive {
			continue
		}
		if active != "" {
			return fmt.Errorf("%w for %s: %q and %q", ErrTwoActive, object, active, r.Name)
		}
		active = r.Name
	}
	return nil
}

// parseBool reads an xsd:boolean between white space.
func parseBool(s string) (on, ok bool) {
	switch s = strings.TrimSpace(s); {
	case strings.EqualFold(s, "true"), s == "1":
		return true, true
	case strings.EqualFold(s, "false"), s == "0":
		return false, true
	}
	return false, false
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

// readText reads up to the end of the element just started and returns its
// XPath string value: its text and the text of every element inside it.
func readText(dec *xml.Decoder) (string, error) {
	var text []byte
	depth := 0
	for {
		tok, err := dec.Token()
		if err != nil {
			return "", unexpected(err)
		}
		switch t := tok.(type) {
		case xml.CharData:
			text = append(text, t...)
		case xml.StartElement:
			depth++
		case xml.EndElement:
			if depth == 0 {
				return string(text), nil
			}
			depth--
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
