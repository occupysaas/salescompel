package metadata

import "salescompel/internal/fieldtype"

// QuoteObjects defines the opportunity-controlled quote and its lines.
func QuoteObjects() []Object {
	id := Field{Name: "Id", Column: "id", Options: Options{Kind: fieldtype.Id}}
	name := setupField("Name", "Quote Name", "name", fieldtype.Text, 255, false, true)
	name.NameField = true
	status := std("Status", "Status", "status", fieldtype.Picklist, 255)
	status.PicklistValues = picklist("Draft", "Needs Review", "In Review", "Approved", "Rejected", "Presented", "Accepted", "Denied")
	status.PicklistValues[0].DefaultValue = true
	status.DefaultValue = "Draft"
	number := func(name, label, column string) Field {
		f := setupField(name, label, column, fieldtype.AutoNumber, 30, false, false)
		f.Options.DisplayFormat, f.Options.StartingNumber = "{00000000}", 1
		return f
	}
	decimal := func(name, label, column string, k fieldtype.Kind, precision int, nullable, edit bool) Field {
		f := setupField(name, label, column, k, 0, nullable, edit)
		f.Precision, f.Scale = precision, 2
		return f
	}
	money := func(name, label, column string, edit bool) Field {
		return decimal(name, label, column, fieldtype.Currency, 18, true, edit)
	}
	integer := func(name, label, column string, edit bool) Field {
		f := setupField(name, label, column, fieldtype.Number, 0, true, edit)
		f.Type, f.Digits = "int", 9
		return f
	}
	quote := []Field{id, name,
		setupLookup("OpportunityId", "Opportunity ID", "opportunity_id", "Opportunity", "Opportunity", "Quotes", "Cascade", false, true, false),
		setupLookup("AccountId", "Account ID", "account_id", "Account", "Account", "Quotes", "SetNull", true, false, false),
		setupLookup("Pricebook2Id", "Price Book ID", "pricebook2_id", "Pricebook2", "Pricebook2", "Quotes", "Restrict", true, true, true),
		setupLookup("ContactId", "Contact ID", "contact_id", "Contact", "Contact", "Quotes", "SetNull", true, true, true),
		status, std("ExpirationDate", "Expiration Date", "expiration_date", fieldtype.Date, 0),
		std("Description", "Description", "description", fieldtype.LongTextArea, 32000),
		std("Email", "Email", "email", fieldtype.Email, 80), std("Phone", "Phone", "phone", fieldtype.Phone, 40), std("Fax", "Fax", "fax", fieldtype.Phone, 40),
		number("QuoteNumber", "Quote Number", "quote_number"), setupField("IsSyncing", "Syncing", "is_syncing", fieldtype.Checkbox, 0, false, false),
		integer("LineItemCount", "Line Item Count", "line_item_count", false),
		money("Tax", "Tax", "tax", true), money("ShippingHandling", "Shipping and Handling", "shipping_handling", true),
		money("Subtotal", "Subtotal", "subtotal", false), decimal("Discount", "Discount", "discount", fieldtype.Percent, 5, true, false),
		money("TotalPrice", "Total Price", "total_price", false), money("GrandTotal", "Grand Total", "grand_total", false),
	}
	for _, a := range []struct{ prefix, label, col string }{{"Billing", "Billing", "billing"}, {"Shipping", "Shipping", "shipping"}, {"QuoteTo", "Quote To", "quote_to"}, {"Additional", "Additional", "additional"}} {
		quote = append(quote, std(a.prefix+"Name", a.label+" Name", a.col+"_name", fieldtype.Text, 255))
		quote = append(quote, address(a.prefix, a.label, a.col)...)
	}
	lines := []Field{id,
		setupLookup("QuoteId", "Quote ID", "quote_id", "Quote", "Quote", "QuoteLineItems", "Cascade", false, true, false),
		setupLookup("PricebookEntryId", "Price Book Entry ID", "pricebook_entry_id", "PricebookEntry", "PricebookEntry", "QuoteLineItems", "Restrict", false, true, false),
		setupLookup("Product2Id", "Product ID", "product2_id", "Product2", "Product2", "QuoteLineItems", "Restrict", true, false, false),
		setupLookup("OpportunityLineItemId", "Opportunity Line Item ID", "opportunity_line_item_id", "OpportunityLineItem", "OpportunityLineItem", "", "SetNull", true, false, false),
		decimal("Quantity", "Quantity", "quantity", fieldtype.Number, 12, false, true), decimal("UnitPrice", "Sales Price", "unit_price", fieldtype.Currency, 18, false, true),
		money("ListPrice", "List Price", "list_price", false), decimal("Discount", "Discount", "discount", fieldtype.Percent, 5, true, true),
		money("Subtotal", "Subtotal", "subtotal", false), money("TotalPrice", "Total Price", "total_price", false),
		std("Description", "Line Description", "description", fieldtype.Text, 255), std("ServiceDate", "Date", "service_date", fieldtype.Date, 0),
		integer("SortOrder", "Sort Order", "sort_order", true), number("LineNumber", "Line Number", "line_number"),
	}
	objects := []Object{{Name: "Quote", Label: "Quote", PluralLabel: "Quotes", Table: "quotes", Prefix: "0Q0", Searchable: true, Fields: quote}, {Name: "QuoteLineItem", Label: "Quote Line Item", PluralLabel: "Quote Line Items", Table: "quote_line_items", Prefix: "0QL", Fields: lines}}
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
