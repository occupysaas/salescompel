package bulk

import (
	"encoding/json"
	"errors"
	"io"
	"reflect"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/bulk/bulkstore"
)

func TestCreateIngestOpen(t *testing.T) {
	f := setup(t)
	j := f.ingest(f.a)
	if j.State != StateOpen || len(j.ID) != 18 || !strings.HasPrefix(j.ID, "750") {
		t.Fatalf("job %+v", j)
	}
	got, e := f.svc.Get(f.ctx, f.a, KindIngest, j.ID)
	if e != nil {
		t.Fatal(e)
	}
	want := fixtureKeys(t, "ingest-info-open.json")
	if keys := got.InfoView(ViewGet).Keys(); !reflect.DeepEqual(keys, want) {
		t.Fatalf("GET keys\n got %v\nwant %v", keys, want)
	}
	info := got.Info()
	if len(info) != len(want) {
		t.Fatalf("Info() has %d keys, want %d", len(info), len(want))
	}
	for _, k := range want {
		if _, ok := info[k]; !ok {
			t.Fatalf("Info() lacks %q", k)
		}
	}
	if keys := j.InfoView(ViewCreate).Keys(); !reflect.DeepEqual(keys, fixtureKeys(t, "ingest-create.json")) {
		t.Fatalf("create keys %v", keys)
	}
	b, _ := json.Marshal(got.InfoView(ViewGet))
	for _, frag := range []string{`"apiVersion":65.0`, `"createdDate":"2026-12-09T08:25:02.000+0000"`, `"contentUrl":"services/data/v65.0/jobs/ingest/` + j.ID + `/batches"`,
		`"concurrencyMode":"Parallel"`, `"jobType":"V2Ingest"`, `"columnDelimiter":"COMMA"`, `"lineEnding":"LF"`, `"isPkChunkingSupported":false`, `"createdById":"005000000000001AAA"`} {
		if !strings.Contains(string(b), frag) {
			t.Fatalf("%s lacks %s", b, frag)
		}
	}
	// After the upload the counts appear (ingest-info-open.json's table).
	f.upload(f.a, j.ID, "Name\nx\n")
	got, _ = f.svc.Get(f.ctx, f.a, KindIngest, j.ID)
	if _, ok := got.Info()["numberRecordsProcessed"]; !ok {
		t.Fatal("no counts after upload")
	}

	q, e := f.svc.Create(f.ctx, f.a, JobSpec{Kind: KindQuery, Operation: "query", Query: "SELECT Id, Name FROM Account"})
	if e != nil {
		t.Fatal(e)
	}
	if q.State != StateUploadComplete || q.Object != "Account" {
		t.Fatalf("query job %+v", q)
	}
	if keys := q.InfoView(ViewCreate).Keys(); !reflect.DeepEqual(keys, fixtureKeys(t, "query-create.json")) {
		t.Fatalf("query create keys %v", keys)
	}
	if keys := q.InfoView(ViewGet).Keys(); !reflect.DeepEqual(keys, fixtureKeys(t, "query-info-complete.json")) {
		t.Fatalf("query GET keys %v", keys)
	}
}

