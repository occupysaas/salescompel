package platform

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"salescompel/internal/bulk"
	soqlpkg "salescompel/internal/soql"
)

// bulkAs resolves user's principal, as the token check would.
func bulkAs(t *testing.T, f writeFixture, user string) Principal {
	t.Helper()
	p := Principal{Tenant: f.tenant, User: user}
	if e := f.s.authorize(context.Background(), &p); e != nil {
		t.Fatal(e)
	}
	return p
}

// bulkRun creates, uploads, closes and processes one ingest job as p
// through the real record service, and returns the finished job.
func bulkRun(t *testing.T, f writeFixture, p Principal, spec bulk.JobSpec, body string) bulk.Job {
	t.Helper()
	ctx, svc := context.Background(), f.s.Bulk()
	spec.Kind = bulk.KindIngest
	j, e := svc.Create(ctx, p, spec)
	if e != nil {
		t.Fatal(e)
	}
	if e = svc.Upload(ctx, p, j.ID, strings.NewReader(body)); e != nil {
		t.Fatal(e)
	}
	if j, e = svc.SetState(ctx, p, bulk.KindIngest, j.ID, bulk.StateUploadComplete); e != nil {
		t.Fatal(e)
	}
	if e = svc.ProcessIngest(ctx, &j, nil); e != nil {
		t.Fatal(e)
	}
	if j, e = svc.Get(ctx, p, bulk.KindIngest, j.ID); e != nil {
		t.Fatal(e)
	}
	return j
}

func bulkFile(t *testing.T, f writeFixture, p Principal, id string, which bulk.ResultKind) string {
	t.Helper()
	var b bytes.Buffer
	if e := f.s.Bulk().IngestResults(context.Background(), p, id, which, &b); e != nil {
		t.Fatal(e)
	}
	return b.String()
}

// successIDs returns the sf__Id column of a successful file.
func successIDs(file string) []string {
	var ids []string
	rd := bulk.NewReader(strings.NewReader(file), ',', "LF")
	for {
		cells, _, e := rd.Next()
		if e != nil {
			return ids
		}
		ids = append(ids, cells[0])
	}
}

func queryAllAs(t *testing.T, f writeFixture, user, q string) []map[string]any {
	t.Helper()
	var res soqlpkg.Result
	if e := as(t, f, user, func(s *Store, p Principal) error {
		var e error
		res, e = s.recordTx(p).Query(context.Background(), q, soqlpkg.Options{IncludeDeleted: true})
		return e
	}); e != nil {
		t.Fatal(e)
	}
	return res.Records
}

