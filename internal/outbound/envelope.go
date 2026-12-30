// Package outbound builds the SOAP notifications of outbound messages, reads
// the endpoint's acknowledgment and describes both in a WSDL. The sources are
// listed in docs/compat/plan-98-outbound-messages.md.
package outbound

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"salescompel/internal/fieldtype"
	"salescompel/internal/metadata"
)

const (
	soapNS     = "http://schemas.xmlsoap.org/soap/envelope/"
	outboundNS = "http://soap.sforce.com/2005/09/outbound"
	objectNS   = "urn:sobject.enterprise.soap.sforce.com"
	schemaNS   = "http://www.w3.org/2001/XMLSchema"
	instanceNS = "http://www.w3.org/2001/XMLSchema-instance"
)

// The HTTP headers of a notification (assumed; the action is an empty quoted
// string, as SOAP 1.1 allows).
const (
	ContentType = "text/xml; charset=utf-8"
	SOAPAction  = `""`
)

const (
	// MaxNotifications is the most notifications one envelope may hold.
	MaxNotifications = 100
	maxEnvelopeBytes = 4 << 20
)

// Column is a selected field as an envelope and its WSDL declare it.
type Column struct {
	Name string
	// Type is the XML Schema type without a prefix, or "ID".
	Type string
}

// Header is what all notifications of one envelope share.
type Header struct {
	OrgID, ActionID, EnterpriseURL, PartnerURL string
	// Object is the API name of the message's object.
	Object  string
	Columns []Column
}

// Notification is one delivery. Values holds the record's fields by API name.
// A field that is missing or empty there is left out of the envelope, so a
// record without data has none.
type Notification struct {
	ID, RecordID string
	Values       map[string]any
}

var (
	xmlName = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	// xmlID is what the WSDL's type ID allows.
	xmlID       = regexp.MustCompile(`^[a-zA-Z0-9]{18}$`)
	columnTypes = []string{"ID", "string", "boolean", "int", "double", "date", "dateTime"}
)

// checkNames refuses an object or a column that can't be written into XML
// unescaped.
func checkNames(object string, columns []Column) error {
	if !xmlName.MatchString(object) || slices.ContainsFunc(columns, func(c Column) bool { return !xmlName.MatchString(c.Name) }) {
		return errors.New("the object or a field has a name that XML does not allow")
	}
	for _, c := range columns {
		if !slices.Contains(columnTypes, c.Type) {
			return fmt.Errorf("the field %s has a type that can't be sent", c.Name)
		}
	}
	return nil
}

// Columns resolves a message's fields, in the object's order and spelling.
// Id is left out because every notification holds it.
func Columns(object metadata.Object, fields []string) ([]Column, error) {
	wanted := map[string]bool{}
	for _, name := range fields {
		wanted[strings.ToLower(name)] = true
	}
	delete(wanted, "id")
	var out []Column
	for _, f := range object.Fields {
		key := strings.ToLower(f.Name)
		if !wanted[key] {
			continue
		}
		delete(wanted, key)
		c := Column{Name: f.Name}
		switch f.SoapType {
		case "tns:ID":
			c.Type = "ID"
		case "xsd:string", "xsd:boolean", "xsd:int", "xsd:double", "xsd:date", "xsd:dateTime":
			c.Type = strings.TrimPrefix(f.SoapType, "xsd:")
		default:
			return nil, fmt.Errorf("the field %s can't be sent", f.Name)
		}
		out = append(out, c)
	}
	if len(wanted) > 0 {
		return nil, fmt.Errorf("%d fields of the message do not exist on %s", len(wanted), object.Name)
	}
	return out, nil
}

// Envelope writes the first notifications as one SOAP message and returns how
// many it holds, at most MaxNotifications. It stops before one that would take
// it over 4 MiB, but the first is always written, even when it alone is larger.
// Every id must have 18 characters. No error holds an id or a field value.
func Envelope(h Header, ns []Notification) ([]byte, int, error) {
	return envelope(h, ns, maxEnvelopeBytes)
}