func TestCreateRejects(t *testing.T) {
	f := setup(t)
	ingest := func(object, op string) JobSpec { return JobSpec{Kind: KindIngest, Object: object, Operation: op} }
	query := func(op, soql string) JobSpec { return JobSpec{Kind: KindQuery, Operation: op, Query: soql} }
	upsert := func(object, field string) JobSpec {
		s := ingest(object, "upsert")
		s.ExternalIDField = field
		return s
	}
	cases := []struct {
		name string
		spec JobSpec
	}{
		{"bad-operation", ingest("Account", "merge")},
		{"bad-operation-case", ingest("Account", "INSERT")},
		{"no-operation", ingest("Account", "")},
		{"no-object", ingest("", "insert")},
		{"bad-object", ingest("Nope__c", "insert")},
		{"non-writable-object", ingest("AccountHistory", "insert")},
		{"bad-content-type", JobSpec{Kind: KindIngest, Object: "Account", Operation: "insert", ContentType: "JSON"}},
		{"bad-external-id-field", upsert("Contact", "Nope__c")},
		{"external-id-not-indexed", upsert("Contact", "LastName")},
		{"upsert-without-external-id", upsert("Contact", "")},
		{"hard-delete-not-permitted", ingest("Account", "hardDelete")},
		{"bad-soql", query("query", "SELEC Id FROM Account")},
		{"bad-soql-object", query("query", "SELECT Id FROM Nope__c")},
		{"bad-soql-field", query("query", "SELECT Nope__c FROM Account")},
		{"child-subquery", query("query", "SELECT Id, (SELECT Id FROM Contacts) FROM Account WHERE Name LIKE 'P32 Obs V%'")},
		{"aggregate-count", query("query", "SELECT COUNT() FROM Account WHERE Name LIKE 'P32 Obs%'")},
		{"aggregate-group-by", query("query", "SELECT Type, COUNT(Id) c, SUM(AnnualRevenue) s FROM Account WHERE Name LIKE 'P32 Obs%' GROUP BY Type")},
		{"soql-offset", query("query", "SELECT Id FROM Account WHERE Name LIKE 'P32 Obs%' ORDER BY Id LIMIT 3 OFFSET 1")},
		{"query-bad-operation", query("insert", "SELECT Id FROM Account")},
		{"query-no-query", query("query", "")},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, e := f.svc.Create(f.ctx, f.a, c.spec)
			wantError(t, e, c.name, "")
		})
	}
	// The JSON position in the observed message belongs to the HTTP layer,
	// which has the request body; the service names the fault without it.
	for _, c := range []struct {
		name string
		spec JobSpec
	}{
		{"bad-delimiter", JobSpec{Kind: KindIngest, Object: "Account", Operation: "insert", ColumnDelimiter: "COLON"}},
		{"bad-line-ending", JobSpec{Kind: KindIngest, Object: "Account", Operation: "insert", LineEnding: "CR"}},
		{"query-bad-delimiter", JobSpec{Kind: KindQuery, Operation: "query", Query: "SELECT Id FROM Account", ColumnDelimiter: "comma"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			_, e := f.svc.Create(f.ctx, f.a, c.spec)
			o := observed(t, c.name)
			be, ok := e.(*Error)
			if !ok || be.Status != o.Status || be.Code != o.ErrorCode || !strings.HasPrefix(o.Message, be.Message) || be.Message == "" {
				t.Fatalf("got %v, want %d %s prefix of %q", e, o.Status, o.ErrorCode, o.Message)
			}
		})
	}
	// Modify All Data may hard delete; the object name takes the catalog's case.
	j, e := f.svc.Create(f.ctx, f.admin, JobSpec{Kind: KindIngest, Object: "account", Operation: "hardDelete"})
	if e != nil || j.Object != "Account" {
		t.Fatal(j, e)
	}
	// An insert job ignores externalIdFieldName.
	j, e = f.svc.Create(f.ctx, f.a, JobSpec{Kind: KindIngest, Object: "Account", Operation: "insert", ExternalIDField: "Compat_Key__c"})
	if e != nil || j.ExternalIDField != "" {
		t.Fatal(j, e)
	}
	j, e = f.svc.Create(f.ctx, f.a, upsert("contact", "ext__C"))
	if e != nil || j.ExternalIDField != "Ext__c" || j.Object != "Contact" {
		t.Fatal(j, e)
	}
}

func TestUploadOnlyWhenOpen(t *testing.T) {
	f := setup(t)
	j := f.ingest(f.a)
	f.upload(f.a, j.ID, "Name\nfirst\n")
	wantError(t, f.svc.Upload(f.ctx, f.a, j.ID, strings.NewReader("Name\nsecond\n")), "second-upload", j.ID)
	if _, e := f.svc.SetState(f.ctx, f.a, KindIngest, j.ID, StateUploadComplete); e != nil {
		t.Fatal(e)
	}
	f.move(j.ID, StateInProgress)
	wantError(t, f.svc.Upload(f.ctx, f.a, j.ID, strings.NewReader("Name\nlate\n")), "upload-when-closed", "")
	f.move(j.ID, StateJobComplete)
	wantError(t, f.svc.Upload(f.ctx, f.a, j.ID, strings.NewReader("Name\nlate\n")), "upload-when-complete", "")
	// The first upload stays.
	if got := f.read(j.ID); got != "Name\nfirst\n" {
		t.Fatalf("upload = %q", got)
	}
	// A query job has no batches resource.
	q, _ := f.svc.Create(f.ctx, f.a, JobSpec{Kind: KindQuery, Operation: "query", Query: "SELECT Id FROM Account"})
	wantError(t, f.svc.Upload(f.ctx, f.a, q.ID, strings.NewReader("x")), "unknown-job-upload", "")
}

