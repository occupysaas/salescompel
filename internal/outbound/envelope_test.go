package outbound

import (
	"encoding/json"
	"encoding/xml"
	"io"
	"strings"
	"testing"
	"time"

	"salescompel/internal/fieldtype"
	"salescompel/internal/metadata"
)

func header(columns ...Column) Header {
	return Header{OrgID: "00D000000000001EAA", ActionID: "04k000000000001AAA",
		EnterpriseURL: "https://crm.example.com/services/Soap/c/65.0/00D000000000001EAA",
		PartnerURL:    "https://crm.example.com/services/Soap/u/65.0/00D000000000001EAA",
		Object:        "Account", Columns: columns}
}

// one is a notification with ids of the right form.
func one(values map[string]any) Notification {
	return Notification{ID: "04l000000000001AAA", RecordID: "001000000000001AAA", Values: values}
}

// The expected text is written by hand from the structure on the page "Outbound
// Messaging WSDL" (S2 of the record).
func TestEnvelopeGolden(t *testing.T) {
	t.Parallel()
	h := header(Column{"Name", "string"}, Column{"NumberOfEmployees", "int"}, Column{"Phone", "string"})
	got, n, err := Envelope(h, []Notification{
		{ID: "04l000000000001AAA", RecordID: "001000000000001AAA", Values: map[string]any{
			"Name": "Smith & Sons", "NumberOfEmployees": json.Number("12"), "Phone": nil, "Hidden": "not selected"}},
		{ID: "04l000000000002AAA", RecordID: "001000000000002AAA"}, // A deleted record.
	})
	if err != nil || n != 2 {
		t.Fatal(n, err)
	}
	want := `<?xml version="1.0" encoding="UTF-8"?>` + "\n" +
		`<soapenv:Envelope xmlns:soapenv="http://schemas.xmlsoap.org/soap/envelope/" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance">` +
		`<soapenv:Body><notifications xmlns="http://soap.sforce.com/2005/09/outbound">` +
		`<OrganizationId>00D000000000001EAA</OrganizationId><ActionId>04k000000000001AAA</ActionId><SessionId xsi:nil="true"/>` +
		`<EnterpriseUrl>https://crm.example.com/services/Soap/c/65.0/00D000000000001EAA</EnterpriseUrl>` +
		`<PartnerUrl>https://crm.example.com/services/Soap/u/65.0/00D000000000001EAA</PartnerUrl>` +
		`<Notification><Id>04l000000000001AAA</Id><sObject xmlns:sf="urn:sobject.enterprise.soap.sforce.com" xsi:type="sf:Account">` +
		`<sf:Id>001000000000001AAA</sf:Id><sf:Name>Smith &amp; Sons</sf:Name><sf:NumberOfEmployees>12</sf:NumberOfEmployees></sObject></Notification>` +
		`<Notification><Id>04l000000000002AAA</Id><sObject xmlns:sf="urn:sobject.enterprise.soap.sforce.com" xsi:type="sf:Account">` +
		`<sf:Id>001000000000002AAA</sf:Id></sObject></Notification>` +
		`</notifications></soapenv:Body></soapenv:Envelope>`
	if string(got) != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

// texts parses a document and returns the text of each element that holds any.
func texts(t *testing.T, doc []byte) map[string]string {
	t.Helper()
	d := xml.NewDecoder(strings.NewReader(string(doc)))
	out := map[string]string{}
	var open []string
	for {
		tok, err := d.Token()
		if err == io.EOF {
			return out
		}
		if err != nil {
			t.Fatalf("the envelope doesn't parse: %v\n%s", err, doc)
		}
		switch v := tok.(type) {
		case xml.StartElement:
			open = append(open, v.Name.Local)
		case xml.CharData:
			if len(open) > 0 {
				out[open[len(open)-1]] += string(v)
			}
		case xml.EndElement:
			open = open[:len(open)-1]
		}
	}
}

func TestEnvelopeEscapes(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct{ name, in, want string }{
		{"markup", `</sf:Name><sf:Phone a="1">&amp;<!-- `, `</sf:Name><sf:Phone a="1">&amp;<!-- `},
		{"end of CDATA", "a]]>b", "a]]>b"},
		{"line breaks", "a\r\n\tb", "a\r\n\tb"},
		{"control characters", "a\x00b\x0bc\x1fd", "a\ufffdb\ufffdc\ufffdd"},
		{"noncharacter", "a\uffffb", "a\ufffdb"},
		{"lone surrogate", "a\xed\xa0\x80b", "a\ufffd\ufffd\ufffdb"},
		{"outside the BMP", "\U0001F600", "\U0001F600"},
	} {
		h := header(Column{"Name", "string"})
		h.EnterpriseURL = tt.in
		doc, _, err := Envelope(h, []Notification{one(map[string]any{"Name": tt.in})})
		if err != nil {
			t.Fatal(tt.name, err)
		}
		got := texts(t, doc)
		if got["Name"] != tt.want || got["EnterpriseUrl"] != tt.want {
			t.Errorf("%s: got %q and %q, want %q", tt.name, got["Name"], got["EnterpriseUrl"], tt.want)
		}
		if _, ok := got["Phone"]; ok {
			t.Errorf("%s: a value became an element: %s", tt.name, doc)
		}
	}
}

func TestEnvelopeValues(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 3, 4, 23, 30, 0, 0, time.FixedZone("", -2*3600))
	for _, tt := range []struct {
		typ  string
		in   any
		want string
	}{
		{"string", "x", "x"}, {"ID", "001000000000001AAA", "001000000000001AAA"},
		{"boolean", true, "true"}, {"boolean", false, "false"},
		{"int", json.Number("12"), "12"}, {"int", json.Number("-3.0"), "-3"}, {"int", "7", "7"},
		{"double", json.Number("12"), "12.0"}, {"double", json.Number("12.50"), "12.5"},
		{"double", json.Number("-0.05"), "-0.05"}, {"double", json.Number("-0"), "0.0"},
		{"double", json.Number("123456789012345678.12"), "123456789012345678.12"},
		{"double", json.Number("1.5e-7"), "0.00000015"}, {"double", 1e21, "1000000000000000000000.0"},
		{"double", "0010.10", "10.1"},
		{"date", "2026-03-04", "2026-03-04"}, {"date", at, "2026-03-04"},
		{"dateTime", "2026-03-04T05:06:07.000+0000", "2026-03-04T05:06:07.000Z"},
		{"dateTime", "2026-03-04T23:30:00-02:00", "2026-03-05T01:30:00.000Z"}, {"dateTime", at, "2026-03-05T01:30:00.000Z"},
	} {
		doc, _, err := Envelope(header(Column{"F", tt.typ}), []Notification{one(map[string]any{"F": tt.in})})
		if err != nil {
			t.Errorf("%s %v: %v", tt.typ, tt.in, err)
		} else if got := texts(t, doc)["F"]; got != tt.want {
			t.Errorf("%s %v: got %q, want %q", tt.typ, tt.in, got, tt.want)
		}
	}
	for _, typ := range []string{"string", "ID"} {
		for _, v := range []any{nil, ""} {
			doc, _, err := Envelope(header(Column{"F", typ}), []Notification{one(map[string]any{"F": v})})
			if err != nil || strings.Contains(string(doc), "sf:F") {
				t.Errorf("an empty %s %#v is written: %v %s", typ, v, err, doc)
			}
		}
	}
}

