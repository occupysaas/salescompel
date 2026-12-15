package records

import (
	"context"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"salescompel/internal/recordid"
)

// lockRecorder is a database that logs each statement and its arguments
// before running it on the real one.
type lockRecorder struct {
	database
	stmts []lockStmt
}

type lockStmt struct {
	sql  string
	args []any
}

func (r *lockRecorder) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	r.stmts = append(r.stmts, lockStmt{sql, args})
	return r.database.Exec(ctx, sql, args...)
}

func (r *lockRecorder) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	r.stmts = append(r.stmts, lockStmt{sql, args})
	return r.database.Query(ctx, sql, args...)
}

func (r *lockRecorder) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	r.stmts = append(r.stmts, lockStmt{sql, args})
	return r.database.QueryRow(ctx, sql, args...)
}

// fixedID is a valid record id of prefix with the given 12-character body.
func fixedID(prefix, body string) string {
	base := prefix + body
	return base + recordid.Checksum(base)
}

func TestRollupLockSortOrder(t *testing.T) {
	r := newRollupDB(t)
	r.masterDetail("LockA__c", "LockD__c")
	r.customObjects([]string{"LockB__c"}, nil)
	objA, objB := r.object("LockA__c"), r.object("LockB__c")

	// Fixed ids make upper- and lower-case ids certain: in byte order
	// "AAA…" < "BBB…" < "aaa…" < "bbb…", unlike a case-insensitive order.
	var idsA, idsB []string
	r.do(func(db database) {
		for _, o := range []struct {
			obj Object
			ids *[]string
		}{{objA, &idsA}, {objB, &idsB}} {
			for _, body := range []string{"AAAAAAAAAAAA", "aaaaaaaaaaaa", "BBBBBBBBBBBB", "bbbbbbbbbbbb"} {
				id := fixedID(o.obj.Prefix, body)
				if _, err := db.Exec(r.ctx, "INSERT INTO "+o.obj.TableSQL()+"(tenant_id,id,name) VALUES($1,$2,$3)", r.p.Tenant, id, body); err != nil {
					t.Fatal(err)
				}
				*o.ids = append(*o.ids, id)
			}
		}
	})
	for i := 0; i < 20; i++ {
		idsA = append(idsA, r.create("LockA__c", map[string]any{"Name": "a"}))
		idsB = append(idsB, r.create("LockB__c", map[string]any{"Name": "b"}))
	}
	for _, id := range idsA {
		r.detailRow("LockD__c", id, nil)
	}
	// The roll-up comes after the rows, so only the batches below set it.
	r.rollups(rollupInput("LockA__c", "Count__c", "LockD__c", "count", ""))

	type ref struct{ table, id string }
	var want []ref
	for _, id := range idsA {
		want = append(want, ref{objA.TableSQL(), id})
	}
	for _, id := range idsB {
		want = append(want, ref{objB.TableSQL(), id})
	}
	sort.Slice(want, func(i, j int) bool {
		if want[i].table != want[j].table {
			return want[i].table < want[j].table
		}
		return want[i].id < want[j].id
	})
	sortedA, sortedB := append([]string{}, idsA...), append([]string{}, idsB...)
	sort.Strings(sortedA)
	sort.Strings(sortedB)

	// Reversed input, duplicates within and across spellings of one
	// object, and an empty id.
	reversed := func(ids []string) []string {
		out := make([]string, 0, len(ids))
		for i := len(ids) - 1; i >= 0; i-- {
			out = append(out, ids[i])
		}
		return out
	}
	masters := map[string][]string{
		"LockA__c": append(reversed(idsA), idsA[3], ""),
		"locka__c": {idsA[5]},
		"LOCKB__C": append(reversed(idsB), idsB[0]),
	}
	refs, err := sortedMasters(r.p, masters)
	if err != nil {
		t.Fatal(err)
	}
	var got []ref
	for _, m := range refs {
		got = append(got, ref{m.Object.TableSQL(), m.ID})
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("sortedMasters\n got %v\nwant %v", got, want)
	}
	if _, err = sortedMasters(r.p, map[string][]string{"Nope__c": {"x"}}); err == nil {
		t.Fatal("an unknown master object was accepted")
	}
	// A 15-character id is the same master as its stored form; an id that
	// is not one of the object's fails instead of being left unlocked.
	short, err := sortedMasters(r.p, map[string][]string{"LockA__c": {idsA[0][:15], idsA[0]}})
	if err != nil || len(short) != 1 || short[0].ID != idsA[0] {
		t.Fatalf("15-character id: %v %v", short, err)
	}
	for _, bad := range []string{"x", idsB[0], idsA[0][:17]} {
		if _, err = sortedMasters(r.p, map[string][]string{"LockA__c": {bad}}); err == nil {
			t.Fatalf("master id %q was accepted", bad)
		}
		if err = lockRollupMasters(r.ctx, r.pool, r.p, nil, &masterRef{Object: objA, ID: bad}); err == nil {
			t.Fatalf("root id %q was accepted", bad)
		}
	}

	// The lock statements come table by table in lock order, each with its
	// ids in byte order, and their rows come back in that order.
	tables := []string{objA.TableSQL(), objB.TableSQL()}
	sorted := map[string][]string{objA.TableSQL(): sortedA, objB.TableSQL(): sortedB}
	sort.Strings(tables)
	r.do(func(db database) {
		rec := &lockRecorder{database: db}
		if err := lockRollupMasters(r.ctx, rec, r.p, masters, nil); err != nil {
			t.Fatal(err)
		}
		if len(rec.stmts) != 2 {
			t.Fatalf("%d lock statements, want 2: %v", len(rec.stmts), rec.stmts)
		}
		for i, s := range rec.stmts {
			checkLockStmt(t, s, tables[i], "FOR NO KEY UPDATE", sorted[tables[i]])
			rows, err := db.Query(r.ctx, strings.TrimSuffix(s.sql, " FOR NO KEY UPDATE"), s.args...)
			if err != nil {
				t.Fatal(err)
			}
			read, err := pgx.CollectRows(rows, pgx.RowTo[string])
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(read, sorted[tables[i]]) {
				t.Errorf("rows of %s in order %v, want %v", tables[i], read, sorted[tables[i]])
			}
		}
	})

	// A root in the middle of its table splits it: before, root FOR UPDATE,
	// after; once when the root is also listed, once when it is not, and the
	// same for a root given by its 15-character id.
	k := len(sortedA) / 2
	without := append(append([]string{}, sortedA[:k]...), sortedA[k+1:]...)
	for _, c := range []struct {
		rootID string
		listed []string
	}{{sortedA[k], sortedA}, {sortedA[k], without}, {sortedA[k][:15], sortedA}, {sortedA[k][:15], without}} {
		root := &masterRef{Object: objA, ID: c.rootID}
		listed := c.listed
		r.do(func(db database) {
			rec := &lockRecorder{database: db}
			if err := lockRollupMasters(r.ctx, rec, r.p, map[string][]string{"LockA__c": reversed(listed)}, root); err != nil {
				t.Fatal(err)
			}
			if len(rec.stmts) != 3 {
				t.Fatalf("%d statements with a root, want 3: %v", len(rec.stmts), rec.stmts)
			}
			checkLockStmt(t, rec.stmts[0], objA.TableSQL(), "FOR NO KEY UPDATE", sortedA[:k])
			checkLockStmt(t, rec.stmts[1], objA.TableSQL(), "FOR UPDATE", []string{sortedA[k]})
			checkLockStmt(t, rec.stmts[2], objA.TableSQL(), "FOR NO KEY UPDATE", sortedA[k+1:])
			if root.ID != c.rootID {
				t.Fatalf("the caller's root changed to %s", root.ID)
			}
		})
	}
	r.do(func(db database) {
		rec := &lockRecorder{database: db}
		if err := lockRollupMasters(r.ctx, rec, r.p, nil, nil); err != nil || len(rec.stmts) != 0 {
			t.Fatalf("nothing to lock ran %v: %v", rec.stmts, err)
		}
	})

	// RollupBatch pages in the primary key's order: after each batch exactly
	// the first masters in the table's ORDER BY id order are calculated.
	var pageOrder []string
	r.do(func(db database) {
		rows, err := db.Query(r.ctx, "SELECT id FROM "+objA.TableSQL()+" WHERE tenant_id=$1 ORDER BY id", r.p.Tenant)
		if err != nil {
			t.Fatal(err)
		}
		if pageOrder, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
			t.Fatal(err)
		}
	})
	if got := append([]string{}, pageOrder...); !reflect.DeepEqual(sortStrings(got), sortedA) {
		t.Fatalf("masters of %s are %v, want %v", objA.Name, pageOrder, sortedA)
	}
	count := r.field("LockA__c", "Count__c")
	calculated := func() []string {
		var ids []string
		r.do(func(db database) {
			rows, err := db.Query(r.ctx, "SELECT id FROM "+objA.TableSQL()+" WHERE tenant_id=$1 AND "+pgx.Identifier{count.Column}.Sanitize()+"=1", r.p.Tenant)
			if err != nil {
				t.Fatal(err)
			}
			if ids, err = pgx.CollectRows(rows, pgx.RowTo[string]); err != nil {
				t.Fatal(err)
			}
		})
		sort.Strings(ids)
		return ids
	}
	pageSet := func(n int) []string { return sortStrings(append([]string{}, pageOrder[:n]...)) }
	if got := calculated(); len(got) != 0 {
		t.Fatalf("masters calculated before any batch: %v", got)
	}
	// The page query itself takes no lock; each page is locked through
	// lockRollupMasters, in byte order, FOR NO KEY UPDATE.
	if q := rollupPageSQL(objA.TableSQL()); strings.Contains(q, " FOR ") {
		t.Fatalf("page query %q takes a lock", q)
	}
	type traced struct {
		table, strength string
		ids             []string
	}
	var locks []traced
	rollupLockTrace = func(table, strength string, ids []string) {
		locks = append(locks, traced{table, strength, append([]string{}, ids...)})
	}
	t.Cleanup(func() { rollupLockTrace = nil })
	after, done, n := "", false, 0
	for !done {
		var last string
		locks = nil
		last, done = r.batch("LockA__c", "Count__c", after, 5)
		page := sortStrings(append([]string{}, pageOrder[n:min(n+5, len(pageOrder))]...))
		if len(page) > 0 && (len(locks) != 1 || locks[0].table != objA.TableSQL() || locks[0].strength != "FOR NO KEY UPDATE" || !reflect.DeepEqual(locks[0].ids, page)) {
			t.Fatalf("batch after %q locked %+v, want one %s FOR NO KEY UPDATE of %v", after, locks, objA.TableSQL(), page)
		}
		n = min(n+5, len(sortedA))
		if last != pageOrder[n-1] {
			t.Fatalf("batch after %q ended at %q, want %q", after, last, pageOrder[n-1])
		}
		if got := calculated(); !reflect.DeepEqual(got, pageSet(n)) {
			t.Fatalf("after the batch ending %q calculated %v, want %v", last, got, pageSet(n))
		}
		after = last
	}
	if n != len(sortedA) {
		t.Fatalf("paging stopped after %d of %d masters", n, len(sortedA))
	}
}

