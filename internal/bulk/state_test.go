package bulk

import (
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
)

var allStates = []State{StateOpen, StateUploadComplete, StateInProgress, StateJobComplete, StateFailed, StateAborted}

func TestTransitions(t *testing.T) {
	f := setup(t)
	allowed := map[[2]State]bool{
		{StateOpen, StateUploadComplete}: true, {StateOpen, StateAborted}: true, {StateOpen, StateJobComplete}: true,
		{StateUploadComplete, StateInProgress}: true, {StateUploadComplete, StateAborted}: true,
		{StateInProgress, StateJobComplete}: true, {StateInProgress, StateFailed}: true, {StateInProgress, StateAborted}: true,
	}
	for _, from := range allStates {
		for _, to := range allStates {
			t.Run(fmt.Sprintf("%s-%s", from, to), func(t *testing.T) {
				j := f.ingest(f.a)
				if _, e := f.owner.Exec(f.ctx, "UPDATE sc_bulk.jobs SET state=$3 WHERE tenant_id=$1 AND id=$2", f.tenant, j.ID, string(from)); e != nil {
					t.Fatal(e)
				}
				var moved Job
				e := f.svc.tenantTx(f.ctx, f.tenant, func(tx pgx.Tx) error {
					var e error
					if moved, e = loadJob(f.ctx, tx, f.tenant, j.ID, true); e != nil {
						return e
					}
					return transition(f.ctx, tx, &moved, to, f.svc.now())
				})
				if allowed[[2]State{from, to}] {
					if e != nil {
						t.Fatal(e)
					}
					stored, _ := f.svc.Get(f.ctx, f.a, KindIngest, j.ID)
					if stored.State != to || moved.State != to {
						t.Fatalf("state %s / %s, want %s", stored.State, moved.State, to)
					}
					if terminal(to) != (stored.FinishedDate != nil) {
						t.Fatalf("finished date %v for %s", stored.FinishedDate, to)
					}
					return
				}
				var be *Error
				want := "Job State cannot be update to '" + string(to)
				if !errors.As(e, &be) || be.Status != 400 || be.Code != "INVALIDJOBSTATE" || be.Message != want {
					t.Fatalf("%s -> %s: %v", from, to, e)
				}
			})
		}
	}
	// A new row may start only Open (ingest) or UploadComplete (query, or a
	// multipart ingest create).
	for _, to := range allStates {
		j := Job{Tenant: f.tenant, Kind: KindIngest, Object: "Account", Operation: "insert", CreatedByID: f.a.User}
		e := f.svc.tenantTx(f.ctx, f.tenant, func(tx pgx.Tx) error {
			var e error
			if j.ID, e = newJobID(); e != nil {
				return e
			}
			return transition(f.ctx, tx, &j, to, f.svc.now())
		})
		if ok := to == StateOpen || to == StateUploadComplete; ok != (e == nil) {
			t.Fatalf("create in %s: %v", to, e)
		}
	}
}

func TestEventsWrittenWithTransition(t *testing.T) {
	f := setup(t)
	j := f.ingest(f.a)
	f.upload(f.a, j.ID, "Name\nx\n")
	if _, e := f.svc.SetState(f.ctx, f.a, KindIngest, j.ID, StateUploadComplete); e != nil {
		t.Fatal(e)
	}
	rollback := errors.New("roll back")
	e := f.svc.tenantTx(f.ctx, f.tenant, func(tx pgx.Tx) error {
		k, e := loadJob(f.ctx, tx, f.tenant, j.ID, true)
		if e != nil {
			return e
		}
		if e = transition(f.ctx, tx, &k, StateInProgress, f.svc.now()); e != nil {
			return e
		}
		return rollback
	})
	if !errors.Is(e, rollback) {
		t.Fatal(e)
	}
	f.move(j.ID, StateInProgress)
	f.move(j.ID, StateJobComplete)
	if e := f.svc.Delete(f.ctx, f.a, KindIngest, j.ID); e != nil {
		t.Fatal(e)
	}
	other := f.ingest(f.b)
	rows, e := f.owner.Query(f.ctx, "SELECT seq,job_id,state,published_at IS NULL FROM sc_bulk.job_events WHERE tenant_id=$1 ORDER BY seq", f.tenant)
	if e != nil {
		t.Fatal(e)
	}
	var got []string
	for rows.Next() {
		var seq int64
		var job, state string
		var unpublished bool
		if e = rows.Scan(&seq, &job, &state, &unpublished); e != nil {
			t.Fatal(e)
		}
		if !unpublished {
			t.Fatal("event published")
		}
		got = append(got, fmt.Sprintf("%d %s %s", seq, job, state))
	}
	if e = rows.Err(); e != nil {
		t.Fatal(e)
	}
	want := []string{"1 " + j.ID + " Open", "2 " + j.ID + " UploadComplete", "3 " + j.ID + " InProgress", "4 " + j.ID + " JobComplete", "5 " + j.ID + " Deleted", "6 " + other.ID + " Open"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("events\n got %v\nwant %v", got, want)
	}
}