func TestBulkIngestOperations(t *testing.T) {
	f := newWriteFixture(t)
	admin := bulkAs(t, f, f.user)
	j := bulkRun(t, f, admin, bulk.JobSpec{Object: "Account", Operation: "insert"}, "Name,Description\nBulk A,\"multi\nline, \"\"q\"\"\"\nBulk B,b\n")
	if j.State != bulk.StateJobComplete || j.RecordsProcessed != 2 || j.RecordsFailed != 0 {
		t.Fatalf("insert %+v\n%s", j, bulkFile(t, f, admin, j.ID, bulk.ResultFailed))
	}
	ids := successIDs(bulkFile(t, f, admin, j.ID, bulk.ResultSuccessful))
	if len(ids) != 2 || f.field("Account", ids[0], "Description") != "multi\nline, \"q\"" {
		t.Fatalf("inserted %v", ids)
	}
	j = bulkRun(t, f, admin, bulk.JobSpec{Object: "Account", Operation: "update"}, "Id,Description\n"+ids[1]+",changed\n")
	if j.RecordsFailed != 0 || f.field("Account", ids[1], "Description") != "changed" {
		t.Fatalf("update %+v", j)
	}
	// Upsert on a custom External ID field: creates, then updates the match.
	upsert := bulk.JobSpec{Object: "Account", Operation: "upsert", ExternalIDField: "Compat_Key__c"}
	j = bulkRun(t, f, admin, upsert, "Compat_Key__c,Name\nBK-1,Keyed one\nBK-2,Keyed two\n")
	if s := bulkFile(t, f, admin, j.ID, bulk.ResultSuccessful); j.RecordsFailed != 0 || strings.Count(s, `"true","BK-`) != 2 {
		t.Fatalf("upsert create %+v %s", j, s)
	}
	j = bulkRun(t, f, admin, upsert, "Compat_Key__c,Description\nbk-1,again\n")
	s := bulkFile(t, f, admin, j.ID, bulk.ResultSuccessful)
	if j.RecordsFailed != 0 || !strings.Contains(s, `"false","bk-1","again"`) {
		t.Fatalf("upsert update %+v %s", j, s)
	}
	// Delete moves the record to the recycle bin; hardDelete leaves nothing.
	j = bulkRun(t, f, admin, bulk.JobSpec{Object: "Account", Operation: "delete"}, "Id\n"+ids[0]+"\n")
	rows := queryAllAs(t, f, f.user, "SELECT Id, IsDeleted FROM Account WHERE Id = '"+ids[0]+"'")
	if j.RecordsFailed != 0 || len(rows) != 1 || rows[0]["IsDeleted"] != true {
		t.Fatalf("delete %+v %v", j, rows)
	}
	j = bulkRun(t, f, admin, bulk.JobSpec{Object: "Account", Operation: "hardDelete"}, "Id\n"+ids[1]+"\n")
	if rows = queryAllAs(t, f, f.user, "SELECT Id FROM Account WHERE Id = '"+ids[1]+"'"); j.RecordsFailed != 0 || len(rows) != 0 {
		t.Fatalf("hardDelete %+v %v\n%s", j, rows, bulkFile(t, f, admin, j.ID, bulk.ResultFailed))
	}
	// Without Modify All Data, hardDelete is refused at creation (D32-25).
	std := bulkAs(t, f, sharingUser(t, f, "bulk-std", "Standard User"))
	_, e := f.s.Bulk().Create(context.Background(), std, bulk.JobSpec{Kind: bulk.KindIngest, Object: "Account", Operation: "hardDelete"})
	var be *bulk.Error
	if !errors.As(e, &be) || be.Status != 400 || be.Code != "FEATURENOTENABLED" {
		t.Fatalf("hardDelete without Modify All Data: %v", e)
	}
}

// A bulk stage change runs the same Plan 38 rule and history as REST.
func TestBulkIngestOpportunityStage(t *testing.T) {
	f := newWriteFixture(t)
	admin := bulkAs(t, f, f.user)
	viaREST := mustCreate(t, f, f.user, "Opportunity", opportunityData())
	viaBulk := mustCreate(t, f, f.user, "Opportunity", opportunityData())
	opportunityUpdate(t, f, viaREST, map[string]any{"StageName": "Closed Won"})
	j := bulkRun(t, f, admin, bulk.JobSpec{Object: "Opportunity", Operation: "update"}, "Id,StageName\n"+viaBulk+",Closed Won\n")
	if j.RecordsFailed != 0 {
		t.Fatal(bulkFile(t, f, admin, j.ID, bulk.ResultFailed))
	}
	a, b := opportunityRow(t, f, viaREST), opportunityRow(t, f, viaBulk)
	for _, k := range []string{"StageName", "Probability", "IsClosed", "IsWon", "ForecastCategoryName"} {
		if fmt.Sprint(a[k]) != fmt.Sprint(b[k]) {
			t.Fatalf("%s: REST %v, bulk %v", k, a[k], b[k])
		}
	}
	if b["IsWon"] != true {
		t.Fatalf("stage rule did not run: %v", b)
	}
	history := func(id string) int {
		return f.setupCount("SELECT count(*) FROM public.opportunity_history WHERE tenant_id=$1 AND opportunity_id=$2", id)
	}
	if history(viaREST) != 2 || history(viaBulk) != 2 {
		t.Fatalf("history rows: REST %d, bulk %d", history(viaREST), history(viaBulk))
	}
}

