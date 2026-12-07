package platform

import (
	"context"
	"net/url"
	"os"
	"sort"
	"testing"
	"time"

	"salescompel/internal/metadata"
	"salescompel/internal/search"
)

// searchPerformanceFixture builds the corpus independently of the measurements,
// allowing query-plan diagnostics to retain it until plan capture completes.
func searchPerformanceFixture(t *testing.T) writeFixture {
	t.Helper()
	f := newWriteFixture(t)
	ctx := context.Background()
	if code, body := f.do("DELETE", "sobjects/Account/"+f.account, "", false); code != 204 {
		t.Fatal(code, body)
	}
	var objectIDs []string
	err := as(t, f, f.user, func(s *Store, p Principal) error {
		inserts := []string{
			`INSERT INTO accounts(tenant_id,id,name,owner_id) SELECT $1,'001'||lpad(n::text,12,'0')||'AAA','Performance Search '||n,$2 FROM generate_series(1,16667) n`,
			`INSERT INTO contacts(tenant_id,id,last_name,owner_id) SELECT $1,'003'||lpad(n::text,12,'0')||'AAA','Performance Search '||n,$2 FROM generate_series(1,16667) n`,
			`INSERT INTO opportunities(tenant_id,id,name,owner_id,stage_name,close_date) SELECT $1,'006'||lpad(n::text,12,'0')||'AAA','Performance Search '||n,$2,'Qualify','2026-12-31'::date FROM generate_series(1,16666) n`,
		}
		for _, sql := range inserts {
			if _, e := s.tx.Exec(ctx, sql, p.Tenant, f.user); e != nil {
				return e
			}
		}
		snap, e := metadata.Load(ctx, s.tx, p.Tenant)
		if e != nil {
			return e
		}
		for _, name := range []string{"Account", "Contact", "Opportunity"} {
			o, e := snap.Object(name)
			if e != nil {
				return e
			}
			objectIDs = append(objectIDs, o.ID)
			for _, field := range o.Fields {
				if _, indexed := search.Classify(o, field); indexed {
					if e := search.IndexField(ctx, s.tx, p.Tenant, o, field); e != nil {
						return e
					}
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var count int
	if err := f.s.pool.QueryRow(ctx, `SELECT count(DISTINCT record_id) FROM sc_search.field_terms WHERE tenant_id=$1 AND object_id=ANY($2::text[])`, f.tenant, objectIDs).Scan(&count); err != nil || count != 50000 {
		t.Fatalf("indexed records: %d, error: %v", count, err)
	}
	return f
}

// Setup is outside the measured interval: set-based record inserts followed by
// the same index synchronization used for catalog changes/backfill.
func TestSearchPerformance(t *testing.T) {
	if raceEnabled {
		t.Skip("search performance timings exclude the race detector; measured by the dedicated non-race database gate invocation")
	}
	if os.Getenv("TIMING_TESTS") != "1" {
		t.Skip("set TIMING_TESTS=1 for 50,000-record search performance check")
	}
	// A shared database holds other tenants' index rows. Statistics then count
	// several tenants, as in CI after the rest of the suite, so a per-tenant
	// page query must not depend on a plan made for an average tenant.
	for range 12 {
		newWriteFixture(t)
	}
	f := searchPerformanceFixture(t)
	ctx := context.Background()
	// Bulk fixture inserts precede autoanalyze. Collect statistics explicitly as
	// the test operator; runtime has no MAINTAIN/ownership privilege and relies
	// on PostgreSQL autovacuum for production statistics.
	if _, err := f.s.pool.Exec(ctx, "ANALYZE sc_search.field_terms, public.contacts, public.accounts, public.opportunities"); err != nil {
		t.Fatal(err)
	}
	runtime, err := OpenRuntime(ctx, StoreConfig{RecordsURL: os.Getenv("TEST_RECORDS_URL"), IdentityURL: os.Getenv("TEST_IDENTITY_URL")})
	if err != nil {
		t.Fatal(err)
	}
	defer runtime.Close()
	f.h = NewHandler(runtime, "")
	// A fully matching corpus exercises ranking and bounded result loading, not
	// just an empty index lookup. Measure the public endpoint, including auth/RLS.
	for _, order := range []string{"", " ORDER BY Name DESC"} {
		query := "FIND {perform* sear*} RETURNING Account(Id,Name" + order + " LIMIT 25), Contact(Id,Name" + order + " LIMIT 25), Opportunity(Id,Name" + order + " LIMIT 25)"
		path := "search?q=" + url.QueryEscape(query)
		durations := make([]time.Duration, 20)
		for i := range durations {
			start := time.Now()
			rows := searchRows(t, f.readFixture, path)
			durations[i] = time.Since(start)
			if len(rows) != 75 {
				t.Fatalf("got %d results, want 75", len(rows))
			}
		}
		sort.Slice(durations, func(i, j int) bool { return durations[i] < durations[j] })
		p95 := durations[18] // nearest-rank p95 of 20 observations
		t.Logf("ORDER BY=%t: p95=%s (20 searches, 50,000 indexed records)", order != "", p95)
		if p95 >= 300*time.Millisecond {
			t.Errorf("ORDER BY=%t: p95 %s must be < 300ms", order != "", p95)
		}
	}
	// Logged-only restricted-user sanity check: all 16,667 Account matches are
	// hidden, so the cursor must be exhausted without repeatedly ranking them.
	setOWD(t, f, "Account", "None")
	_, restricted := tokenFor(t, f, "restrictedperf")
	started := time.Now()
	rows := searchRows(t, restricted, "search?q="+url.QueryEscape("FIND {perform* sear*} RETURNING Account(Id,Name LIMIT 25)"))
	t.Logf("restricted all-hidden: elapsed=%s (16,667 matches, %d visible; no timing threshold)", time.Since(started), len(rows))
	if len(rows) != 0 {
		t.Fatalf("private Account leaked: %d", len(rows))
	}

}
