package soql

import (
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
)

// binRetention is how long a deleted row stays readable through queryAll.
const binRetention = "15 days"

// sourceFor is the base object's source: its live rows, plus the recycle bin's
// rows of the last 15 days when the query reads all rows. Setup objects have
// no bin, so queryAll on them is the plain query. Parent paths and child
// subqueries always read live rows (gap G30-08). spec: queryall-01
func sourceFor(o metadata.Object, includeDeleted bool) string {
	if !includeDeleted || !metadata.Recyclable(o) || o.Name == "Profile" {
		return source(o)
	}
	seen := map[string]bool{}
	var cols []string
	for _, c := range append([]string{"tenant_id", "id"}, fieldColumns(o)...) {
		if c != "" && !seen[c] {
			seen[c] = true
			cols = append(cols, pgx.Identifier{c}.Sanitize())
		}
	}
	list := strings.Join(cols, ",")
	return "(SELECT " + list + " FROM " + o.TableSQL() +
		" UNION ALL SELECT " + list + " FROM " + metadata.BinTableSQL(o) +
		" WHERE deleted_date > now() - interval '" + binRetention + "')"
}

func fieldColumns(o metadata.Object) []string {
	out := make([]string, 0, len(o.Fields))
	for _, f := range o.Fields {
		out = append(out, f.Column)
	}
	return out
}
