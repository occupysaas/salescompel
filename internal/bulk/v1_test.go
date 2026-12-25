package bulk

import (
	"sync"
	"testing"
)

// These tests need TEST_DATABASE_URL and TEST_RECORDS_URL, like the other
// Bulk tests; the HTTP journeys live in internal/platform.

func (f fixture) createV1(spec V1JobSpec) Job {
	f.t.Helper()
	j, e := f.svc.CreateV1(f.ctx, f.a, spec)
	if e != nil {
		f.t.Fatal(e)
	}
	return j
}

func (f fixture) addV1(jobID, ctype, body string) Job {
	f.t.Helper()
	b, e := f.svc.AddV1Batch(f.ctx, f.a, jobID, ctype, []byte(body))
	if e != nil {
		f.t.Fatal(e)
	}
	return b
}

// setState forces a state a worker would set (no worker runs here).
func (f fixture) setState(id string, st State) {
	f.t.Helper()
	if _, e := f.owner.Exec(f.ctx, "UPDATE sc_bulk.jobs SET state=$2 WHERE tenant_id=$1 AND id=$3", f.tenant, string(st), id); e != nil {
		f.t.Fatal(e)
	}
}

func TestV1JobAggregatesAndIsolation(t *testing.T) {
	f := setup(t)
	j := f.createV1(V1JobSpec{Operation: "insert", Object: "Account", ContentType: "CSV"})
	b1 := f.addV1(j.ID, "text/csv", "Name\nOne\n")
	if b1.Kind != KindIngest || len(b1.ID) != 18 || b1.ID[:3] != "751" {
		t.Fatalf("batch %+v", b1)
	}
	v, e := f.svc.GetV1(f.ctx, f.a, j.ID)
	if e != nil {
		t.Fatal(e)
	}
	if v.State() != "Open" || len(v.Batches) != 1 {
		t.Fatalf("job %+v", v)
	}
	// The 2.0 API hides the 1.0 rows.
	if _, e := f.svc.Get(f.ctx, f.a, KindIngest, j.ID); e == nil {
		t.Fatal("the 1.0 job is visible through 2.0")
	}
	if _, e := f.svc.Get(f.ctx, f.a, KindIngest, b1.ID); e == nil {
		t.Fatal("the 1.0 batch is visible through 2.0")
	}
	page, e := f.svc.List(f.ctx, f.a, KindIngest, ListFilter{})
	if e != nil || len(page.Records) != 0 {
		t.Fatalf("2.0 list: %v %v", page.Records, e)
	}
	// Another user sees nothing.
	if _, e := f.svc.GetV1(f.ctx, f.b, j.ID); e == nil {
		t.Fatal("another user sees the 1.0 job")
	}
	// Close with a running batch: shown Closed, the row waits.
	if _, e := f.svc.UpdateV1(f.ctx, f.a, j.ID, "Closed"); e != nil {
		t.Fatal(e)
	}
	if v, e = f.svc.GetV1(f.ctx, f.a, j.ID); e != nil || v.State() != "Closed" {
		t.Fatalf("closed: %v %v", v.State(), e)
	}
	f.setState(b1.ID, StateJobComplete)
	if e := f.svc.v1Promote(f.ctx, f.tenant, j.ID); e != nil {
		t.Fatal(e)
	}
	if v, e = f.svc.GetV1(f.ctx, f.a, j.ID); e != nil || v.Job.State != StateJobComplete {
		t.Fatalf("ended: %v %v", v.Job.State, e)
	}
	// A batch after the close is refused.
	if _, e := f.svc.AddV1Batch(f.ctx, f.a, j.ID, "text/csv", []byte("Name\nX\n")); e == nil {
		t.Fatal("a batch was added to a closed job")
	}
	// Delete needs a terminal job and removes both rows.
	if e := f.svc.DeleteV1(f.ctx, f.a, j.ID); e != nil {
		t.Fatal(e)
	}
	if _, e := f.svc.GetV1(f.ctx, f.a, j.ID); e == nil {
		t.Fatal("the deleted job is still there")
	}
}