// sortStrings sorts s in place and returns it.
func sortStrings(s []string) []string {
	sort.Strings(s)
	return s
}

// TestRollupPageUsesPrimaryKey shows that RollupBatch's page query can be
// answered from the (tenant_id, id) primary key: with sequential scans
// switched off for the plan, it reads an index and needs no sort, so a batch
// does not scan the whole master table.
func TestRollupPageUsesPrimaryKey(t *testing.T) {
	r := newRollupDB(t)
	r.masterDetail("PageA__c", "PageD__c")
	obj := r.object("PageA__c")
	r.do(func(db database) {
		if _, err := db.Exec(r.ctx, "SET LOCAL enable_seqscan = off"); err != nil {
			t.Fatal(err)
		}
		rows, err := db.Query(r.ctx, "EXPLAIN (COSTS OFF) "+rollupPageSQL(obj.TableSQL()), r.p.Tenant, "", 10)
		if err != nil {
			t.Fatal(err)
		}
		lines, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			t.Fatal(err)
		}
		plan := strings.Join(lines, "\n")
		if !strings.Contains(plan, "Index") || strings.Contains(plan, "Seq Scan") || strings.Contains(plan, "Sort") {
			t.Fatalf("page query plan does not read the primary key in order:\n%s", plan)
		}
	})
}

// checkLockStmt asserts one lock statement's table, strength, order and ids.
func checkLockStmt(t *testing.T, s lockStmt, table, strength string, ids []string) {
	t.Helper()
	if !strings.Contains(s.sql, "FROM "+table+" ") || !strings.Contains(s.sql, `ORDER BY id COLLATE "C"`) || !strings.HasSuffix(s.sql, " "+strength) {
		t.Errorf("lock statement %q, want table %s, ORDER BY id COLLATE \"C\" and %s", s.sql, table, strength)
	}
	if strength == "FOR NO KEY UPDATE" && strings.HasSuffix(s.sql, " FOR UPDATE") {
		t.Errorf("lock statement %q is stronger than %s", s.sql, strength)
	}
	if len(s.args) != 2 || !reflect.DeepEqual(s.args[1], ids) {
		t.Errorf("lock statement %q ids %v, want %v", s.sql, s.args, ids)
	}
}
