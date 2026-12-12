package platform

import (
	"bytes"
	"context"
	"reflect"
	"slices"
	"strings"
	"testing"

	soqleng "salescompel/internal/soql"
)

func TestProvisionMarksSearchComplete(t *testing.T) {
	for _, oauth := range []bool{false, true} {
		t.Run(map[bool]string{false: "static", true: "oauth"}[oauth], func(t *testing.T) {
			ctx := context.Background()
			var s *Store
			var tenant string
			if oauth {
				f := newWriteFixture(t)
				s, tenant = f.s, f.tenant
			} else {
				s = testStore(t)
				p, _ := principals(t, s)
				tenant = p.Tenant
				if _, e := s.Create(ctx, p, "Account", map[string]any{"Name": "Fresh indexed row"}); e != nil {
					t.Fatal(e)
				}
			}
			var complete bool
			if e := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT FROM sc_search.backfill WHERE tenant_id=$1)`, tenant).Scan(&complete); e != nil {
				t.Fatal(e)
			}
			if !complete {
				t.Fatal("fresh provision has no search completion marker")
			}
			// Keep a sentinel term that a reindex of the saved Name would overwrite.
			if _, e := s.pool.Exec(ctx, `UPDATE sc_search.field_terms SET terms=to_tsvector('simple','sentinel') WHERE tenant_id=$1`, tenant); e != nil {
				t.Fatal(e)
			}
			var before, after string
			query := `SELECT coalesce(string_agg(record_id||':'||field_id||':'||terms::text,',' ORDER BY record_id,field_id),'') FROM sc_search.field_terms WHERE tenant_id=$1`
			if e := s.pool.QueryRow(ctx, query, tenant).Scan(&before); e != nil {
				t.Fatal(e)
			}
			var log bytes.Buffer
			if e := s.BackfillSearch(ctx, &log); e != nil {
				t.Fatal(e)
			}
			if strings.Contains(log.String(), tenant) {
				t.Fatal(log.String())
			}
			if e := s.pool.QueryRow(ctx, query, tenant).Scan(&after); e != nil {
				t.Fatal(e)
			}
			if before != after {
				t.Fatal("startup rewrote indexed rows", before, after)
			}
		})
	}
}
func TestRecentQueriesWithinTransactionKeepOrder(t *testing.T) {
	f := newWriteFixture(t)
	ctx := context.Background()
	ids := []string{mustCreate(t, f, f.user, "Account", map[string]any{"Name": "First"}), mustCreate(t, f, f.user, "Account", map[string]any{"Name": "Second"})}
	// Tie-breaking by Id would produce the reverse of the actual view order.
	slices.Sort(ids)
	slices.Reverse(ids)
	forgetViews(t, f.readFixture)
	e := as(t, f, f.user, func(s *Store, p Principal) error {
		for _, id := range ids {
			if _, e := s.recordTx(p).Query(ctx, "SELECT Id FROM Account WHERE Id = '"+id+"' FOR VIEW", soqleng.Options{}); e != nil {
				return e
			}
		}
		return nil
	})
	if e != nil {
		t.Fatal(e)
	}
	if got := recentIDs(t, f.readFixture, ""); !reflect.DeepEqual(got, []string{ids[1], ids[0]}) {
		t.Fatal(got, ids)
	}
	// Updating an already-viewed record in a later query in the same transaction
	// must refresh its position too (ON CONFLICT uses the real clock as well).
	e = as(t, f, f.user, func(s *Store, p Principal) error {
		for _, id := range []string{ids[1], ids[0]} {
			if _, e := s.recordTx(p).Query(ctx, "SELECT Id FROM Account WHERE Id = '"+id+"' FOR VIEW", soqleng.Options{}); e != nil {
				return e
			}
		}
		return nil
	})
	if e != nil {
		t.Fatal(e)
	}
	if got := recentIDs(t, f.readFixture, ""); !reflect.DeepEqual(got, []string{ids[0], ids[1]}) {
		t.Fatal(got, ids)
	}
}
