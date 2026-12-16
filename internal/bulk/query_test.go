package bulk

import (
	"bytes"
	"context"
	"encoding/base64"
	"fmt"
	"io"
	"strings"
	"testing"

	"salescompel/internal/contract"
	"salescompel/internal/policy"
)

// queryRecords serves a fixed result to QueryEach, in batches, from inside
// Snapshot. between, when set, runs after each batch.
type queryRecords struct {
	stubRecords
	header  []string
	rows    [][]string
	fail    error
	between func(n int)
}

func (q *queryRecords) Snapshot(_ context.Context, _ policy.Principal, fn func(RecordOps) error) error {
	return fn(fakeQueryOps{q})
}

type fakeQueryOps struct{ *queryRecords }

func (fakeQueryOps) Create(context.Context, string, map[string]any) (string, error) {
	return "", io.EOF
}
func (fakeQueryOps) Update(context.Context, string, string, map[string]any) error { return io.EOF }
func (fakeQueryOps) Delete(context.Context, string, string) error                 { return io.EOF }
func (fakeQueryOps) HardDelete(context.Context, string, string) error             { return io.EOF }
func (fakeQueryOps) UpsertBy(context.Context, string, string, string, map[string]any) (string, bool, error) {
	return "", false, io.EOF
}

func (o fakeQueryOps) QueryEach(_ context.Context, _ string, _ bool, batch int, fn func([]string, [][]string) error) error {
	if o.fail != nil {
		return o.fail
	}
	if e := fn(o.header, nil); e != nil {
		return e
	}
	for i, n := 0, 0; i < len(o.rows); i, n = i+batch, n+1 {
		end := i + batch
		if end > len(o.rows) {
			end = len(o.rows)
		}
		if e := fn(o.header, o.rows[i:end]); e != nil {
			return e
		}
		if o.between != nil {
			o.between(n)
		}
	}
	return nil
}

type queryFixture struct {
	fixture
	rec *queryRecords
}

func setupQuery(t *testing.T, rows int) queryFixture {
	t.Helper()
	f := setup(t)
	rec := &queryRecords{header: []string{"Id", "Name"}}
	for i := 0; i < rows; i++ {
		rec.rows = append(rec.rows, []string{fmt.Sprintf("001%015d", i), fmt.Sprintf("Row %d", i)})
	}
	f.svc.Records = rec
	return queryFixture{fixture: f, rec: rec}
}

func (f queryFixture) run(renew func() error) Job {
	f.t.Helper()
	j, e := f.svc.Create(f.ctx, f.a, JobSpec{Kind: KindQuery, Operation: "query", Query: "SELECT Id, Name FROM Account"})
	if e != nil {
		f.t.Fatal(e)
	}
	if e = f.svc.ProcessQuery(f.ctx, &j, renew); e != nil {
		f.t.Fatal(e)
	}
	if j, e = f.svc.Get(f.ctx, f.a, KindQuery, j.ID); e != nil {
		f.t.Fatal(e)
	}
	return j
}

// pageOut is a results response as a writer that records the page headers.
type pageOut struct {
	bytes.Buffer
	next    string
	n       int
	told    bool
	lateHdr bool
}

func (p *pageOut) ResultPage(next string, n int) {
	p.next, p.n, p.told = next, n, true
	p.lateHdr = p.Len() > 0
}

func (f queryFixture) results(id, locator string, max int) (string, string, int) {
	f.t.Helper()
	var out pageOut
	next, n, e := f.svc.QueryResults(f.ctx, f.a, id, locator, max, &out)
	if e != nil {
		f.t.Fatal(e)
	}
	if !out.told || out.lateHdr || out.next != next || out.n != n {
		f.t.Fatalf("page header told %v late %v: %q/%d, returned %q/%d", out.told, out.lateHdr, out.next, out.n, next, n)
	}
	return out.String(), next, n
}

