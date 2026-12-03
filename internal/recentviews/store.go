// Package recentviews stores the per-user recent record state shared by
// record queries, REST recent items and built-in list views.
package recentviews

import (
	"context"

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
