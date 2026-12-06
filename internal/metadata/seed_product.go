package metadata

import (
	"context"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/fieldtype"
	"salescompel/internal/recordid"
)

// ProductObjects is the D39-01 subset: products, price books, their entries
// and the opportunity line items. None of them has an owner.
func ProductObjects() []Object {
	id := Field{Name: "Id", Column: "id", Options: Options{Kind: fieldtype.Id}}
	name := func(label string, length int, edit bool) Field {
		f := setupField("Name", label, "name", fieldtype.Text, length, false, edit)
		f.NameField = true
		return f
	}
	money := func(name, label, column string, edit bool) Field {
		f := setupField(name, label, column, fieldtype.Currency, 0, true, edit)
		f.Precision, f.Scale = 18, 2
		return f
	}
	unit := std("QuantityUnitOfMeasure", "Quantity Unit Of Measure", "quantity_unit_of_measure", fieldtype.Picklist, 255)
	unit.PicklistValues = picklist("Each")
	product := []Field{id, name("Product Name", 255, true),
		std("ProductCode", "Product Code", "product_code", fieldtype.Text, 255),
		std("Description", "Product Description", "description", fieldtype.LongTextArea, 4000),
		setupField("IsActive", "Active", "is_active", fieldtype.Checkbox, 0, false, true),
		std("Family", "Product Family", "family", fieldtype.Picklist, 255),
		std("StockKeepingUnit", "Product SKU", "stock_keeping_unit", fieldtype.Text, 180), unit,
	}
	pricebook := []Field{id, name("Price Book Name", 255, true),
		std("Description", "Description", "description", fieldtype.Text, 255),
		setupField("IsActive", "Active", "is_active", fieldtype.Checkbox, 0, false, true),
		setupField("IsStandard", "Is Standard Price Book", "is_standard", fieldtype.Checkbox, 0, false, false),
	}
	entry := []Field{id,
		setupLookup("Pricebook2Id", "Price Book ID", "pricebook2_id", "Pricebook2", "Pricebook2", "PricebookEntries", "Cascade", false, true, false),
		setupLookup("Product2Id", "Product ID", "product2_id", "Product2", "Product2", "PricebookEntries", "Cascade", false, true, false),
		money("UnitPrice", "List Price", "unit_price", true),
		setupField("IsActive", "Active", "is_active", fieldtype.Checkbox, 0, false, true),
		setupField("UseStandardPrice", "Use Standard Price", "use_standard_price", fieldtype.Checkbox, 0, false, true),
		name("Product Name", 255, false),
		setupField("ProductCode", "Product Code", "product_code", fieldtype.Text, 255, true, false),
	}
	quantity := setupField("Quantity", "Quantity", "quantity", fieldtype.Number, 0, false, true)
	quantity.Precision, quantity.Scale = 12, 2
	discount := std("Discount", "Discount", "discount", fieldtype.Percent, 0)
	discount.Precision, discount.Scale = 5, 2
	sortOrder := std("SortOrder", "Sort Order", "sort_order", fieldtype.Number, 0)
	sortOrder.Type, sortOrder.Digits = "int", 9
	item := []Field{id,
		setupLookup("OpportunityId", "Opportunity ID", "opportunity_id", "Opportunity", "Opportunity", "OpportunityLineItems", "Cascade", false, true, false),
		setupLookup("PricebookEntryId", "Price Book Entry ID", "pricebook_entry_id", "PricebookEntry", "PricebookEntry", "OpportunityLineItems", "Restrict", false, true, false),
		setupLookup("Product2Id", "Product ID", "product2_id", "Product2", "Product2", "OpportunityLineItems", "Restrict", true, false, false),
		setupField("ProductCode", "Product Code", "product_code", fieldtype.Text, 255, true, false),
		name("Opportunity Product Name", 376, false), quantity,
		money("UnitPrice", "Sales Price", "unit_price", true),
		money("TotalPrice", "Total Price", "total_price", true),
		money("ListPrice", "List Price", "list_price", false), discount,
		std("ServiceDate", "Date", "service_date", fieldtype.Date, 0),
		std("Description", "Line Description", "description", fieldtype.Text, 255), sortOrder,
	}
	objects := []Object{
		{Name: "Product2", Searchable: true, Label: "Product", PluralLabel: "Products", Prefix: "01t", Table: "products", Fields: product},
		{Name: "Pricebook2", Searchable: true, Label: "Price Book", PluralLabel: "Price Books", Prefix: "01s", Table: "pricebooks", Fields: pricebook},
		{Name: "PricebookEntry", Label: "Price Book Entry", PluralLabel: "Price Book Entries", Prefix: "01u", Table: "pricebook_entries", Fields: entry},
		{Name: "OpportunityLineItem", Label: "Opportunity Product", PluralLabel: "Opportunity Products", Prefix: "00k", Table: "opportunity_line_items", Fields: item},
	}
	for i := range objects {
		o := &objects[i]
		o.Schema, o.Standard, o.Queryable = "public", true, true
		o.Createable, o.Updateable, o.Deletable = true, true, true
		for j := range o.Fields {
			o.Fields[j] = Complete(o.Fields[j])
		}
	}
	return objects
}

// seedStandardPricebook gives a new tenant its one standard price book (D39-02).
func seedStandardPricebook(ctx context.Context, tx pgx.Tx, tenant string) error {
	id, e := recordid.New("01s")
	if e != nil {
		return e
	}
	if _, e = tx.Exec(ctx, "INSERT INTO public.pricebooks(id,tenant_id,name,is_active,is_standard) VALUES($1,$2,'Standard Price Book',true,true)", id, tenant); e != nil {
		return e
	}
	// No backfill follows for a new tenant, so the record is indexed here.
	_, e = tx.Exec(ctx, `INSERT INTO sc_search.field_terms(tenant_id,object_id,record_id,field_id,field_class,terms)
		SELECT b.tenant_id,o.id,b.id,f.id,'name',to_tsvector('simple',lower(b.name)) FROM public.pricebooks b
		JOIN sc_catalog.objects o ON o.tenant_id=b.tenant_id AND o.api_name='Pricebook2'
		JOIN sc_catalog.fields f ON f.tenant_id=o.tenant_id AND f.object_id=o.id AND f.api_name='Name' WHERE b.tenant_id=$1 AND b.id=$2`, tenant, id)
	return e
}
