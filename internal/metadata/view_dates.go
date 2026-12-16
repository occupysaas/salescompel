package metadata

import (
	"strings"

	"salescompel/internal/fieldtype"
)

// Recently viewed (Plan 58). LastViewedDate and LastReferencedDate are per
// user: no table stores them. Queries read them from sc_ui.recent_views
// (internal/soql/source_views.go), and the catalog adds them when it loads,
// so no stored definition, table or migration carries them. RecentlyViewed
// is added the same way; its rows are the running user's recent records.

// RecentlyViewedObject is the API name of the recently viewed list.
const RecentlyViewedObject = "RecentlyViewed"

// View date columns exist only in a query's source.
const (
	ViewedColumn     = "last_viewed_date"
	ReferencedColumn = "last_referenced_date"
)

// IsViewDateField reports LastViewedDate and LastReferencedDate.
func IsViewDateField(name string) bool {
	switch strings.ToLower(name) {
	case "lastvieweddate", "lastreferenceddate":
		return true
	}
	return false
}

// ViewDateFields are LastViewedDate and LastReferencedDate: read-only,
// nillable, filterable and sortable (D58-02).
func ViewDateFields() []Field {
	stamp := func(name, label, column string) Field {
		return Complete(setupField(name, label, column, fieldtype.DateTime, 0, true, false))
	}
	return []Field{
		stamp("LastViewedDate", "Last Viewed Date", ViewedColumn),
		stamp("LastReferencedDate", "Last Referenced Date", ReferencedColumn),
	}
}

// HasViewDates reports an object whose records carry the view dates: a
// searchable record object, the ones GET recent serves (D58-01). Neither
// RecentlyViewed nor the flow views are.
func HasViewDates(o Object) bool {
	return o.Searchable && o.Schema != SetupSchema && !strings.EqualFold(o.Name, RecentlyViewedObject) && !IsFlowView(o.Name)
}

// RecentlyViewedFields lists the RecentlyViewed fields. The person fields
// hold a value where the viewed record's object has a field of that name.
func RecentlyViewedFields() []Field {
	text := func(name, label, column string, k fieldtype.Kind, length int) Field {
		return Complete(setupField(name, label, column, k, length, true, false))
	}
	name := text("Name", "Name", "name", fieldtype.Text, 255)
	name.NameField = true
	out := []Field{
		Complete(Field{Name: "Id", Label: "Recently Viewed ID", Column: "id", Options: Options{Kind: fieldtype.Id}}),
		name,
		text("Type", "Type", "type", fieldtype.Text, 80),
		text("FirstName", "First Name", "first_name", fieldtype.Text, 255),
		text("LastName", "Last Name", "last_name", fieldtype.Text, 255),
		text("Email", "Email", "email", fieldtype.Email, 80),
		text("Phone", "Phone", "phone", fieldtype.Phone, 40),
		text("Title", "Title", "title", fieldtype.Text, 128),
	}
	return append(out, ViewDateFields()...)
}

// RecentlyViewedPersonFields are the RecentlyViewed fields copied from the
// viewed record when its object has them.
var RecentlyViewedPersonFields = []string{"FirstName", "LastName", "Email", "Phone", "Title"}

// addRecentViews gives the loaded catalog the view dates and RecentlyViewed.
func addRecentViews(s *Snapshot) {
	for i := range s.Objects {
		o := &s.Objects[i]
		if !HasViewDates(*o) {
			continue
		}
		has := false
		for _, f := range o.Fields {
			has = has || IsViewDateField(f.Name)
		}
		if !has {
			o.Fields = append(o.Fields, ViewDateFields()...)
		}
	}
	if _, err := s.Object(RecentlyViewedObject); err == nil {
		return
	}
	s.Objects = append(s.Objects, Object{
		ID: "recently-viewed", Tenant: s.Tenant, Name: RecentlyViewedObject, Label: "Recently Viewed", PluralLabel: "Recently Viewed",
		Standard: true, Queryable: true, Schema: "sc_ui", Table: "recent_views", Fields: RecentlyViewedFields(),
	})
}
