package soql

import (
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
)

// Recently viewed sources (Plan 58). LastViewedDate and LastReferencedDate
// are the running user's row in sc_ui.recent_views; RecentlyViewed is that
// user's recent records across objects. Neither is stored on the record.

// source is what the query reads o's live rows from.
func (c *compiler) source(o metadata.Object) string { return c.sourceFor(o, false) }

// sourceFor is o's source, with the recycle bin's rows when includeDeleted.
func (c *compiler) sourceFor(o metadata.Object, includeDeleted bool) string {
	if strings.EqualFold(o.Name, metadata.RecentlyViewedObject) {
		return c.recentlyViewed()
	}
	if metadata.IsFlowView(o.Name) {
		return flowViewSource(o.Name)
	}
	base := tableSourceFor(o, includeDeleted)
	if hasViewDates(o) {
		// The join key is the primary key of recent_views, so the database drops
		// the join from a query that reads neither date.
		base = "(SELECT sc_t.*,sc_v.viewed_at AS " + metadata.ViewedColumn + ",sc_v.viewed_at AS " + metadata.ReferencedColumn +
			" FROM " + base + " sc_t LEFT JOIN sc_ui.recent_views sc_v ON sc_v.tenant_id=sc_t.tenant_id AND sc_v.user_id=" + c.viewer() +
			" AND sc_v.record_id=sc_t.id)"
	}
	if hasFormulas(o) {
		base = c.formulaSource(o, base)
	}
	return base
}

func hasViewDates(o metadata.Object) bool {
	for _, f := range o.Fields {
		if metadata.IsViewDateField(f.Name) {
			return true
		}
	}
	return false
}

// viewer is the parameter for the running user, or NULL for a query compiled
// without one: its view dates are all null.
func (c *compiler) viewer() string {
	if c.access == nil {
		return "NULL::varchar"
	}
	return "$" + itoa(c.addArg(c.access.User)) + "::varchar"
}

// recentlyViewed is one row per record the running user viewed and can still
// read: each object contributes its rows under the sharing predicate of any
// other query, and only if the user may read the object and its Name.
func (c *compiler) recentlyViewed() string {
	var parts []string
	if c.access != nil && c.access.Catalog != nil {
		p := *c.access
		for _, o := range c.access.Catalog.Objects {
			if !metadata.HasViewDates(o) || !p.Perms.Object(o.Name).Read {
				continue
			}
			name, err := policy.Field(p, o.Name, "Name")
			if err != nil || name.Column == "" {
				continue
			}
			cols := []string{"sc_v.tenant_id", "sc_v.record_id AS id", "sc_t." + pgx.Identifier{name.Column}.Sanitize() + "::text AS name",
				"$" + itoa(c.addArg(o.Name)) + "::text AS type"}
			for _, person := range metadata.RecentlyViewedPersonFields {
				value := "NULL::text"
				if f, err := policy.Field(p, o.Name, person); err == nil && f.Column != "" && !f.Kind().Reference() {
					value = "sc_t." + pgx.Identifier{f.Column}.Sanitize() + "::text"
				}
				cols = append(cols, value+" AS "+personColumn(person))
			}
			cols = append(cols, "sc_v.viewed_at AS "+metadata.ViewedColumn, "sc_v.viewed_at AS "+metadata.ReferencedColumn)
			part := "SELECT " + strings.Join(cols, ",") + " FROM sc_ui.recent_views sc_v JOIN " + o.TableSQL() +
				" sc_t ON sc_t.tenant_id=sc_v.tenant_id AND sc_t.id=sc_v.record_id WHERE sc_v.user_id=" + c.viewer() +
				" AND sc_v.object_id=$" + itoa(c.addArg(o.ID))
			parts = append(parts, part+c.shareAnd("sc_t", o))
		}
	}
	if len(parts) == 0 {
		cols := []string{"NULL::text AS tenant_id", "NULL::varchar AS id", "NULL::text AS name", "NULL::text AS type"}
		for _, person := range metadata.RecentlyViewedPersonFields {
			cols = append(cols, "NULL::text AS "+personColumn(person))
		}
		cols = append(cols, "NULL::timestamptz AS "+metadata.ViewedColumn, "NULL::timestamptz AS "+metadata.ReferencedColumn)
		return "(SELECT " + strings.Join(cols, ",") + " WHERE false)"
	}
	return "(" + strings.Join(parts, " UNION ALL ") + ")"
}

// personColumn is the RecentlyViewed column of a person field.
func personColumn(name string) string {
	for _, f := range metadata.RecentlyViewedFields() {
		if f.Name == name {
			return pgx.Identifier{f.Column}.Sanitize()
		}
	}
	return pgx.Identifier{strings.ToLower(name)}.Sanitize()
}
