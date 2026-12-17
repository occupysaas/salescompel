package bulk

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/contract"
	"salescompel/internal/fieldtype"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
)

// recCall is one record operation the fake saw succeed.
type recCall struct {
	op, object, target string
	data               map[string]any
}

// fakeRecords runs each chunk in a real tenant transaction (the bulk tables
// are real) and records the record operations of chunks that committed.
// fail decides a row's answer from its key (the Name, LastName or target).
type fakeRecords struct {
	pool *pgxpool.Pool
	mu   sync.Mutex
	// committed holds the calls of committed chunks; within counts Within calls.
	committed []recCall
	within    int
	fail      func(ctx context.Context, key string) error
	// describe, when set, runs at each Describe and may refuse it.
	describe func(ctx context.Context) error
	ids      int
}

func (f *fakeRecords) Describe(ctx context.Context, _ policy.Principal, object string) (metadata.Object, error) {
	if f.describe != nil {
		if e := f.describe(ctx); e != nil {
			return metadata.Object{}, e
		}
	}
	fld := func(name string, kind fieldtype.Kind, typ string, ext bool) metadata.Field {
		return metadata.Field{Name: name, Type: typ, ExternalID: ext, Createable: true, Updateable: true, Nillable: true,
			Precision: 18, Scale: 2, Options: metadata.Options{Kind: kind}}
	}
	account := "Account"
	lookup := fld("AccountId", fieldtype.Lookup, "reference", false)
	lookup.ReferenceTo, lookup.RelationshipName = []string{"Account"}, &account
	objects := []metadata.Object{
		{Name: "Account", Createable: true, Updateable: true, Deletable: true, Fields: []metadata.Field{
			fld("Id", fieldtype.Text, "id", false), fld("Name", fieldtype.Text, "string", false), fld("Description", fieldtype.Text, "textarea", false),
			fld("AnnualRevenue", fieldtype.Currency, "currency", false), fld("Compat_Key__c", fieldtype.Text, "string", true)}},
		{Name: "Contact", Createable: true, Updateable: true, Deletable: true, Fields: []metadata.Field{
			fld("Id", fieldtype.Text, "id", false), fld("LastName", fieldtype.Text, "string", false), fld("Email", fieldtype.Email, "email", true), lookup}},
		{Name: "Attachment", Createable: true, Updateable: true, Deletable: true, Fields: []metadata.Field{
			fld("Id", fieldtype.Text, "id", false), fld("Name", fieldtype.Text, "string", false), fld("Body", fieldtype.Text, "base64", false)}},
	}
	for _, o := range objects {
		if strings.EqualFold(o.Name, object) {
			return o, nil
		}
	}
	return metadata.Object{}, fmt.Errorf("describe %s: %w", object, ErrUnknownObject)
}

func (f *fakeRecords) Within(ctx context.Context, p policy.Principal, fn func(pgx.Tx, func(pgx.Tx) RecordOps) error) error {
	f.mu.Lock()
	f.within++
	f.mu.Unlock()
	var pending []recCall
	e := pgx.BeginFunc(ctx, f.pool, func(tx pgx.Tx) error {
		if _, e := tx.Exec(ctx, "select set_config('salescompel.tenant_id',$1,true)", p.Tenant); e != nil {
			return e
		}
		return fn(tx, func(pgx.Tx) RecordOps { return &fakeOps{f: f, pending: &pending} })
	})
	if e == nil {
		f.mu.Lock()
		f.committed = append(f.committed, pending...)
		f.mu.Unlock()
	}
	return e
}

func (f *fakeRecords) Snapshot(context.Context, policy.Principal, func(RecordOps) error) error {
	return fmt.Errorf("fakeRecords: no queries")
}

func (f *fakeRecords) calls(op string) []recCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []recCall
	for _, c := range f.committed {
		if op == "" || c.op == op {
			out = append(out, c)
		}
	}
	return out
}

type fakeOps struct {
	f       *fakeRecords
	pending *[]recCall
}