func envelope(h Header, ns []Notification, limit int) ([]byte, int, error) {
	if len(ns) == 0 {
		return nil, 0, errors.New("an envelope needs a notification")
	}
	if err := checkNames(h.Object, h.Columns); err != nil {
		return nil, 0, err
	}
	if !xmlID.MatchString(h.OrgID) || !xmlID.MatchString(h.ActionID) {
		return nil, 0, errors.New("the organization or the message has a malformed id")
	}
	var b bytes.Buffer
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n" +
		`<soapenv:Envelope xmlns:soapenv="` + soapNS + `" xmlns:xsi="` + instanceNS + `"><soapenv:Body>` +
		`<notifications xmlns="` + outboundNS + `">`)
	element(&b, "OrganizationId", h.OrgID)
	element(&b, "ActionId", h.ActionID)
	b.WriteString(`<SessionId xsi:nil="true"/>`) // Never sent (D98-03).
	element(&b, "EnterpriseUrl", h.EnterpriseURL)
	element(&b, "PartnerUrl", h.PartnerURL)
	const end = `</notifications></soapenv:Body></soapenv:Envelope>`
	count := 0
	for _, n := range ns[:min(len(ns), MaxNotifications)] {
		before := b.Len()
		if err := notification(&b, h, n); err != nil {
			return nil, 0, err
		}
		if count > 0 && b.Len()+len(end) > limit {
			b.Truncate(before)
			break
		}
		count++
	}
	b.WriteString(end)
	return b.Bytes(), count, nil
}

func notification(b *bytes.Buffer, h Header, n Notification) error {
	if !xmlID.MatchString(n.ID) || !xmlID.MatchString(n.RecordID) {
		return errors.New("the notification or its record has a malformed id")
	}
	b.WriteString("<Notification>")
	element(b, "Id", n.ID)
	b.WriteString(`<sObject xmlns:sf="` + objectNS + `" xsi:type="sf:` + h.Object + `">`)
	element(b, "sf:Id", n.RecordID)
	for _, c := range h.Columns {
		v := n.Values[c.Name]
		if v == nil {
			continue
		}
		text, err := wireValue(c.Type, v)
		if err != nil {
			return fmt.Errorf("the field %s: %w", c.Name, err)
		}
		if text != "" {
			element(b, "sf:"+c.Name, text)
		}
	}
	b.WriteString("</sObject></Notification>")
	return nil
}

func element(b *bytes.Buffer, name, text string) {
	b.WriteString("<" + name + ">")
	escape(b, text)
	b.WriteString("</" + name + ">")
}

// escape writes text for an element or an attribute. EscapeText writes U+FFFD
// for what XML 1.0 can't hold: control characters and bytes that are no UTF-8,
// such as a surrogate.
func escape(b *bytes.Buffer, text string) {
	_ = xml.EscapeText(b, []byte(text)) // A bytes.Buffer returns no error.
}

var errValue = errors.New("the value doesn't fit the field's type")

// wireValue renders a value as the records service returns it.
func wireValue(typ string, v any) (string, error) {
	switch typ {
	case "boolean":
		if on, ok := v.(bool); ok {
			return strconv.FormatBool(on), nil
		}
	case "int", "double":
		return wireNumber(typ == "int", v)
	case "date":
		if t, ok := v.(time.Time); ok {
			return t.Format(time.DateOnly), nil
		}
		if s, err := fieldtype.ParseDate(v); err == nil {
			return s, nil
		}
	case "dateTime":
		t, ok := v.(time.Time)
		if !ok {
			var err error
			if t, err = fieldtype.ParseDateTime(v); err != nil {
				return "", errValue
			}
		}
		return t.UTC().Format("2006-01-02T15:04:05.000Z"), nil
	case "ID":
		if s, ok := v.(string); ok && (s == "" || xmlID.MatchString(s)) {
			return s, nil
		}
	case "string":
		if s, ok := v.(string); ok {
			return s, nil
		}
	}
	return "", errValue
}

var plainNumber = regexp.MustCompile(`^(-?)0*([0-9]+)(?:\.([0-9]+))?$`)

// wireNumber writes a plain decimal, as in the results of a Bulk API query: a
// double always has a fractional digit. Only a number that comes with an
// exponent passes through binary floating point.
func wireNumber(whole bool, v any) (string, error) {
	var s string
	switch t := v.(type) {
	case json.Number:
		s = string(t)
	case string:
		s = t
	case float64:
		s = strconv.FormatFloat(t, 'f', -1, 64)
	default:
		return "", errValue
	}
	if strings.ContainsAny(s, "eE") {
		f, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return "", errValue
		}
		s = strconv.FormatFloat(f, 'f', -1, 64)
	}
	m := plainNumber.FindStringSubmatch(s)
	if m == nil {
		return "", errValue
	}
	sign, integer, fraction := m[1], m[2], strings.TrimRight(m[3], "0")
	if integer == "0" && fraction == "" {
		sign = ""
	}
	if whole {
		if fraction != "" {
			return "", errValue
		}
		return sign + integer, nil
	}
	if fraction == "" {
		fraction = "0"
	}
	return sign + integer + "." + fraction, nil
}
