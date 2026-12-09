package platform

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/bulk"
	"salescompel/internal/records"
)

// catalogLockFree reports whether another connection can take the catalog
// lock exclusively, as a metadata change does; it lets go at once.
func catalogLockFree(t *testing.T) bool {
	t.Helper()
	ctx := context.Background()
	c, e := pgx.Connect(ctx, os.Getenv("TEST_DATABASE_URL"))
	if e != nil {
		t.Fatal(e)
	}
	defer c.Close(ctx)
	var got bool
	if e = c.QueryRow(ctx, "SELECT pg_try_advisory_lock($1)", records.CatalogLock).Scan(&got); e != nil {
		t.Fatal(e)
	}
	if !got {
		rows, _ := c.Query(ctx, "SELECT l.pid, l.mode, l.granted, coalesce(a.query,''), a.state FROM pg_locks l JOIN pg_stat_activity a USING (pid) WHERE l.locktype='advisory' AND l.objid=739102")
		for rows.Next() {
			var pid int
			var mode, q, st string
			var g bool
			_ = rows.Scan(&pid, &mode, &g, &q, &st)
			t.Logf("catalog lock holder %d %s %v %s %q", pid, mode, g, st, q)
		}
		rows.Close()
	}
	if got {
		if _, e = c.Exec(ctx, "SELECT pg_advisory_unlock($1)", records.CatalogLock); e != nil {
			t.Fatal(e)
		}
	}
	return got
}

// I3: a query job holds the catalog lock only until its cursor is declared;
// while it exports, a metadata change can take the lock.
func TestQuerySnapshotReleasesCatalogLock(t *testing.T) {
	f := newWriteFixture(t)
	admin := bulkAs(t, f, f.user)
	for i := 0; i < 4; i++ {
		mustCreate(t, f, f.user, "Account", map[string]any{"Name": fmt.Sprintf("Lock %d", i)})
	}
	paused := 0
	renew := func() error {
		if paused++; paused == 1 && !catalogLockFree(t) {
			t.Error("the catalog lock is held while the export runs")
		}
		return nil
	}
	j, lines := bulkQuery(t, f, admin, "query", "SELECT Name FROM Account WHERE Name LIKE 'Lock %' ORDER BY Name", 1, renew)
	if j.RecordsProcessed != 4 || len(lines) != 5 || paused == 0 {
		t.Fatalf("job %s %d, %d pauses: %q", j.State, j.RecordsProcessed, paused, lines)
	}
}

// The session-level lock is let go on every path, released or not.
func TestQuerySnapshotUnlocksOnError(t *testing.T) {
	f := newWriteFixture(t)
	p := bulkAs(t, f, f.user)
	ctx := context.Background()
	boom := errors.New("boom")
	cases := map[string]func(*Store, func() error) error{
		"before release": func(*Store, func() error) error { return boom },
		"after release": func(_ *Store, release func() error) error {
			if e := release(); e != nil {
				return e
			}
			return boom
		},
		"aborted transaction": func(s *Store, _ func() error) error {
			_, e := s.tx.Exec(ctx, "SELECT 1/0")
			return e
		},
		"cancelled": func(*Store, func() error) error { return context.Canceled },
	}
	for name, fn := range cases {
		e := f.s.withinSnapshot(ctx, p, snapshotTx, func(s *Store, _ Principal, release func() error) error {
			if catalogLockFree(t) {
				t.Errorf("%s: the catalog lock is not held before release", name)
			}
			return fn(s, release)
		})
		if e == nil {
			t.Fatalf("%s: no error", name)
		}
		if !catalogLockFree(t) {
			t.Fatalf("%s: the catalog lock is still held", name)
		}
	}
}

// M6-5: only resolveAccess's inactive-user answer is an inactive creator;
// any other missing row stays what it is.
func TestBulkRuntimeInactiveCreatorSentinel(t *testing.T) {
	if e := inactiveCreator(errInactiveUser); e != bulk.ErrInactiveCreator {
		t.Fatalf("inactive user: %v", e)
	}
	if e := inactiveCreator(pgx.ErrNoRows); e != pgx.ErrNoRows {
		t.Fatalf("other missing row: %v", e)
	}
	if !errors.Is(errInactiveUser, pgx.ErrNoRows) {
		t.Fatal("the token check no longer sees an inactive user as no rows")
	}
}
