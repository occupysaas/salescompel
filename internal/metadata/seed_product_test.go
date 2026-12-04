package metadata

import (
	"reflect"
	"testing"
)

func TestProductCatalogShape(t *testing.T) {
	// access is "client" (create and update), "create" (create only) or
	// "system" (neither), as in the compatibility record.
	type field struct{ name, access string }
	want := []struct {
		name, label, plural, prefix, table string
		fields                             []field
	}{
		{"Product2", "Product", "Products", "01t", "products", []field{
			{"Id", "system"}, {"Name", "client"}, {"ProductCode", "client"}, {"Description", "client"}, {"IsActive", "client"},
			{"Family", "client"}, {"StockKeepingUnit", "client"}, {"QuantityUnitOfMeasure", "client"}}},
		{"Pricebook2", "Price Book", "Price Books", "01s", "pricebooks", []field{
			{"Id", "system"}, {"Name", "client"}, {"Description", "client"}, {"IsActive", "client"}, {"IsStandard", "system"}}},
		{"PricebookEntry", "Price Book Entry", "Price Book Entries", "01u", "pricebook_entries", []field{
			{"Id", "system"}, {"Pricebook2Id", "create"}, {"Product2Id", "create"}, {"UnitPrice", "client"}, {"IsActive", "client"},
			{"UseStandardPrice", "client"}, {"Name", "system"}, {"ProductCode", "system"}}},
		{"OpportunityLineItem", "Opportunity Product", "Opportunity Products", "00k", "opportunity_line_items", []field{
			{"Id", "system"}, {"OpportunityId", "create"}, {"PricebookEntryId", "create"}, {"Product2Id", "system"}, {"ProductCode", "system"},
			{"Name", "system"}, {"Quantity", "client"}, {"UnitPrice", "client"}, {"TotalPrice", "client"}, {"ListPrice", "system"},
			{"Discount", "client"}, {"ServiceDate", "client"}, {"Description", "client"}, {"SortOrder", "client"}}},
	}
	objects := ProductObjects()
	if len(objects) != len(want) {
		t.Fatalf("%d product objects", len(objects))
	}
	for i, w := range want {
		o := objects[i]
		if o.Name != w.name || o.Label != w.label || o.PluralLabel != w.plural || o.Prefix != w.prefix || o.Schema != "public" || o.Table != w.table ||
			!o.Standard || !o.Queryable || !o.Createable || !o.Updateable || !o.Deletable {
			t.Errorf("object %d = %+v", i, o)
		}
		var got []field
		var names []string
		for _, f := range o.Fields {
			access := "system"
			switch {
			case f.Createable && f.Updateable:
				access = "client"
			case f.Createable:
				access = "create"
			case f.Updateable:
				access = "update"
			}
			got = append(got, field{f.Name, access})
			if f.NameField {
				names = append(names, f.Name)
				if f.Nillable {
					t.Errorf("%s.%s is nillable", o.Name, f.Name)
				}
			}
			if f.Name == "OwnerId" {
				t.Errorf("%s has an owner", o.Name)
			}
		}
		if !reflect.DeepEqual(got, w.fields) {
			t.Errorf("%s fields = %v\nwant %v", o.Name, got, w.fields)
		}
		if !reflect.DeepEqual(names, []string{"Name"}) {
			t.Errorf("%s name fields = %v", o.Name, names)
		}
	}
}