func TestEnvelopeRefusesWrongValue(t *testing.T) {
	t.Parallel()
	for typ, values := range map[string][]any{
		"string": {1, map[string]any{"a": "marker"}}, "ID": {true, "marker", "001000000000001", "001000000000001AAAA", "001000000000001AA<"}, "boolean": {"marker"}, "int": {"1.5", "marker", true},
		"double": {"marker", "1e999", "NaN", "Inf", "1.", ""}, "date": {"marker", "2026-13-01"}, "dateTime": {"marker", 5}, "base64Binary": {"marker"},
	} {
		for _, v := range values {
			_, _, err := Envelope(header(Column{"F", typ}), []Notification{one(map[string]any{"F": v})})
			if err == nil || !strings.Contains(err.Error(), "the field F") || strings.Contains(err.Error(), "marker") {
				t.Errorf("%s %v: got %v", typ, v, err)
			}
		}
	}
	if _, _, err := Envelope(header(), nil); err == nil {
		t.Error("an envelope without a notification")
	}
	bad := header()
	bad.Object = "A b"
	for _, h := range []Header{bad, header(Column{"a><b", "string"})} {
		if _, _, err := Envelope(h, []Notification{one(nil)}); err == nil {
			t.Errorf("accepted the names of %+v", h)
		}
	}
	if _, _, err := Envelope(header(Column{"F", "base64Binary"}), []Notification{one(nil)}); err == nil {
		t.Error("accepted a type that can't be sent")
	}
}

