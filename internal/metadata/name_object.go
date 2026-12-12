package metadata

import (
	"strings"

	"salescompel/internal/fieldtype"
)

// NameObject describes the fields available after a polymorphic activity or note lookup.
func NameObject(via Field) Object {
	o := Object{Name: "Name", Label: "Name"}
	add := func(name string, k fieldtype.Kind) {
		o.Fields = append(o.Fields, Complete(Field{Name: name, Column: strings.ToLower(name), Nillable: true, Options: Options{Kind: k}}))
	}
	add("Id", fieldtype.Id)
	add("Name", fieldtype.Text)
	typ := Complete(Field{Name: "Type", Column: "type", Options: Options{Kind: fieldtype.Picklist}})
	for _, target := range via.ReferenceTo {
		typ.PicklistValues = append(typ.PicklistValues, PicklistValue{Value: target, Label: target, Active: true})
	}
	o.Fields = append(o.Fields, typ)
	if via.Name == "WhoId" {
		add("FirstName", fieldtype.Text)
		add("LastName", fieldtype.Text)
		add("Email", fieldtype.Email)
		add("Phone", fieldtype.Phone)
		add("Title", fieldtype.Text)
	}
	return o
}
