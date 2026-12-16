package metadata

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"salescompel/internal/fieldtype"
)

// definitionVersion is the persisted shape of sc_catalog.fields.definition.
const definitionVersion = 2

type storedDefinition struct {
	V       int     `json:"v"`
	Field   Field   `json:"field"`
	Options Options `json:"options"`
}

var defaultLength = map[fieldtype.Kind]int{
	fieldtype.TextArea: 255, fieldtype.Picklist: 255, fieldtype.MultiselectPicklist: 4099, fieldtype.Email: 80,
	fieldtype.Phone: 40, fieldtype.Url: 255, fieldtype.Lookup: 18, fieldtype.MasterDetail: 18, fieldtype.AutoNumber: 30,
}

// Complete derives describe properties that follow from the field's kind,
// so seeds, schema commands and migrations agree.
func Complete(f Field) Field {
	k := f.Options.Kind
	switch {
	case k == fieldtype.Number && f.Type == "int":
		f.SoapType = "xsd:int"
	case k == fieldtype.Text && f.Type == "combobox":
		f.SoapType = k.SoapType()
	default:
		f.Type, f.SoapType = k.DescribeType(), k.SoapType()
	}
	if f.Label == "" {
		f.Label = f.Name
	}
	if f.Length == 0 {
		f.Length = defaultLength[k]
	}
	if f.ReferenceTo == nil {
		f.ReferenceTo = []string{}
	}
	if f.PicklistValues == nil {
		f.PicklistValues = []PicklistValue{}
	}
	f.AutoNumber = k == fieldtype.AutoNumber
	f.Filterable = k.Filterable()
	f.Sortable = k.Sortable()
	f.Groupable = k.Filterable() && !k.Numeric() && k != fieldtype.DateTime && k != fieldtype.TextArea
	f.CascadeDelete = k.Reference() && f.Options.DeleteBehavior == "Cascade"
	f.RestrictedDelete = k.Reference() && f.Options.DeleteBehavior == "Restrict"
	f.DefaultedOnCreate = defaultedOnCreate(f)
	return f
}

// defaultedOnCreate derives describe's defaultedOnCreate. AuditFields mark
// the server-set audit fields defaulted on create (D30-07); completing them
// again keeps that.
func defaultedOnCreate(f Field) bool {
	k := f.Options.Kind
	return k == fieldtype.Checkbox || k == fieldtype.AutoNumber || f.DefaultValue != nil || f.DefaultValueFormula != nil || f.DefaultedOnCreate && IsAuditField(f.Name) && !f.Createable
}

// EncodeDefinition writes the persisted definition shape.
func EncodeDefinition(f Field) ([]byte, error) {
	if !f.Options.Kind.Active() {
		return nil, fmt.Errorf("field %s: inactive kind %q", f.Name, f.Options.Kind)
	}
	return json.Marshal(storedDefinition{V: definitionVersion, Field: f, Options: f.Options})
}

// DecodeDefinition strictly reads a persisted definition. Unknown keys,
// other versions, inactive kinds and kind/type mismatches are rejected.
func DecodeDefinition(raw []byte) (Field, error) {
	var d storedDefinition
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if e := dec.Decode(&d); e != nil {
		return Field{}, e
	}
	if d.V != definitionVersion {
		return Field{}, errors.New("unsupported definition version")
	}
	k := d.Options.Kind
	if !k.Active() {
		return Field{}, errors.New("unsupported active field type")
	}
	want := k.DescribeType()
	if k == fieldtype.Number && d.Field.Type == "int" {
		want = "int"
	}
	if k == fieldtype.Text && d.Field.Type == "combobox" {
		want = "combobox"
	}
	if d.Field.Type != want {
		return Field{}, errors.New("field type does not match its kind")
	}
	if s := d.Options.Summary; s != nil {
		for _, item := range s.Filters {
			if item.ValueField != "" {
				return Field{}, errors.New("roll-up filter compares with another field")
			}
		}
	}
	f := d.Field
	f.Options = d.Options
	return f, nil
}
