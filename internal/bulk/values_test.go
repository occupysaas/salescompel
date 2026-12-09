package bulk

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"salescompel/internal/fieldtype"
	"salescompel/internal/metadata"
)

func cellField(kind fieldtype.Kind, typ string, p, s int) metadata.Field {
	return metadata.Field{Name: "F__c", Type: typ, Nillable: true, Precision: p, Scale: s, Digits: p, Options: metadata.Options{Kind: kind}}
}

var cellFields = map[string]metadata.Field{
	"Text":     cellField(fieldtype.Text, "string", 0, 0),
	"Number":   cellField(fieldtype.Number, "double", 18, 2),
	"Currency": cellField(fieldtype.Currency, "currency", 18, 2),
	"Percent":  cellField(fieldtype.Percent, "percent", 5, 2),
	"Int":      cellField(fieldtype.Number, "int", 9, 0),
	"Date":     cellField(fieldtype.Date, "date", 0, 0),
	"DateTime": cellField(fieldtype.DateTime, "datetime", 0, 0),
	"Checkbox": cellField(fieldtype.Checkbox, "boolean", 0, 0),
	"Picklist": cellField(fieldtype.Picklist, "picklist", 0, 0),
	"Email":    cellField(fieldtype.Email, "email", 0, 0),
	"Lookup":   cellField(fieldtype.Lookup, "reference", 0, 0),
}

func TestCellToValue(t *testing.T) {
	for name, f := range cellFields {
		t.Run(name, func(t *testing.T) {
			v, set, err := CellToValue(f, "", "insert")
			if err != nil || !set || v != nil {
				t.Fatalf("empty insert: %v %v %v", v, set, err)
			}
			if _, set, err := CellToValue(f, "", "update"); err != nil || set {
				t.Fatalf("empty update: %v %v", set, err)
			}
			if _, set, err := CellToValue(f, "", "upsert"); err != nil || set {
				t.Fatalf("empty upsert: %v %v", set, err)
			}
			for _, op := range []string{"insert", "update", "upsert"} {
				v, set, err := CellToValue(f, "#N/A", op)
				if err != nil || !set || v != nil {
					t.Fatalf("#N/A %s: %v %v %v", op, v, set, err)
				}
			}
		})
	}
}

func TestCellToValueParsing(t *testing.T) {
	cases := []struct {
		field, cell string
		want        any
		code        string
	}{
		{"Text", " keep ", " keep ", ""},
		{"Number", "1e3", json.Number("1000"), ""},
		{"Number", "-5.25", json.Number("-5.25"), ""},
		{"Number", "abc", nil, "INVALID_FIELD"},
		{"Number", "1" + strings.Repeat("0", 30), nil, "NUMBER_OUTSIDE_VALID_RANGE"},
		{"Int", "42", json.Number("42"), ""},
		{"Date", "1990-02-03", "1990-02-03", ""},
		{"Date", "1/2/1990", nil, "INVALID_FIELD"},
		{"DateTime", "2026-12-09T08:37:55.000Z", "2026-12-09T08:37:55.000Z", ""},
		{"DateTime", "2026-12-09T08:37:55+0100", "2026-12-09T07:37:55.000Z", ""},
		{"DateTime", "yesterday", nil, "INVALID_FIELD"},
		{"Checkbox", "true", true, ""},
		{"Checkbox", "FALSE", false, ""},
		{"Checkbox", "1", true, ""},
		{"Checkbox", "0", false, ""},
		{"Checkbox", "yes", nil, "INVALID_FIELD"},
		{"Picklist", "Customer", "Customer", ""},
		{"Lookup", "0015g00000Ab081EAA", "0015g00000Ab081EAA", ""},
	}
	for _, c := range cases {
		v, set, err := CellToValue(cellFields[c.field], c.cell, "insert")
		if c.code != "" {
			if err == nil || err.Code != c.code {
				t.Errorf("%s %q: err %v", c.field, c.cell, err)
			}
			continue
		}
		if err != nil || !set || !reflect.DeepEqual(v, c.want) {
			t.Errorf("%s %q: %#v %v %v, want %#v", c.field, c.cell, v, set, err, c.want)
		}
	}
	// Observed texts (D32 result files).
	_, _, err := CellToValue(cellFields["Date"], "1/2/1990", "insert")
	if want := "Failed to deserialize field. Due to, '1/2/1990' is not a valid value for the type xsd:date"; err.Message != want || err.Fields[0] != "F__c" {
		t.Errorf("date message %q %v", err.Message, err.Fields)
	}
	_, _, err = CellToValue(cellFields["Checkbox"], "yes", "insert")
	if want := "Failed to deserialize field. Due to, 'yes' is not valid for type xsd:boolean, should be '0', '1', 'true' or 'false'"; err.Message != want {
		t.Errorf("boolean message %q", err.Message)
	}
}

