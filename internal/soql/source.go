package soql

import (
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
)

// tableSource is what a query reads an object's rows from: its table or, for
// Profile, the table together with the Permissions* columns of the permission
// set the profile owns. Those are stored only there. Profile keeps its table
// in the catalog, because lookups to it need a foreign key target.
func tableSource(o metadata.Object) string {
	if o.Name != "Profile" {
		return o.TableSQL()
	}
	columns := "pr.*"
	for _, f := range o.Fields {
		if strings.HasPrefix(f.Name, "Permissions") {
			columns += ",ps." + pgx.Identifier{f.Column}.Sanitize()
		}
	}
	return "(SELECT " + columns + " FROM " + o.TableSQL() + " pr LEFT JOIN sc_setup.permission_sets ps ON ps.tenant_id=pr.tenant_id AND ps.id=pr.permission_set_id)"
}
