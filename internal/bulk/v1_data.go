package bulk

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"io"
	"strings"
)

// Bulk API 1.0 payloads: the 1.0 batch body is CSV, XML (sObjects/sObject) or
// JSON (an array of objects); the 2.0 engine reads CSV. V1ToCSV converts a
// payload to that CSV and counts its records.

// v1NullCell is the CSV cell of an explicit null: the 2.0 engine reads it as
// "set the field to null" (D32-12), where an empty cell means "not set".
const v1NullCell = "#N/A"

// V1ToCSV converts a 1.0 batch payload to the CSV the 2.0 worker reads. For
// CSV it keeps the bytes (and their line ending), and the worker checks the
// rows. XML and JSON records become a header of the field names in
// first-appearance order and one row each; a nested relationship value is
// written as a JSON cell, and an explicit null (XML xsi:nil, JSON null) as
// #N/A.
func V1ToCSV(payload []byte, contentType string) ([]byte, string, int, error) {
	switch contentType {
	case V1CSV:
		return payload, csvLineEnding(payload), 0, nil
	case V1XML:
		header, rows, e := v1XMLRecords(payload)
		if e != nil {
			return nil, "", 0, e
		}
		return v1CSVOf(header, rows)
	case V1JSON:
		header, rows, e := v1JSONRecords(payload)
		if e != nil {
			return nil, "", 0, e
		}
		return v1CSVOf(header, rows)
	}
	return nil, "", 0, fault(400, "InvalidContentType", "Content type not supported: "+contentType)
}

// csvLineEnding reads the line ending of the first line of a CSV payload
// ("CRLF" if it ends \r\n, else "LF").
func csvLineEnding(payload []byte) string {
	if i := bytes.IndexByte(payload, '\n'); i > 0 && payload[i-1] == '\r' {
		return "CRLF"
	}
	return "LF"
}

// v1CSVOf writes the header and rows as CSV with LF line endings.
func v1CSVOf(header []string, rows []map[string]string) ([]byte, string, int, error) {
	var b bytes.Buffer
	w := NewWriter(&b, ',', "LF")
	if e := w.Write(header); e != nil {
		return nil, "", 0, e
	}
	for _, r := range rows {
		cells := make([]string, len(header))
		for i, name := range header {
			cells[i] = r[name]
		}
		if e := w.Write(cells); e != nil {
			return nil, "", 0, e
		}
	}
	return b.Bytes(), "LF", len(rows), nil
}

// fieldOrder collects a record's field names in first-appearance order.
type fieldOrder struct {
	index map[string]int
	names []string
}

func newFieldOrder() *fieldOrder { return &fieldOrder{index: map[string]int{}} }

func (f *fieldOrder) add(name string) {
	if _, ok := f.index[name]; !ok {
		f.index[name] = len(f.names)
		f.names = append(f.names, name)
	}
}

// v1XMLRecords reads <sObjects><sObject>...</sObject></sObjects>.
func v1XMLRecords(payload []byte) ([]string, []map[string]string, error) {
	d := xml.NewDecoder(bytes.NewReader(payload))
	order := newFieldOrder()
	var rows []map[string]string
	for {
		tok, e := d.Token()
		if e == io.EOF {
			break
		}
		if e != nil {
			return nil, nil, fault(400, "InvalidBatch", "Failed to parse XML: "+e.Error())
		}
		start, ok := tok.(xml.StartElement)
		if !ok || start.Name.Local != "sObject" {
			continue
		}
		rec, e := v1XMLObject(d)
		if e != nil {
			return nil, nil, e
		}
		row := map[string]string{}
		for _, f := range rec {
			order.add(f.name)
			row[f.name] = f.value
		}
		rows = append(rows, row)
		if len(rows) > V1MaxBatchRecords {
			return nil, nil, v1TooMany()
		}
	}
	if len(rows) == 0 {
		return nil, nil, fault(400, "InvalidBatch", "The batch has no records")
	}
	return order.names, rows, nil
}

// v1XMLField is one element of an sObject: its name and value.
type v1XMLField struct{ name, value string }

// v1XMLObject reads the children of one sObject element up to its end tag.
func v1XMLObject(d *xml.Decoder) ([]v1XMLField, error) {
	var out []v1XMLField
	for {
		tok, e := d.Token()
		if e != nil {
			return nil, fault(400, "InvalidBatch", "Failed to parse XML: "+e.Error())
		}
		switch t := tok.(type) {
		case xml.StartElement:
			v, e := v1XMLValue(d, t)
			if e != nil {
				return nil, e
			}
			out = append(out, v1XMLField{name: t.Name.Local, value: v})
		case xml.EndElement:
			return out, nil
		}
	}
}

// xsiNS is the XML Schema instance namespace of xsi:nil.
const xsiNS = "http://www.w3.org/2001/XMLSchema-instance"