func TestUploadChunksAndLimit(t *testing.T) {
	f := setup(t)
	j := f.ingest(f.a)
	body := strings.Repeat("Name\n", (3*bulkstore.ChunkBytes)/5+7)
	f.upload(f.a, j.ID, body)
	if got := f.read(j.ID); got != body {
		t.Fatalf("read %d bytes, want %d", len(got), len(body))
	}
	if f.svc.uploadLimit() != MaxUploadBytes || MaxUploadBytes != 100<<20 {
		t.Fatal("default upload limit is not 100 MB")
	}
	f.svc.UploadLimit = 2*bulkstore.ChunkBytes + 10
	k := f.ingest(f.a)
	e := f.svc.Upload(f.ctx, f.a, k.ID, &zeros{n: f.svc.UploadLimit + 1})
	var be *Error
	if !errors.As(e, &be) || be.Status != 413 || be.Code != "BULK_API_ERROR" {
		t.Fatalf("over the limit: %v", e)
	}
	// Nothing was kept: an upload within the limit is still accepted.
	f.upload(f.a, k.ID, "Name\nx\n")
	// An empty upload is content (D32-19): the close succeeds.
	m := f.ingest(f.a)
	f.upload(f.a, m.ID, "")
	if _, e := f.svc.SetState(f.ctx, f.a, KindIngest, m.ID, StateUploadComplete); e != nil {
		t.Fatal(e)
	}
}

func TestSetStateErrors(t *testing.T) {
	f := setup(t)
	j := f.ingest(f.a)
	wantError(t, mustFail(f.svc.SetState(f.ctx, f.a, KindIngest, j.ID, StateUploadComplete)), "close-without-upload", j.ID)
	for name, to := range map[string]State{"bad-state-change": StateJobComplete, "bad-state-change-inprogress": StateInProgress, "bad-state-change-failed": StateFailed, "bad-state-change-open": StateOpen} {
		wantError(t, mustFail(f.svc.SetState(f.ctx, f.a, KindIngest, j.ID, to)), name, "")
	}
	wantError(t, mustFail(f.svc.SetState(f.ctx, f.a, KindIngest, j.ID, "Foo")), "bad-state-value", "")
	f.upload(f.a, j.ID, "Name\nx\n")
	closed, e := f.svc.SetState(f.ctx, f.a, KindIngest, j.ID, StateUploadComplete)
	if e != nil || closed.State != StateUploadComplete {
		t.Fatal(closed, e)
	}
	if keys, want := closed.InfoView(ViewState).Keys(), variantKeys(t, "ingest-info-complete.json", "upload-complete-patch-response"); !reflect.DeepEqual(keys, want) {
		t.Fatalf("PATCH keys\n got %v\nwant %v", keys, want)
	}
	wantError(t, mustFail(f.svc.SetState(f.ctx, f.a, KindIngest, j.ID, StateUploadComplete)), "close-twice", "")
	f.move(j.ID, StateInProgress)
	f.move(j.ID, StateJobComplete)
	wantError(t, mustFail(f.svc.SetState(f.ctx, f.a, KindIngest, j.ID, StateAborted)), "abort-completed-ingest", "")
	q, _ := f.svc.Create(f.ctx, f.a, JobSpec{Kind: KindQuery, Operation: "query", Query: "SELECT Id FROM Account"})
	wantError(t, mustFail(f.svc.SetState(f.ctx, f.a, KindQuery, q.ID, StateUploadComplete)), "query-set-uploadcomplete", "")
	wantError(t, mustFail(f.svc.SetState(f.ctx, f.a, KindQuery, q.ID, StateJobComplete)), "query-state-bad", "")
	aborted, e := f.svc.SetState(f.ctx, f.a, KindQuery, q.ID, StateAborted)
	if e != nil || aborted.State != StateAborted || aborted.FinishedDate == nil {
		t.Fatal(aborted, e)
	}
	// The kind is part of the address: an ingest id under /jobs/query is unknown.
	wantError(t, mustFail(f.svc.Get(f.ctx, f.a, KindQuery, j.ID)), "unknown-job-query", "")
}

