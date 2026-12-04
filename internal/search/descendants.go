package search

import (
	"context"
	"github.com/jackc/pgx/v5"
	"salescompel/internal/fieldtype"
	"salescompel/internal/metadata"
	"strings"
)

// Descendants includes the root and traverses master-detail relationships even
// through non-searchable objects. The visited set handles self references.
func Descendants(ctx context.Context, db DB, tenant string, snap metadata.Snapshot, o metadata.Object, id string) ([]string, error) {
	type node struct {
		o  metadata.Object
		id string
	}
	queue := []node{{o, id}}
	seen := map[string]bool{}
	ids := []string{}
	for len(queue) > 0 {
		n := queue[0]
		queue = queue[1:]
		key := n.o.ID + ":" + n.id
		if seen[key] {
			continue
		}
		// Lock before looking for children: FK inserts take KEY SHARE on the
		// parent, so no new child can arrive after its descendants were collected.
		var locked string
		if e := db.QueryRow(ctx, "SELECT id FROM "+n.o.TableSQL()+" WHERE tenant_id=$1 AND id=$2 FOR UPDATE", tenant, n.id).Scan(&locked); e != nil {
			return nil, e
		}
		seen[key] = true
		ids = append(ids, n.id)
		for _, child := range snap.Objects {
			for _, f := range child.Fields {
				if f.Kind() != fieldtype.MasterDetail {
					continue
				}
				matches := false
				for _, ref := range f.ReferenceTo {
					matches = matches || strings.EqualFold(ref, n.o.Name)
				}
				if !matches {
					continue
				}
				rows, e := db.Query(ctx, "SELECT id FROM "+child.TableSQL()+" WHERE tenant_id=$1 AND "+pgx.Identifier{f.Column}.Sanitize()+"=$2 FOR UPDATE", tenant, n.id)
				if e != nil {
					return nil, e
				}
				found, e := pgx.CollectRows(rows, pgx.RowTo[string])
				if e != nil {
					return nil, e
				}
				for _, rid := range found {
					queue = append(queue, node{child, rid})
				}
			}
		}
	}
	return ids, nil
}