func TestList(t *testing.T) {
	f := setup(t)
	a1, a2 := f.ingest(f.a), f.ingest(f.a)
	f.ingest(f.b)
	if _, e := f.svc.Create(f.ctx, f.a, JobSpec{Kind: KindQuery, Operation: "query", Query: "SELECT Id FROM Account"}); e != nil {
		t.Fatal(e)
	}
	ids := func(p ListPage) []string {
		var out []string
		for _, j := range p.Records {
			out = append(out, j.ID)
		}
		return out
	}
	page, e := f.svc.List(f.ctx, f.a, KindIngest, ListFilter{})
	if e != nil || !page.Done || page.NextLocator != "" || len(page.Records) != 2 {
		t.Fatal(page, e)
	}
	if got := ids(page); !(got[0] == a1.ID && got[1] == a2.ID || got[0] == a2.ID && got[1] == a1.ID) {
		t.Fatalf("ids %v", got)
	}
	if keys, want := page.Records[0].InfoView(ViewList).Keys(), listItemKeys(t, "ingest-list.json"); !reflect.DeepEqual(keys, want) {
		t.Fatalf("list item keys\n got %v\nwant %v", keys, want)
	}
	if page, e = f.svc.List(f.ctx, f.admin, KindIngest, ListFilter{}); e != nil || len(page.Records) != 3 {
		t.Fatal(page, e)
	}
	if page, e = f.svc.List(f.ctx, f.a, KindQuery, ListFilter{}); e != nil || len(page.Records) != 1 {
		t.Fatal(page, e)
	}
	if keys, want := page.Records[0].InfoView(ViewList).Keys(), listItemKeys(t, "query-list.json"); !reflect.DeepEqual(keys, want) {
		t.Fatalf("query list item keys\n got %v\nwant %v", keys, want)
	}
	yes, no := true, false
	for _, c := range []struct {
		filter ListFilter
		n      int
	}{
		{ListFilter{JobType: "V2Ingest", IsPkChunkingEnabled: &no}, 2},
		{ListFilter{JobType: "Classic"}, 0},
		{ListFilter{JobType: "V2Query"}, 0},
		{ListFilter{IsPkChunkingEnabled: &yes}, 0},
		{ListFilter{ConcurrencyMode: "Parallel"}, 2},
		{ListFilter{ConcurrencyMode: "Serial"}, 0},
	} {
		if page, e = f.svc.List(f.ctx, f.a, KindIngest, c.filter); e != nil || len(page.Records) != c.n || !page.Done {
			t.Fatalf("%+v: %v %v", c.filter, page, e)
		}
	}
	// Paging by locator returns every job once.
	f.svc.ListPageSize = 1
	seen := map[string]bool{}
	filter := ListFilter{}
	for i := 0; ; i++ {
		if page, e = f.svc.List(f.ctx, f.admin, KindIngest, filter); e != nil || len(page.Records) != 1 || i > 3 {
			t.Fatal(page, e)
		}
		seen[page.Records[0].ID] = true
		if page.Done {
			break
		}
		filter.Locator = page.NextLocator
	}
	if len(seen) != 3 {
		t.Fatalf("paged %d jobs", len(seen))
	}
	wantError(t, mustFail(f.svc.List(f.ctx, f.a, KindIngest, ListFilter{Locator: "zzz"})), "list-bad-locator", "")
}

func listItemKeys(t *testing.T, file string) []string {
	t.Helper()
	b := readFixture(t, file)
	var doc struct {
		Response struct {
			Body struct {
				Records []rawJSON `json:"records"`
			} `json:"body"`
		} `json:"response"`
	}
	unmarshal(t, b, &doc)
	// The first record that is not an upsert (no externalIdFieldName).
	for _, r := range doc.Response.Body.Records {
		if keys := orderedKeys(t, r); !strings.Contains(strings.Join(keys, ","), "externalIdFieldName") {
			return keys
		}
	}
	t.Fatalf("%s has no plain record", file)
	return nil
}

// A job deleted while it runs stops the run like an abort.
func TestLockRunningDeletedJob(t *testing.T) {
	f := setup(t)
	j := Job{Tenant: f.tenant, ID: "750000000000099AAA"}
	e := f.svc.tenantTx(f.ctx, f.tenant, func(tx pgx.Tx) error { return lockRunning(f.ctx, tx, &j) })
	if !errors.Is(e, errStopped) {
		t.Fatalf("lockRunning of a missing job: %v", e)
	}
}
