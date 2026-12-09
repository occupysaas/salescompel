package bulk

import (
	"context"
	"errors"
	"testing"
)

// A worker that dies in the middle of a chunk loses that chunk whole; the
// next run resumes at the first row without an outcome, so no row is lost
// or applied twice.
func TestResumeAfterCrash(t *testing.T) {
	f := setupIngest(t)
	f.svc.ChunkSize = 3
	j := f.job(JobSpec{Operation: "insert"}, "Name\nK1\nK2\nK3\nK4\nK5\nK6\nK7\nK8\n")
	ctx, cancel := context.WithCancel(f.ctx)
	f.rec.fail = func(c context.Context, key string) error {
		if key == "K6" { // chunk 2's third row
			cancel()
			return c.Err()
		}
		return nil
	}
	if e := f.svc.ProcessIngest(ctx, &j, nil); !errors.Is(e, context.Canceled) {
		t.Fatalf("first run: %v", e)
	}
	if got := f.get(j.ID); got.State != StateInProgress || got.RecordsProcessed != 3 || f.rowCount(j.ID) != 3 {
		t.Fatalf("after the crash: %s processed %d, %d outcomes", got.State, got.RecordsProcessed, f.rowCount(j.ID))
	}
	f.rec.fail = nil
	f.process(&j)
	got := f.get(j.ID)
	if got.State != StateJobComplete || got.RecordsProcessed != 8 || got.RecordsFailed != 0 {
		t.Fatalf("job %s processed %d failed %d", got.State, got.RecordsProcessed, got.RecordsFailed)
	}
	creates := f.rec.calls("create")
	seen := map[string]int{}
	for _, c := range creates {
		seen[c.data["Name"].(string)]++
	}
	if len(creates) != 8 || len(seen) != 8 {
		t.Fatalf("creates %d over %d names: %v", len(creates), len(seen), seen)
	}
	var rows, distinct int
	if e := f.owner.QueryRow(f.ctx, "SELECT count(*),count(DISTINCT row_no) FROM sc_bulk.ingest_rows WHERE tenant_id=$1 AND job_id=$2", f.tenant, j.ID).Scan(&rows, &distinct); e != nil {
		t.Fatal(e)
	}
	if rows != 8 || distinct != 8 {
		t.Fatalf("%d outcomes, %d rows", rows, distinct)
	}
}