// A field hidden from the creator fails the job at the header; a visible
// read-only field fails its rows with the REST error (Task 1: row stage).
func TestBulkIngestFieldAccess(t *testing.T) {
	f := newWriteFixture(t)
	user := sharingUser(t, f, "bulk-fls", "Standard User")
	ctx := context.Background()
	for _, sql := range []string{
		`UPDATE sc_setup.field_permissions g SET permissions_read=false,permissions_edit=false FROM sc_setup.profiles p WHERE p.tenant_id=$1 AND p.name='Standard User' AND g.tenant_id=p.tenant_id AND g.parent_id=p.permission_set_id AND g.field='Account.Phone'`,
		`UPDATE sc_setup.field_permissions g SET permissions_edit=false FROM sc_setup.profiles p WHERE p.tenant_id=$1 AND p.name='Standard User' AND g.tenant_id=p.tenant_id AND g.parent_id=p.permission_set_id AND g.field='Account.Website'`,
		"UPDATE sc_setup.revisions SET revision=revision+1 WHERE tenant_id=$1",
	} {
		if _, e := f.s.pool.Exec(ctx, sql, f.tenant); e != nil {
			t.Fatal(e)
		}
	}
	p := bulkAs(t, f, user)
	j := bulkRun(t, f, p, bulk.JobSpec{Object: "Account", Operation: "insert"}, "Name,Phone\nHidden,555\n")
	if j.State != bulk.StateFailed || j.ErrorMessage != "InvalidBatch : Field name not found : Phone" || j.RecordsProcessed != 0 {
		t.Fatalf("hidden field: %s %q", j.State, j.ErrorMessage)
	}
	_, restErr := createAs(t, f, user, "Account", map[string]any{"Name": "ReadOnly", "Website": "https://example.invalid"})
	code, _ := failure(errorBody(restErr))
	if code == "" {
		t.Fatalf("REST accepted a read-only field: %v", restErr)
	}
	j = bulkRun(t, f, p, bulk.JobSpec{Object: "Account", Operation: "insert"}, "Name,Website\nReadOnly,https://example.invalid\n")
	s := bulkFile(t, f, p, j.ID, bulk.ResultFailed)
	t.Logf("read-only field: %s", s)
	if j.State != bulk.StateJobComplete || j.RecordsFailed != 1 || !strings.Contains(s, `"","`+code+`:`) {
		t.Fatalf("read-only field: %s %d failed\n%s", j.State, j.RecordsFailed, s)
	}
}

// A record the creator cannot see by sharing fails its row with REST's code.
func TestBulkIngestSharing(t *testing.T) {
	f := newWriteFixture(t)
	setOWD(t, f, "Account", "None")
	user := sharingUser(t, f, "bulk-share", "Standard User")
	hidden := mustCreate(t, f, f.user, "Account", map[string]any{"Name": "Not yours"})
	code, _ := failure(errorBody(updateAs(t, f, user, "Account", hidden, map[string]any{"Description": "x"})))
	if code == "" {
		t.Fatal("REST updated a record the user cannot see")
	}
	p := bulkAs(t, f, user)
	j := bulkRun(t, f, p, bulk.JobSpec{Object: "Account", Operation: "update"}, "Id,Description\n"+hidden+",x\n")
	s := bulkFile(t, f, p, j.ID, bulk.ResultFailed)
	t.Logf("hidden record: %s", s)
	if j.RecordsFailed != 1 || !strings.Contains(s, `"","`+code+`:`) {
		t.Fatalf("hidden record: %d failed\n%s", j.RecordsFailed, s)
	}
}

// errorBody shapes a record service error like an error response body.
func errorBody(e error) any {
	var api *APIError
	if !errors.As(e, &api) {
		return nil
	}
	return []any{map[string]any{"errorCode": api.Code}}
}

// A creator deactivated after closing the job fails it, and no row runs.
func TestBulkIngestInactiveCreator(t *testing.T) {
	f := newWriteFixture(t)
	ctx, svc := context.Background(), f.s.Bulk()
	user := sharingUser(t, f, "bulk-gone", "Standard User")
	p := bulkAs(t, f, user)
	j, e := svc.Create(ctx, p, bulk.JobSpec{Kind: bulk.KindIngest, Object: "Account", Operation: "insert"})
	if e != nil {
		t.Fatal(e)
	}
	if e = svc.Upload(ctx, p, j.ID, strings.NewReader("Name\nNever\n")); e != nil {
		t.Fatal(e)
	}
	if j, e = svc.SetState(ctx, p, bulk.KindIngest, j.ID, bulk.StateUploadComplete); e != nil {
		t.Fatal(e)
	}
	if _, e = f.s.pool.Exec(ctx, "UPDATE sc_setup.users SET is_active=false WHERE tenant_id=$1 AND id=$2", f.tenant, user); e != nil {
		t.Fatal(e)
	}
	if e = svc.ProcessIngest(ctx, &j, nil); e != nil {
		t.Fatal(e)
	}
	if j.State != bulk.StateFailed || !strings.Contains(j.ErrorMessage, "not active") || j.RecordsProcessed != 0 {
		t.Fatalf("job %s %q processed %d", j.State, j.ErrorMessage, j.RecordsProcessed)
	}
}