func TestEnvelopeRefusesMalformedID(t *testing.T) {
	t.Parallel()
	for _, id := range []string{"", "00D000000000001", "00D000000000001EA<", "00D000000000001EAAA", "00D000000000001EAA\n"} {
		for name, change := range map[string]func(*Header, *Notification){
			"organization": func(h *Header, _ *Notification) { h.OrgID = id },
			"message":      func(h *Header, _ *Notification) { h.ActionID = id },
			"notification": func(_ *Header, n *Notification) { n.ID = id },
			"record":       func(_ *Header, n *Notification) { n.RecordID = id },
		} {
			h, n := header(), one(nil)
			change(&h, &n)
			if _, _, err := Envelope(h, []Notification{n}); err == nil || id != "" && strings.Contains(err.Error(), id) {
				t.Errorf("%s %q: got %v", name, id, err)
			}
		}
	}
}

func TestEnvelopeLimits(t *testing.T) {
	t.Parallel()
	many := make([]Notification, MaxNotifications+1)
	for i := range many {
		many[i] = one(map[string]any{"Name": strings.Repeat("x", 50)})
	}
	h := header(Column{"Name", "string"})
	doc, n, err := Envelope(h, many)
	if err != nil || n != MaxNotifications || strings.Count(string(doc), "<Notification>") != n {
		t.Fatalf("got %d notifications, %v", n, err)
	}
	three, _, err := Envelope(h, many[:3])
	if err != nil {
		t.Fatal(err)
	}
	for limit, want := range map[int]int{len(three): 3, len(three) - 1: 2, 1: 1} {
		doc, n, err := envelope(h, many, limit)
		if err != nil || n != want || strings.Count(string(doc), "<Notification>") != want {
			t.Errorf("limit %d: got %d notifications, want %d, %v", limit, n, want, err)
		}
		if want > 1 && len(doc) > limit {
			t.Errorf("limit %d: got %d bytes", limit, len(doc))
		}
		texts(t, doc)
	}
	// The first is written even when it alone is over the limit.
	large := one(map[string]any{"Name": strings.Repeat("x", maxEnvelopeBytes)})
	doc, n, err = Envelope(h, []Notification{large, many[0]})
	if err != nil || n != 1 || len(doc) <= maxEnvelopeBytes {
		t.Errorf("a large notification: got %d in %d bytes, %v", n, len(doc), err)
	}
	doc, n, err = Envelope(h, []Notification{many[0], large})
	if err != nil || n != 1 || len(doc) > maxEnvelopeBytes {
		t.Errorf("a large second notification: got %d in %d bytes, %v", n, len(doc), err)
	}
}

func TestColumns(t *testing.T) {
	t.Parallel()
	o := metadata.Object{Name: "Account"}
	for _, f := range []struct {
		name string
		kind fieldtype.Kind
	}{{"Id", fieldtype.Id}, {"Name", fieldtype.Text}, {"OwnerId", fieldtype.Lookup}, {"AnnualRevenue", fieldtype.Currency},
		{"BillingAddress", fieldtype.Address}} {
		o.Fields = append(o.Fields, metadata.Complete(metadata.Field{Name: f.name, Options: metadata.Options{Kind: f.kind}}))
	}
	got, err := Columns(o, []string{"annualrevenue", "Id", "OwnerId", "name", "Name"})
	want := []Column{{"Name", "string"}, {"OwnerId", "ID"}, {"AnnualRevenue", "double"}}
	if err != nil || len(got) != len(want) {
		t.Fatal(got, err)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("column %d: got %v, want %v", i, got[i], want[i])
		}
	}
	for _, name := range []string{"Gone__c", "BillingAddress"} {
		if _, err := Columns(o, []string{"Name", name}); err == nil {
			t.Errorf("accepted %s", name)
		}
	}
}
