package search

import (
	"context"
	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
)

// Backfill must run in a tenant transaction. The caller holds the catalog's
// shared advisory lock, so its snapshot and physical columns stay consistent.
func Backfill(ctx context.Context, db DB, tenant string, snap metadata.Snapshot) error {
	// Serialize startup attempts for this tenant, then recheck completion.
	if _, e := db.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,42))", tenant); e != nil {
		return e
	}
	var done bool
	if e := db.QueryRow(ctx, "SELECT EXISTS(SELECT FROM sc_search.backfill WHERE tenant_id=$1)", tenant).Scan(&done); e != nil {
		return e
	}
	if done {
		return nil
	}
	for _, o := range snap.Objects {
		if !o.Searchable {
			continue
		}
		after := ""
		for {
			rows, e := db.Query(ctx, "SELECT id FROM "+o.TableSQL()+" WHERE tenant_id=$1 AND id>$2 ORDER BY id LIMIT 1000", tenant, after)
			if e != nil {
				return e
			}
			ids, e := pgx.CollectRows(rows, pgx.RowTo[string])
			if e != nil {
				return e
			}
			for _, id := range ids {
				if e := SyncRecord(ctx, db, tenant, o, id); e != nil {
					return e
				}
			}
			if len(ids) < 1000 {
				break
			}
			after = ids[len(ids)-1]
		}
	}
	_, e := db.Exec(ctx, "INSERT INTO sc_search.backfill(tenant_id,completed_at) VALUES($1,now())", tenant)
	return e
}
