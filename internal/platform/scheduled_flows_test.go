package platform

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/flow"
	"salescompel/internal/metadata"
)

func requireScheduledDB(t *testing.T) {
	t.Helper()
	if os.Getenv("TEST_DATABASE_URL") == "" {
		t.Fatal("TEST_DATABASE_URL is required")
	}
}

func installScheduledPath(t *testing.T, f readFixture, object string) {
	t.Helper()
	ctx := t.Context()
	xml := "<Flow><label>Later</label><processType>AutoLaunchedFlow</processType><start><object>" + object + "</object><triggerType>RecordAfterSave</triggerType><recordTriggerType>Create</recordTriggerType><scheduledPaths><name>Later</name><timeSource>RecordTriggerEvent</timeSource><offsetNumber>1</offsetNumber><offsetUnit>Hours</offsetUnit><connector><targetReference>Step</targetReference></connector></scheduledPaths></start>" + relatedTask("") + "</Flow>"
	err := metadata.OwnerTx(ctx, f.s.pool, f.tenant, func(tx pgx.Tx) error {
		n, _, err := flow.AddVersion(ctx, tx, "FollowLater", []byte(xml), f.user)
		if err != nil {
			return err
		}
		rep, err := flow.Activate(ctx, tx, "FollowLater", n)
		if err == nil && !rep.Supported {
			return fmt.Errorf("activation: %v", rep.Reasons)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

func wantQueuedPaths(t *testing.T, f readFixture, want int) {
	t.Helper()
	var total, distinct int
	err := f.s.pool.QueryRow(t.Context(), `SELECT count(*),count(DISTINCT record_id) FILTER (WHERE state='pending' AND path_name='Later' AND run_as=$2 AND kind='path') FROM sc_flow.scheduled_items WHERE tenant_id=$1`, f.tenant, f.user).Scan(&total, &distinct)
	if err != nil || total != want || distinct != want {
		t.Fatalf("queued %d items for %d distinct records, want %d: %v", total, distinct, want, err)
	}
}

func TestScheduledPathRest(t *testing.T) {
	requireScheduledDB(t)
	f := newReadFixture(t)
	installScheduledPath(t, f, "Opportunity")
	id := f.created("Opportunity", f.oppBody("Later task"))
	wantQueuedPaths(t, f, 1)
	wantRelatedTasks(t, f, id)
	s, err := OpenSchedulerWorker(t.Context(), os.Getenv("TEST_RECORDS_URL"), os.Getenv("TEST_IDENTITY_URL"), 1)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	w := s.schedulerWorker(0)
	var due time.Time
	if err := f.s.pool.QueryRow(t.Context(), "SELECT due_at FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND record_id=$2", f.tenant, id).Scan(&due); err != nil {
		t.Fatal(err)
	}
	w.Now = func() time.Time { return due.Add(time.Second) }
	w.TenantScope = f.tenant
	if did, err := w.RunOnce(t.Context()); err != nil || !did {
		t.Fatalf("worker turn: did=%v err=%v", did, err)
	}
	wantQueuedPaths(t, f, 0)
	wantRelatedTasks(t, f, id, "Later task")
}

func TestScheduledPathCollections(t *testing.T) {
	requireScheduledDB(t)
	f := newReadFixture(t)
	installScheduledPath(t, f, "Opportunity")
	results := collectionRows(t, f, "POST", []map[string]any{f.oppRow("one"), f.oppRow("two")})
	for _, r := range results {
		if r.(map[string]any)["success"] != true {
			t.Fatal(results)
		}
	}
	wantQueuedPaths(t, f, 2)
}

func TestScheduledPathBulk(t *testing.T) {
	requireScheduledDB(t)
	f := newReadFixture(t)
	installScheduledPath(t, f, "Opportunity")
	var csv strings.Builder
	csv.WriteString("Name,StageName,CloseDate,AccountId\n")
	for i := range 400 {
		fmt.Fprintf(&csv, "Scheduled %03d,Prospecting,2027-01-01,%s\n", i, f.account)
	}
	id := f.closedIngest(`{"object":"Opportunity","operation":"insert"}`, csv.String())
	f.runBulkJob(id)
	job := f.bulkMap(f.bulkJSON("GET", "jobs/ingest/"+id, ""), 200)
	if job["state"] != "JobComplete" || job["numberRecordsProcessed"] != float64(400) || job["numberRecordsFailed"] != float64(0) {
		t.Fatal(job)
	}
	wantQueuedPaths(t, f, 400)
}

func TestScheduledPathDataLoadQueuesNothing(t *testing.T) {
	requireScheduledDB(t)
	f := newLoadFixture(t, map[string]string{"Account.csv": "Id,Name\n001000000000001AAA,Scheduled import\n"})
	rest := readFixture{t: t, s: f.s, h: NewHandler(f.s, ""), tenant: f.p.Tenant, user: f.p.User, token: "token-" + f.p.Tenant}
	installScheduledPath(t, rest, "Account")
	res, err := f.s.Load(f.ctx, f.opts())
	if err != nil || res.Exit != 0 {
		t.Fatal(res.Exit, err)
	}
	if n := f.count("SELECT count(*) FROM public.accounts WHERE tenant_id=$1 AND name='Scheduled import'"); n != 1 {
		t.Fatal(n)
	}
	wantQueuedPaths(t, rest, 0)
	rest.created("Account", `{"Name":"Scheduled REST control"}`)
	wantQueuedPaths(t, rest, 1)
}