// Concurrent adds get distinct sequence numbers: the parent row is locked
// while the batch is inserted.
func TestV1BatchSeqIsUnique(t *testing.T) {
	f := setup(t)
	j := f.createV1(V1JobSpec{Operation: "insert", Object: "Account", ContentType: "CSV"})
	const n = 8
	errs := make(chan error, n)
	var wg sync.WaitGroup
	for range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, e := f.svc.AddV1Batch(f.ctx, f.a, j.ID, "text/csv", []byte("Name\nX\n"))
			errs <- e
		}()
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		if e != nil {
			t.Fatal(e)
		}
	}
	v, e := f.svc.GetV1(f.ctx, f.a, j.ID)
	if e != nil {
		t.Fatal(e)
	}
	seen := map[int]bool{}
	for _, b := range v.Batches {
		o, ok := b.v1()
		if !ok || seen[o.Seq] {
			t.Fatalf("batch %s has seq %d", b.ID, o.Seq)
		}
		seen[o.Seq] = true
	}
	if len(seen) != n {
		t.Fatalf("%d sequence numbers for %d batches", len(seen), n)
	}
}

func TestV1SerialBatches(t *testing.T) {
	f := setup(t)
	j := f.createV1(V1JobSpec{Operation: "insert", Object: "Account", ContentType: "CSV", ConcurrencyMode: "Serial"})
	b1 := f.addV1(j.ID, "text/csv", "Name\nOne\n")
	b2 := f.addV1(j.ID, "text/csv", "Name\nTwo\n")
	b3 := f.addV1(j.ID, "text/csv", "Name\nThree\n")
	hold := func(b Job) bool {
		o, ok := b.v1()
		if !ok {
			t.Fatalf("%s is not a 1.0 row", b.ID)
		}
		return o.Hold
	}
	if hold(b1) || !hold(b2) || !hold(b3) {
		t.Fatalf("holds %v %v %v", hold(b1), hold(b2), hold(b3))
	}
	// The first batch ends: the second is released, the third waits.
	f.setState(b1.ID, StateJobComplete)
	if e := f.svc.v1Promote(f.ctx, f.tenant, j.ID); e != nil {
		t.Fatal(e)
	}
	if v, e := f.svc.GetV1(f.ctx, f.a, j.ID); e != nil {
		t.Fatal(e)
	} else if hold(v.Batches[1]) || !hold(v.Batches[2]) {
		t.Fatalf("after promote: %v %v", hold(v.Batches[1]), hold(v.Batches[2]))
	}
	// Abort stops the queued batches.
	if _, e := f.svc.UpdateV1(f.ctx, f.a, j.ID, "Aborted"); e != nil {
		t.Fatal(e)
	}
	v, e := f.svc.GetV1(f.ctx, f.a, j.ID)
	if e != nil {
		t.Fatal(e)
	}
	for _, b := range v.Batches {
		if b.State != StateAborted && b.State != StateJobComplete {
			t.Fatalf("batch %s is %s after the abort", b.ID, b.State)
		}
	}
}

func TestV1QueryBatch(t *testing.T) {
	f := setup(t)
	j := f.createV1(V1JobSpec{Operation: "query", Object: "Account", ContentType: "CSV"})
	b := f.addV1(j.ID, "text/csv", "SELECT Id, Name FROM Account")
	if b.Kind != KindQuery || b.Query != "SELECT Id, Name FROM Account" {
		t.Fatalf("batch %+v", b)
	}
	if _, e := f.svc.Get(f.ctx, f.a, KindQuery, b.ID); e == nil {
		t.Fatal("the query batch is visible through 2.0")
	}
	// A bad query is refused and leaves no batch.
	if _, e := f.svc.AddV1Batch(f.ctx, f.a, j.ID, "text/csv", []byte("SELEC Id FROM Account")); e == nil {
		t.Fatal("a bad query was accepted")
	}
	v, e := f.svc.GetV1(f.ctx, f.a, j.ID)
	if e != nil || len(v.Batches) != 1 {
		t.Fatalf("batches %d %v", len(v.Batches), e)
	}
}

func TestV1BatchContentType(t *testing.T) {
	f := setup(t)
	j := f.createV1(V1JobSpec{Operation: "insert", Object: "Account", ContentType: "XML"})
	if _, e := f.svc.AddV1Batch(f.ctx, f.a, j.ID, "text/csv", []byte("Name\nA\n")); e == nil {
		t.Fatal("a CSV payload was accepted by an XML job")
	}
	b := f.addV1(j.ID, "application/xml", `<sObjects xmlns="http://www.force.com/2009/06/asyncapi/dataload"><sObject><Name>A</Name></sObject></sObjects>`)
	if b.State != StateUploadComplete {
		t.Fatalf("batch state %s", b.State)
	}
	if _, _, e := f.svc.V1Request(f.ctx, f.a, j.ID, b.ID); e != nil {
		t.Fatal(e)
	}
}
