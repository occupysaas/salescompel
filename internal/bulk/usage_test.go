package bulk

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// usageJob inserts a job straight into the table with a given age.
func (f fixture) usageJob(kind, state string, rows int, age time.Duration, now time.Time) string {
	f.t.Helper()
	id, e := newJobID()
	if e != nil {
		f.t.Fatal(e)
	}
	at := now.Add(-age)
	if _, e = f.owner.Exec(f.ctx, `INSERT INTO sc_bulk.jobs(tenant_id,id,kind,object,operation,created_by_id,state,records_processed,created_date,system_modstamp)
 VALUES($1,$2,$3,'Account','insert',$4,$5,$6,$7,$7)`, f.tenant, id, kind, f.a.User, state, rows, at); e != nil {
		f.t.Fatal(e)
	}
	return id
}

func (f fixture) usageFile(job, name string, size int) {
	f.t.Helper()
	if _, e := f.owner.Exec(f.ctx, `INSERT INTO sc_bulk.files(tenant_id,job_id,name,seq,data) VALUES($1,$2,$3,0,$4)`,
		f.tenant, job, name, make([]byte, size)); e != nil {
		f.t.Fatal(e)
	}
}

func (f fixture) usageAt(now time.Time) Usage {
	f.t.Helper()
	var u Usage
	e := f.svc.tenantTx(f.ctx, f.tenant, func(tx pgx.Tx) (e error) {
		u, e = UsageFor(f.ctx, tx, f.tenant, now)
		return e
	})
	if e != nil {
		f.t.Fatal(e)
	}
	return u
}

func TestUsageFor(t *testing.T) {
	f := setup(t)
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC)
	in, out := 24*time.Hour-time.Minute, 24*time.Hour+time.Minute
	if u := f.usageAt(now); u != (Usage{}) {
		t.Fatalf("empty tenant: %+v", u)
	}

	// Query jobs count by creation time.
	f.usageJob("query", "JobComplete", 0, in, now)
	f.usageJob("query", "JobComplete", 0, time.Hour, now)
	f.usageJob("query", "JobComplete", 0, out, now)
	if u := f.usageAt(now); u.QueryJobs != 2 {
		t.Fatalf("query jobs %+v", u)
	}

	// Batches: ceil(rows/10000) per closed ingest job inside the window.
	for _, rows := range []int{1, 10000, 10001, 25000} {
		f.usageFile(f.usageJob("ingest", "JobComplete", rows, in, now), "upload", 10)
	}
	f.usageFile(f.usageJob("ingest", "JobComplete", 30000, out, now), "upload", 10) // outside
	f.usageJob("ingest", "Open", 0, time.Hour, now)                                 // never closed
	if u := f.usageAt(now); u.Batches != 1+1+2+3 {
		t.Fatalf("batches %+v", u)
	}

	// Storage: query page bytes of recent query jobs, rounded up to MB.
	recent := f.usageJob("query", "JobComplete", 0, time.Hour, now)
	f.usageFile(recent, "query-page-1", 1<<20)
	f.usageFile(recent, "query-page-2", 1)
	f.usageFile(recent, "upload", 5<<20) // not a query page
	old := f.usageJob("query", "JobComplete", 0, out, now)
	f.usageFile(old, "query-page-1", 50<<20)
	u := f.usageAt(now)
	if u.QueryStorageMB != 2 || u.QueryJobs != 3 {
		t.Fatalf("storage %+v", u)
	}
	// An hour later the window slides: the older jobs drop out.
	if u := f.usageAt(now.Add(2 * time.Minute)); u.QueryJobs != 2 || u.Batches != 0 {
		t.Fatalf("slid %+v", u)
	}
}