// TestValueToCell checks the export formats of query-results.csv and
// query-results-contact.csv.
func TestValueToCell(t *testing.T) {
	cases := []struct {
		field string
		in    any
		want  string
	}{
		{"Text", nil, ""},
		{"Text", "multi\nline", "multi\nline"},
		{"Number", "1000.00", "1000.0"},
		{"Number", json.Number("1000"), "1000.0"},
		{"Number", "-5.25", "-5.25"},
		{"Number", "1234567.50", "1234567.5"},
		{"Number", "0.00", "0.0"},
		{"Number", "-0.50", "-0.5"},
		{"Number", "-0.00", "0.0"},
		{"Number", float64(1000), "1000.0"},
		{"Currency", "7", "7.0"},
		{"Int", "42", "42"},
		{"Int", int64(0), "0"},
		{"Int", "7.00", "7"},
		{"Checkbox", false, "false"},
		{"Checkbox", true, "true"},
		{"Date", "1990-02-03", "1990-02-03"},
		{"DateTime", "2026-12-09T08:37:55.000+0000", "2026-12-09T08:37:55.000Z"},
		{"DateTime", "2026-12-09T08:37:55Z", "2026-12-09T08:37:55.000Z"},
		{"Picklist", "Customer", "Customer"},
	}
	for _, c := range cases {
		if got := ValueToCell(cellFields[c.field], c.in); got != c.want {
			t.Errorf("%s %#v: %q, want %q", c.field, c.in, got, c.want)
		}
	}
}

// TestValueToCellFixture reads query-results.csv and checks each cell is a
// fixed point of the conversion for its column's type.
func TestValueToCellFixture(t *testing.T) {
	h, rows, err := parse(t, string(readFixture(t, "query-results.csv")), ',', "LF")
	if err != nil || len(rows) != 4 {
		t.Fatal(err, len(rows))
	}
	kinds := map[string]string{"AnnualRevenue": "Number", "NumberOfEmployees": "Int", "IsDeleted": "Checkbox",
		"CreatedDate": "DateTime", "LastModifiedDate": "DateTime", "Name": "Text", "Description": "Text", "Type": "Picklist"}
	for _, r := range rows {
		for i, name := range h {
			k, ok := kinds[name]
			if !ok || r.Cells[i] == "" {
				continue
			}
			f := cellFields[k]
			v, set, cerr := CellToValue(f, r.Cells[i], "insert")
			if cerr != nil || !set {
				t.Fatalf("%s %q: %v", name, r.Cells[i], cerr)
			}
			if got := ValueToCell(f, v); got != r.Cells[i] {
				t.Errorf("%s: %q -> %q", name, r.Cells[i], got)
			}
		}
	}
}

// TestSuccessEcho reproduces results-values.csv (D32-12): the success file
// shows converted values, not the uploaded text.
func TestSuccessEcho(t *testing.T) {
	f := cellFields["Number"]
	v, _, _ := CellToValue(f, "1e3", "insert")
	if got := ValueToCell(f, v); got != "1000.0" {
		t.Fatalf("1e3 -> %q", got)
	}
	v, set, _ := CellToValue(f, "#N/A", "insert")
	if got := ValueToCell(f, v); got != "" || !set {
		t.Fatalf("#N/A -> %q", got)
	}
}