// v1Nil reports whether start is an explicit XML null (xsi:nil="true").
func v1Nil(start xml.StartElement) bool {
	for _, a := range start.Attr {
		if a.Name.Local == "nil" && (a.Name.Space == xsiNS || a.Name.Space == "xsi") && strings.EqualFold(a.Value, "true") {
			return true
		}
	}
	return false
}

// v1XMLValue reads one field: its text, or a JSON object when it has element
// children (a relationship). An xsi:nil element is an explicit null.
func v1XMLValue(d *xml.Decoder, start xml.StartElement) (string, error) {
	var text strings.Builder
	var children []v1XMLField
	null := v1Nil(start)
	for {
		tok, e := d.Token()
		if e != nil {
			return "", fault(400, "InvalidBatch", "Failed to parse XML: "+e.Error())
		}
		switch t := tok.(type) {
		case xml.CharData:
			text.Write([]byte(t))
		case xml.StartElement:
			v, e := v1XMLValue(d, t)
			if e != nil {
				return "", e
			}
			children = append(children, v1XMLField{name: t.Name.Local, value: v})
		case xml.EndElement:
			if t.Name.Local != start.Name.Local {
				continue
			}
			if null {
				return v1NullCell, nil
			}
			if len(children) == 0 {
				return strings.TrimSpace(text.String()), nil
			}
			m := map[string]any{}
			for _, c := range children {
				m[c.name] = c.value
			}
			b, _ := json.Marshal(m)
			return string(b), nil
		}
	}
}

// v1JSONRecords reads a JSON array of objects, keeping the member order of
// each object.
func v1JSONRecords(payload []byte) ([]string, []map[string]string, error) {
	dec := json.NewDecoder(bytes.NewReader(payload))
	dec.UseNumber()
	tok, e := dec.Token()
	if e != nil {
		return nil, nil, fault(400, "InvalidBatch", "Failed to parse JSON: "+e.Error())
	}
	if d, ok := tok.(json.Delim); !ok || d != '[' {
		return nil, nil, fault(400, "InvalidBatch", "The batch must be a JSON array of objects")
	}
	order := newFieldOrder()
	var rows []map[string]string
	for dec.More() {
		tok, e := dec.Token()
		if e != nil {
			return nil, nil, fault(400, "InvalidBatch", "Failed to parse JSON: "+e.Error())
		}
		if d, ok := tok.(json.Delim); !ok || d != '{' {
			return nil, nil, fault(400, "InvalidBatch", "The batch must be a JSON array of objects")
		}
		row := map[string]string{}
		for dec.More() {
			kt, e := dec.Token()
			if e != nil {
				return nil, nil, fault(400, "InvalidBatch", "Failed to parse JSON: "+e.Error())
			}
			key, _ := kt.(string)
			var raw json.RawMessage
			if e := dec.Decode(&raw); e != nil {
				return nil, nil, fault(400, "InvalidBatch", "Failed to parse JSON: "+e.Error())
			}
			order.add(key)
			row[key] = v1JSONCell(raw)
		}
		if _, e := dec.Token(); e != nil { // the closing brace
			return nil, nil, fault(400, "InvalidBatch", "Failed to parse JSON: "+e.Error())
		}
		rows = append(rows, row)
		if len(rows) > V1MaxBatchRecords {
			return nil, nil, v1TooMany()
		}
	}
	if len(rows) == 0 {
		return nil, nil, fault(400, "InvalidBatch", "The batch has no records")
	}
	return order.names, rows, nil
}

// v1JSONCell renders one JSON value as a CSV cell: strings as they are,
// numbers and booleans as text, null as #N/A, objects and arrays as JSON.
func v1JSONCell(raw json.RawMessage) string {
	var v any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if e := dec.Decode(&v); e != nil {
		return ""
	}
	switch x := v.(type) {
	case nil:
		return v1NullCell
	case string:
		return x
	case json.Number:
		return x.String()
	case bool:
		return fmt.Sprint(x)
	default:
		b, _ := json.Marshal(x)
		return string(b)
	}
}

func v1TooMany() error {
	return fault(400, "ExceededQuota", fmt.Sprintf("The batch has more than %d records", V1MaxBatchRecords))
}

// v1CheckCSVRows refuses more records than a 1.0 batch may hold. A malformed
// file is left alone: the worker reports it as the batch's failure.
func v1CheckCSVRows(payload []byte, lineEnding string) error {
	rd := NewReader(bytes.NewReader(payload), ',', lineEnding)
	if _, e := rd.Header(); e != nil {
		return nil
	}
	for n := 0; ; {
		_, _, e := rd.Next()
		if e == io.EOF {
			return nil
		}
		if _, ok := e.(*RowError); ok {
			continue
		}
		if e != nil {
			return nil
		}
		if n++; n > V1MaxBatchRecords {
			return v1TooMany()
		}
	}
}
