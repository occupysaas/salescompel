// Package recentviews stores the per-user recent record state shared by
// record queries, REST recent items and built-in list views.
package recentviews

import (
	"context"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/search"
)

// RecordViews requires the query's tenant-scoped transaction. It serializes
// writes per user/object so concurrent insert/prune pairs cannot exceed the cap.
func RecordViews(ctx context.Context, db search.DB, tenant, user, objectID string, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	if _, err := db.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended(json_build_array($1::text,$2::text,$3::text)::text,0))", tenant, user, objectID); err != nil {
		return err
	}
	if _, err := db.Exec(ctx, `INSERT INTO sc_ui.recent_views(tenant_id,user_id,object_id,record_id,viewed_at)
		SELECT $1,$2,$3,id,clock_timestamp() FROM (SELECT DISTINCT unnest($4::text[]) AS id) ids
		ON CONFLICT(tenant_id,user_id,record_id) DO UPDATE SET viewed_at=clock_timestamp()`, tenant, user, objectID, ids); err != nil {
		return err
	}
	_, err := db.Exec(ctx, `DELETE FROM sc_ui.recent_views WHERE tenant_id=$1 AND user_id=$2 AND object_id=$3
		AND record_id IN (SELECT record_id FROM sc_ui.recent_views
		WHERE tenant_id=$1 AND user_id=$2 AND object_id=$3 ORDER BY viewed_at DESC,record_id OFFSET 200)`, tenant, user, objectID)
	return err
}

// RecordTouch records that user created or changed one record (Plan 58,
// D58-03). Unlike RecordViews it takes no lock that lasts to the end of the
// transaction: a write transaction may touch several objects in any order,
// and two of them holding per-object locks could deadlock. The prune skips
// rows another transaction is pruning, so the cap of 200 can be passed for
// a moment; the next view or write brings it back.
func RecordTouch(ctx context.Context, db search.DB, tenant, user, objectID, id string) error {
	if _, err := db.Exec(ctx, `INSERT INTO sc_ui.recent_views(tenant_id,user_id,object_id,record_id,viewed_at)
		VALUES($1,$2,$3,$4,clock_timestamp())
		ON CONFLICT(tenant_id,user_id,record_id) DO UPDATE SET viewed_at=clock_timestamp()`, tenant, user, objectID, id); err != nil {
		return err
	}
	// The rows past the cap are chosen without a lock, and only they are
	// locked: FOR UPDATE beside OFFSET would lock the 200 kept rows too,
	// since Postgres applies the lock below the OFFSET, and two writes of one
	// user could then deadlock on each other's kept rows. Each step is
	// materialized, so the OFFSET scan runs once per prune.
	_, err := db.Exec(ctx, `WITH stale AS MATERIALIZED (
		SELECT record_id FROM sc_ui.recent_views WHERE tenant_id=$1 AND user_id=$2 AND object_id=$3
		ORDER BY viewed_at DESC,record_id OFFSET 200
	), locked AS MATERIALIZED (
		SELECT v.record_id FROM sc_ui.recent_views v JOIN stale USING (record_id)
		WHERE v.tenant_id=$1 AND v.user_id=$2 FOR UPDATE OF v SKIP LOCKED
	) DELETE FROM sc_ui.recent_views r USING locked
		WHERE r.tenant_id=$1 AND r.user_id=$2 AND r.record_id=locked.record_id`, tenant, user, objectID)
	return err
}

// IDs lists the user's recent record ids of one object, newest first, at most
// limit of them. It reads only what the store keeps; whether the user may
// still read each record is the caller's query to decide. Callers pass the
// principal's own user: one user's recent ids are never another's to read.
func IDs(ctx context.Context, db search.DB, tenant, user, objectID string, limit int) ([]string, error) {
	rows, err := db.Query(ctx, `SELECT record_id FROM sc_ui.recent_views WHERE tenant_id=$1 AND user_id=$2 AND object_id=$3
		ORDER BY viewed_at DESC,record_id LIMIT $4`, tenant, user, objectID, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}