func TestQueryJobPages(t *testing.T) {
	f := setupQuery(t, 120)
	f.svc.QueryPageRows = 50
	j := f.run(nil)
	if j.State != StateJobComplete || j.RecordsProcessed != 120 {
		t.Fatalf("job %s %d", j.State, j.RecordsProcessed)
	}
	seen := map[string]int{}
	pages, locator := 0, ""
	for {
		body, next, n := f.results(j.ID, locator, 0)
		pages++
		lines := strings.Split(strings.TrimSuffix(body, "\n"), "\n")
		if lines[0] != `"Id","Name"` || len(lines)-1 != n {
			t.Fatalf("page %d: %d rows, header %q", pages, n, lines[0])
		}
		for _, l := range lines[1:] {
			seen[l]++
		}
		if next == "" {
			break
		}
		locator = next
	}
	if pages != 3 || len(seen) != 120 {
		t.Fatalf("%d pages, %d distinct rows", pages, len(seen))
	}
	for l, c := range seen {
		if c != 1 {
			t.Fatalf("row %s served %d times", l, c)
		}
	}
}

// Rows come out byte for byte as query-results.csv has them (D32-26).
func TestQueryResultsFormat(t *testing.T) {
	for _, file := range []string{"query-results.csv", "query-results-contact.csv"} {
		f := setupQuery(t, 0)
		want := string(readFixture(t, file))
		rd := NewReader(strings.NewReader(want), ',', "LF")
		header, e := rd.Header()
		if e != nil {
			t.Fatal(e)
		}
		f.rec.header = header
		for {
			cells, _, e := rd.Next()
			if e == io.EOF {
				break
			} else if e != nil {
				t.Fatal(e)
			}
			f.rec.rows = append(f.rec.rows, cells)
		}
		j := f.run(nil)
		if got, next, n := f.results(j.ID, "", 0); got != want || next != "" || n != len(f.rec.rows) {
			t.Fatalf("%s:\n%q\nwant\n%q (next %q, n %d)", file, got, want, next, n)
		}
	}
	// An empty result is the header alone.
	f := setupQuery(t, 0)
	j := f.run(nil)
	if got, next, n := f.results(j.ID, "", 0); got != "\"Id\",\"Name\"\n" || next != "" || n != 0 {
		t.Fatalf("empty: %q %q %d", got, next, n)
	}
}

func TestMaxRecordsSplitsPage(t *testing.T) {
	f := setupQuery(t, 120)
	f.svc.QueryPageRows = 50
	j := f.run(nil)
	type step struct {
		n    int
		next string
	}
	want := []step{{20, "1:20"}, {20, "1:40"}, {10, "2:0"}, {20, "2:20"}, {20, "2:40"}, {10, "3:0"}, {20, ""}}
	locator, row := "", 0
	for i, w := range want {
		body, next, n := f.results(j.ID, locator, 20)
		decoded, _ := base64.RawURLEncoding.DecodeString(next)
		if n != w.n || string(decoded) != w.next {
			t.Fatalf("step %d: %d rows, next %q, want %d %q", i, n, decoded, w.n, w.next)
		}
		lines := strings.Split(strings.TrimSuffix(body, "\n"), "\n")
		if first := fmt.Sprintf(`"%s","%s"`, f.rec.rows[row][0], f.rec.rows[row][1]); lines[1] != first {
			t.Fatalf("step %d starts at %q, want %q", i, lines[1], first)
		}
		row += n
		locator = next
	}
}