func (o *fakeOps) do(ctx context.Context, c recCall) error {
	key := c.target
	for _, k := range []string{"Name", "LastName"} {
		if v, ok := c.data[k].(string); ok && key == "" {
			key = v
		}
	}
	if o.f.fail != nil {
		if e := o.f.fail(ctx, key); e != nil {
			return e
		}
	}
	*o.pending = append(*o.pending, c)
	return nil
}

func (o *fakeOps) Create(ctx context.Context, object string, data map[string]any) (string, error) {
	if v, ok := data["Name"]; object == "Account" && (!ok || v == nil) {
		return "", &contract.APIError{Status: 400, Code: "REQUIRED_FIELD_MISSING", Message: "Required fields are missing: [Name]", Fields: []string{"Name"}}
	}
	if e := o.do(ctx, recCall{op: "create", object: object, data: data}); e != nil {
		return "", e
	}
	o.f.mu.Lock()
	o.f.ids++
	id := fmt.Sprintf("0015g00000Ab%03dEAA", o.f.ids)
	o.f.mu.Unlock()
	return id, nil
}

func (o *fakeOps) Update(ctx context.Context, object, id string, data map[string]any) error {
	return o.do(ctx, recCall{op: "update", object: object, target: id, data: data})
}

func (o *fakeOps) Delete(ctx context.Context, object, id string) error {
	return o.do(ctx, recCall{op: "delete", object: object, target: id})
}

func (o *fakeOps) HardDelete(ctx context.Context, object, id string) error {
	return o.do(ctx, recCall{op: "hardDelete", object: object, target: id})
}

func (o *fakeOps) UpsertBy(ctx context.Context, object, field, value string, data map[string]any) (string, bool, error) {
	if e := o.do(ctx, recCall{op: "upsert", object: object, target: value, data: data}); e != nil {
		return "", false, e
	}
	return "003000000000001AAA", true, nil
}

func (o *fakeOps) QueryEach(context.Context, string, bool, int, func([]string, [][]string) error) error {
	return fmt.Errorf("fakeOps: no queries")
}

// ingestFixture is a setup fixture whose Service writes through a fakeRecords.
type ingestFixture struct {
	fixture
	rec *fakeRecords
}

func setupIngest(t *testing.T) ingestFixture {
	t.Helper()
	f := setup(t)
	rec := &fakeRecords{pool: f.svc.Pool}
	f.svc.Records = rec
	return ingestFixture{fixture: f, rec: rec}
}

// job creates, uploads and closes an ingest job as user a.
func (f ingestFixture) job(spec JobSpec, body string) Job {
	f.t.Helper()
	spec.Kind = KindIngest
	if spec.Object == "" {
		spec.Object = "Account"
	}
	j, e := f.svc.Create(f.ctx, f.a, spec)
	if e != nil {
		f.t.Fatal(e)
	}
	f.upload(f.a, j.ID, body)
	if j, e = f.svc.SetState(f.ctx, f.a, KindIngest, j.ID, StateUploadComplete); e != nil {
		f.t.Fatal(e)
	}
	return j
}

func (f ingestFixture) process(j *Job) {
	f.t.Helper()
	if e := f.svc.ProcessIngest(f.ctx, j, nil); e != nil {
		f.t.Fatal(e)
	}
}

func (f ingestFixture) get(id string) Job {
	f.t.Helper()
	j, e := f.svc.Get(f.ctx, f.a, KindIngest, id)
	if e != nil {
		f.t.Fatal(e)
	}
	return j
}

func (f ingestFixture) results(id string, which ResultKind) string {
	f.t.Helper()
	var b bytes.Buffer
	if e := f.svc.IngestResults(f.ctx, f.a, id, which, &b); e != nil {
		f.t.Fatal(e)
	}
	return b.String()
}

func (f ingestFixture) rowCount(id string) (n int) {
	f.t.Helper()
	if e := f.owner.QueryRow(f.ctx, "SELECT count(*) FROM sc_bulk.ingest_rows WHERE tenant_id=$1 AND job_id=$2", f.tenant, id).Scan(&n); e != nil {
		f.t.Fatal(e)
	}
	return n
}

func (*fakeOps) EndChunk(ctx context.Context) error { return nil }
