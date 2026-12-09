package platform

import (
	"context"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"salescompel/internal/bulk"
)

// runBulkQuery processes a query job as a worker would.
func (f readFixture) runBulkQuery(id string) {
	f.t.Helper()
	svc := f.s.Bulk()
	j, e := svc.Get(context.Background(), Principal{Tenant: f.tenant, User: f.user}, bulk.KindQuery, id)
	if e == nil {
		e = svc.ProcessQuery(context.Background(), &j, nil)
	}
	if e != nil {
		f.t.Fatal(e)
	}
}

// endBoundOnDownload makes every request's 15 s bound end, on cue, as a
// result download starts: the stream must outlive it.
func endBoundOnDownload(t *testing.T) {
	var mu sync.Mutex
	var cancels []context.CancelFunc
	prevBound, prevHook := boundRequest, testHookDownload
	boundRequest = func(ctx context.Context) (context.Context, context.CancelFunc) {
		ctx, cancel := context.WithCancel(ctx)
		mu.Lock()
		cancels = append(cancels, cancel)
		mu.Unlock()
		return ctx, cancel
	}
	testHookDownload = func() {
		mu.Lock()
		defer mu.Unlock()
		for _, c := range cancels {
			c()
		}
	}
	t.Cleanup(func() { boundRequest, testHookDownload = prevBound, prevHook })
}

// I1: result downloads run on their own 10-minute context, not the
// request's 15 s bound.
func TestBulkResultsOutliveRequestBound(t *testing.T) {
	w := newWriteFixture(t)
	f := w.readFixture
	mustCreate(t, w, w.user, "Account", map[string]any{"Name": "Bound 1"})
	qid := f.bulkMap(f.bulkJSON("POST", "jobs/query", `{"operation":"query","query":"SELECT Name FROM Account WHERE Name = 'Bound 1'"}`), 200)["id"].(string)
	f.runBulkQuery(qid)
	iid := f.closedIngest("", "Name\nBound 2\n")
	f.runBulkJob(iid)

	endBoundOnDownload(t)
	if rec := f.bulkJSON("GET", "jobs/query/"+qid+"/results", ""); rec.Code != 200 || rec.Body.String() != "\"Name\"\n\"Bound 1\"\n" {
		t.Fatalf("query results %d %q", rec.Code, rec.Body.String())
	}
	rec := f.bulkJSON("GET", "jobs/ingest/"+iid+"/successfulResults", "")
	if rec.Code != 200 || !strings.HasSuffix(rec.Body.String(), `"true","Bound 2"`+"\n") {
		t.Fatalf("ingest results %d %q", rec.Code, rec.Body.String())
	}
}

// The detached context outlives the bound but ends with the client.
func TestBulkLongContextEndsWithClient(t *testing.T) {
	client, leave := context.WithCancel(context.Background())
	bound, end := timeBound(httptest.NewRequest("GET", "/", nil).WithContext(client))
	long, cancel := longContext(bound, time.Minute)
	defer cancel()
	end()
	if long.Err() != nil {
		t.Fatal("the long context ended with the bound")
	}
	leave()
	select {
	case <-long.Done():
	case <-time.After(10 * time.Second):
		t.Fatal("the long context outlived the client")
	}
}