func TestQueryResultErrors(t *testing.T) {
	f := setupQuery(t, 3)
	j := f.run(nil)
	var out bytes.Buffer
	_, _, e := f.svc.QueryResults(f.ctx, f.a, j.ID, "zzzz", 0, &out)
	wantError(t, e, "query-bad-locator", "")
	for _, bad := range []string{encodeLocator(2, 0), encodeLocator(1, 9), "bG9jYXRvcg"} {
		if _, _, e = f.svc.QueryResults(f.ctx, f.a, j.ID, bad, 0, &out); e == nil || e.(*Error).Code != "INVALID_QUERY_VALUE" {
			t.Fatalf("locator %q: %v", bad, e)
		}
	}
	_, e = ParseMaxRecords("0")
	wantError(t, e, "query-max-records-zero", "")
	if n, e := ParseMaxRecords(""); n != 0 || e != nil {
		t.Fatal(n, e)
	}
	if out.Len() != 0 {
		t.Fatalf("an error wrote %q", out.String())
	}
	// Another user's job is unknown; an unfinished job has no results yet.
	if _, _, e = f.svc.QueryResults(f.ctx, f.b, j.ID, "", 0, &out); e == nil || e.(*Error).Code != "NOT_FOUND" {
		t.Fatalf("other user: %v", e)
	}
	open, e := f.svc.Create(f.ctx, f.a, JobSpec{Kind: KindQuery, Operation: "query", Query: "SELECT Id FROM Account"})
	if e != nil {
		t.Fatal(e)
	}
	if _, _, e = f.svc.QueryResults(f.ctx, f.a, open.ID, "", 0, &out); e == nil || e.(*Error).Code != "INVALIDJOBSTATE" {
		t.Fatalf("unfinished: %v", e)
	}
}

func TestQueryAbort(t *testing.T) {
	f := setupQuery(t, 120)
	f.svc.QueryPageRows = 50
	var id string
	renewals := 0
	renew := func() error {
		renewals++
		if renewals == 1 { // abort between pages
			if _, e := f.svc.SetState(f.ctx, f.a, KindQuery, id, StateAborted); e != nil {
				t.Fatal(e)
			}
		}
		return nil
	}
	j, e := f.svc.Create(f.ctx, f.a, JobSpec{Kind: KindQuery, Operation: "query", Query: "SELECT Id, Name FROM Account"})
	if e != nil {
		t.Fatal(e)
	}
	id = j.ID
	if e = f.svc.ProcessQuery(f.ctx, &j, renew); e != nil {
		t.Fatal(e)
	}
	got, _ := f.svc.Get(f.ctx, f.a, KindQuery, id)
	if got.State != StateAborted || got.RecordsProcessed != 50 || renewals != 1 {
		t.Fatalf("job %s, %d processed, %d renewals", got.State, got.RecordsProcessed, renewals)
	}
	// The page written before the abort stays readable.
	if _, next, n := f.results(id, "", 0); n != 50 || next != "" {
		t.Fatalf("aborted job serves %d rows, next %q", n, next)
	}
}

// A query that no longer binds fails the job with its message; a reclaimed
// job starts over from a new snapshot.
func TestQueryFailureAndReclaim(t *testing.T) {
	f := setupQuery(t, 3)
	f.rec.fail = &contract.APIError{Status: 400, Code: "INVALID_FIELD", Message: "No such column 'Gone__c' on entity 'Account'"}
	if j := f.run(nil); j.State != StateFailed || j.ErrorMessage != f.rec.fail.(*contract.APIError).Message {
		t.Fatalf("failed query: %s %q", j.State, j.ErrorMessage)
	}
	f.rec.fail = nil
	j, e := f.svc.Create(f.ctx, f.a, JobSpec{Kind: KindQuery, Operation: "query", Query: "SELECT Id, Name FROM Account"})
	if e != nil {
		t.Fatal(e)
	}
	f.svc.QueryPageRows = 2 // the first batch fills and writes page 1
	stop := fmt.Errorf("worker died")
	f.rec.between = func(int) { panic(stop) }
	func() {
		defer func() { recover() }()
		_ = f.svc.ProcessQuery(f.ctx, &j, nil)
	}()
	f.rec.between = nil
	if e = f.svc.ProcessQuery(f.ctx, &j, nil); e != nil {
		t.Fatal(e)
	}
	got, _ := f.svc.Get(f.ctx, f.a, KindQuery, j.ID)
	_, next, n1 := f.results(j.ID, "", 0)
	_, last, n2 := f.results(j.ID, next, 0)
	if got.State != StateJobComplete || got.RecordsProcessed != 3 || n1 != 2 || n2 != 1 || last != "" {
		t.Fatalf("reclaimed: %s %d processed, pages of %d and %d", got.State, got.RecordsProcessed, n1, n2)
	}
}

func (fakeQueryOps) EndChunk(ctx context.Context) error { return io.EOF }
