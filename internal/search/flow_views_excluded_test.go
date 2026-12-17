package search

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"salescompel/internal/metadata"
)

// flowViewDB is a DB for Backfill: no backfill has run, and every record
// query fails the test.
type flowViewDB struct{ queries []string }

type notDoneRow struct{}

func (notDoneRow) Scan(dest ...any) error {
	*dest[0].(*bool) = false
	return nil
}

func (d *flowViewDB) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, nil
}

func (d *flowViewDB) Query(_ context.Context, sql string, _ ...any) (pgx.Rows, error) {
	d.queries = append(d.queries, sql)
	return nil, errors.New("unexpected record query")
}

func (d *flowViewDB) QueryRow(context.Context, string, ...any) pgx.Row { return notDoneRow{} }

// TestFlowViewsNotIndexed: the flow views are not searchable, so no search
// document is ever written for them: not on a record change, not for a new
// field and not in the backfill.
func TestFlowViewsNotIndexed(t *testing.T) {
	ctx := context.Background()
	views := metadata.FlowViews("t")
	for _, o := range views {
		if o.Searchable {
			t.Fatalf("%s is searchable", o.Name)
		}
		// A nil DB: any write would panic.
		if e := SyncRecord(ctx, nil, "t", o, "300000000000001AAA"); e != nil {
			t.Fatal(o.Name, e)
		}
		if e := IndexField(ctx, nil, "t", o, o.Fields[0]); e != nil {
			t.Fatal(o.Name, e)
		}
	}
	db := &flowViewDB{}
	if e := Backfill(ctx, db, "t", metadata.Snapshot{Tenant: "t", Objects: views}); e != nil || len(db.queries) != 0 {
		t.Fatalf("backfill: %v, queries %v", e, db.queries)
	}
}