func TestOtherUserNotFound(t *testing.T) {
	f := setup(t)
	j := f.ingest(f.a)
	f.upload(f.a, j.ID, "Name\nx\n")
	wantError(t, mustFail(f.svc.Get(f.ctx, f.b, KindIngest, j.ID)), "unknown-job", "")
	wantError(t, mustFail(f.svc.SetState(f.ctx, f.b, KindIngest, j.ID, StateAborted)), "unknown-job-patch", "")
	wantError(t, f.svc.Delete(f.ctx, f.b, KindIngest, j.ID), "unknown-job-delete", "")
	wantError(t, f.svc.Upload(f.ctx, f.b, j.ID, strings.NewReader("Name\ny\n")), "unknown-job-upload", "")
	page, e := f.svc.List(f.ctx, f.b, KindIngest, ListFilter{})
	if e != nil || len(page.Records) != 0 {
		t.Fatal(page, e)
	}
	got, e := f.svc.Get(f.ctx, f.a, KindIngest, j.ID)
	if e != nil || got.State != StateOpen || f.read(j.ID) != "Name\nx\n" {
		t.Fatal(got, e)
	}
	// View All Data or Modify All Data sees every job (D32-05).
	if _, e = f.svc.Get(f.ctx, f.admin, KindIngest, j.ID); e != nil {
		t.Fatal(e)
	}
	wantError(t, mustFail(f.svc.Get(f.ctx, f.a, KindIngest, "abc")), "unknown-job-malformed-id", "")
}

func TestDeleteOnlyFinished(t *testing.T) {
	f := setup(t)
	j := f.ingest(f.a)
	f.upload(f.a, j.ID, "Name\nx\n")
	wantError(t, f.svc.Delete(f.ctx, f.a, KindIngest, j.ID), "delete-open-job", "")
	if _, e := f.svc.SetState(f.ctx, f.a, KindIngest, j.ID, StateAborted); e != nil {
		t.Fatal(e)
	}
	if e := f.svc.Delete(f.ctx, f.a, KindIngest, j.ID); e != nil {
		t.Fatal(e)
	}
	wantError(t, mustFail(f.svc.Get(f.ctx, f.a, KindIngest, j.ID)), "deleted-job-get", "")
	var files int
	if e := f.owner.QueryRow(f.ctx, "SELECT count(*) FROM sc_bulk.files WHERE tenant_id=$1 AND job_id=$2", f.tenant, j.ID).Scan(&files); e != nil || files != 0 {
		t.Fatal(files, e)
	}
}

func TestRoleCreator(t *testing.T) {
	f := setup(t)
	j := f.ingest(f.role)
	var user *string
	var role string
	if e := f.owner.QueryRow(f.ctx, "SELECT created_by_id,creator_role FROM sc_bulk.jobs WHERE tenant_id=$1 AND id=$2", f.tenant, j.ID).Scan(&user, &role); e != nil {
		t.Fatal(e)
	}
	if user != nil || role != "admin" || j.CreatorRole != "admin" || j.CreatedByID != "" {
		t.Fatalf("creator user=%v role=%q job=%+v", user, role, j)
	}
	if _, e := f.svc.Get(f.ctx, f.role, KindIngest, j.ID); e != nil {
		t.Fatal(e)
	}
	wantError(t, mustFail(f.svc.Get(f.ctx, f.a, KindIngest, j.ID)), "unknown-job", "")
	// A user job is not the role's own; the role here has Modify All Data.
	k := f.ingest(f.a)
	if _, e := f.svc.Get(f.ctx, f.role, KindIngest, k.ID); e != nil {
		t.Fatal(e)
	}
}

// move applies a worker-side transition in its own tenant transaction.
func (f fixture) move(id string, to State) {
	f.t.Helper()
	e := f.svc.tenantTx(f.ctx, f.tenant, func(tx pgx.Tx) error {
		j, e := loadJob(f.ctx, tx, f.tenant, id, true)
		if e != nil {
			return e
		}
		return transition(f.ctx, tx, &j, to, f.svc.now())
	})
	if e != nil {
		f.t.Fatal(e)
	}
}

// read returns the stored upload of a job.
func (f fixture) read(id string) string {
	f.t.Helper()
	var out []byte
	e := f.svc.tenantTx(f.ctx, f.tenant, func(tx pgx.Tx) error {
		var e error
		out, e = io.ReadAll(f.svc.Files.Open(f.ctx, tx, uploadKey(f.tenant, id)))
		return e
	})
	if e != nil {
		f.t.Fatal(e)
	}
	return string(out)
}

func mustFail[T any](_ T, e error) error { return e }

// zeros is an endless body of n bytes that is never held in memory.
type zeros struct{ n int64 }

func (z *zeros) Read(p []byte) (int, error) {
	if z.n <= 0 {
		return 0, io.EOF
	}
	if int64(len(p)) > z.n {
		p = p[:z.n]
	}
	for i := range p {
		p[i] = 'a'
	}
	z.n -= int64(len(p))
	return len(p), nil
}
