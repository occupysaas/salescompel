package metadata

import (
	"context"
	"salescompel/internal/fieldtype"
	"salescompel/internal/searchindex"
)

// SearchIndexField adapts catalog definitions for the shared indexing core.
// F7 excludes picklists; stored, long and rich text never contribute terms.
func SearchIndexField(o Object, f Field) searchindex.Field {
	out := searchindex.Field{ID: f.ID, Column: f.Column}
	if o.Name == "Quote" {
		if f.Name == "Name" || f.Name == "QuoteNumber" {
			out.Class = searchindex.ClassName
		}
		return out
	}
	if f.Calculated || f.HTMLFormatted || f.Kind().Stored() || f.Kind() == fieldtype.LongTextArea {
		return out
	}
	switch {
	case f.NameField || o.Name == "Contact" && (f.Name == "FirstName" || f.Name == "LastName"):
		out.Class = searchindex.ClassName
	case f.Type == "email":
		out.Class = searchindex.ClassEmail
	case f.Type == "phone":
		out.Class = searchindex.ClassPhone
	case f.Type == "string" || f.Type == "textarea" || f.Type == "url":
		out.Class = searchindex.ClassOther
	}
	return out
}
func SearchIndexObject(o Object) searchindex.Object {
	out := searchindex.Object{ID: o.ID, TableSQL: o.TableSQL()}
	for _, f := range o.Fields {
		v := SearchIndexField(o, f)
		if v.Class != "" {
			out.Fields = append(out.Fields, v)
		}
	}
	return out
}
func indexSearchField(ctx context.Context, db searchindex.DB, tenant string, o Object, f Field) error {
	if !o.Searchable {
		return nil
	}
	return searchindex.IndexField(ctx, db, tenant, SearchIndexObject(o), SearchIndexField(o, f))
}
func dropSearchObject(ctx context.Context, db searchindex.DB, tenant, objectID string) error {
	for _, table := range []string{"sc_search.field_terms", "sc_ui.list_views", "sc_ui.recent_views"} {
		if _, e := db.Exec(ctx, "DELETE FROM "+table+" WHERE tenant_id=$1 AND object_id=$2", tenant, objectID); e != nil {
			return e
		}
	}
	return nil
}
