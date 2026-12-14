package soql

import (
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
)

// polySource projects each readable target into the same set of Name columns.
// Apply target sharing before the outer join so projection and predicates
// both see a missing parent when the target row is private.
// The join is lateral: tenant and ref are the referring row's columns, and
// each branch compares them itself. PostgreSQL can't push a join condition
// into branches that have a WHERE, and would read each target in full. A
// branch whose prefix isn't ref's is skipped without a lookup.
func (c *compiler) polySource(via metadata.Field, tenant, ref string) string {
	fields := metadata.NameObject(via).Fields
	var branches []string
	for _, name := range via.ReferenceTo {
		if c.access == nil || c.access.Catalog == nil {
			break
		}
		obj, err := c.access.Catalog.Object(name)
		if err != nil || !c.access.Perms.Object(name).Read {
			continue
		}
		cols := []string{"t.tenant_id"}
		for _, f := range fields {
			expr := c.polyColumn(obj, f.Name)
			cols = append(cols, expr+" AS "+pgx.Identifier{f.Column}.Sanitize())
		}
		where := "left(" + ref + ",3)=$" + itoa(c.addArg(obj.Prefix)) + " AND t.tenant_id=" + tenant + " AND t.id=" + ref + c.shareAnd("t", obj)
		branches = append(branches, "SELECT "+strings.Join(cols, ",")+" FROM "+c.source(obj)+" t WHERE "+where)
	}
	if len(branches) == 0 {
		cols := []string{"NULL::text AS tenant_id"}
		for _, f := range fields {
			cols = append(cols, "NULL::text AS "+pgx.Identifier{f.Column}.Sanitize())
		}
		return "(SELECT " + strings.Join(cols, ",") + " WHERE FALSE)"
	}
	return "(" + strings.Join(branches, " UNION ALL ") + ")"
}

func (c *compiler) polyColumn(obj metadata.Object, name string) string {
	switch name {
	case "Id":
		return "t.id"
	case "Type":
		return "$" + itoa(c.addArg(obj.Name)) + "::text"
	}
	for _, f := range obj.Fields {
		if f.Name == name || (name == "Name" && f.NameField) {
			if policy.Allowed(*c.access, obj.Name, f) {
				return "t." + pgx.Identifier{f.Column}.Sanitize()
			}
			break
		}
	}
	return "NULL::text"
}
