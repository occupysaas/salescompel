package platform

import (
	"context"
	"testing"

	"salescompel/internal/recentviews"
)

// A write's prune locks only the rows past the cap (review of #82): with the
// kept rows locked too, two writes of one user deadlocked on each other's
// recent items. While the touch is uncommitted, another transaction can
// still lock a kept row; NOWAIT fails at once if the prune holds it.
func TestRecentTouchLocksOnlyPrunedRows(t *testing.T) {
	f := newReadFixture(t)
	ctx := context.Background()
	var objectID string
	if e := f.s.pool.QueryRow(ctx, `SELECT id FROM sc_catalog.objects WHERE tenant_id=$1 AND api_name='Account'`, f.tenant).Scan(&objectID); e != nil {
		t.Fatal(e)
	}
	if _, e := f.s.pool.Exec(ctx, `INSERT INTO sc_ui.recent_views(tenant_id,user_id,object_id,record_id,viewed_at)
		SELECT $1,$2,$3,'001'||lpad(n::text,15,'0'),now() - n * interval '1 second' FROM generate_series(1,205) n`, f.tenant, f.user, objectID); e != nil {
		t.Fatal(e)
	}
	touch, e := f.s.pool.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer touch.Rollback(ctx)
	if e = recentviews.RecordTouch(ctx, touch, f.tenant, f.user, objectID, "001TOUCHED0000000"); e != nil {
		t.Fatal(e)
	}
	other, e := f.s.pool.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer other.Rollback(ctx)
	kept := "001" + "000000000000001" // the most recent of the seeded rows
	if _, e = other.Exec(ctx, `SELECT 1 FROM sc_ui.recent_views WHERE tenant_id=$1 AND user_id=$2 AND record_id=$3 FOR UPDATE NOWAIT`, f.tenant, f.user, kept); e != nil {
		t.Fatal("the prune locked a kept row:", e)
	}
	if e = other.Rollback(ctx); e != nil {
		t.Fatal(e)
	}
	if e = touch.Commit(ctx); e != nil {
		t.Fatal(e)
	}
	var n int
	if e = f.s.pool.QueryRow(ctx, `SELECT count(*) FROM sc_ui.recent_views WHERE tenant_id=$1 AND user_id=$2 AND object_id=$3`, f.tenant, f.user, objectID).Scan(&n); e != nil || n != 200 {
		t.Fatalf("kept %d rows: %v", n, e)
	}
}
