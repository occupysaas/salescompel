package bulk

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/bulk/bulkstore"
	"salescompel/internal/metadata"
	"salescompel/internal/migration"
	"salescompel/internal/policy"
)

// fixture is one fresh tenant with a Service on the records login, so the
// tests run under the same grants and row security as the server.
type fixture struct {
	ctx    context.Context
	t      *testing.T
	owner  *pgxpool.Pool
	svc    *Service
	tenant string
	a, b   policy.Principal // two users with no View All / Modify All
	admin  policy.Principal // Modify All Data
	role   policy.Principal // a provisioned role token
}

var tenantSeq atomic.Int64

func setup(t *testing.T) fixture {
	t.Helper()
	ctx := context.Background()
	owner, e := pgxpool.New(ctx, os.Getenv("TEST_DATABASE_URL"))
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(owner.Close)
	if e = migration.Up(ctx, owner); e != nil {
		t.Fatal(e)
	}
	tenant := fmt.Sprintf("bulk%d_%d", time.Now().UnixNano(), tenantSeq.Add(1))
	if _, e = owner.Exec(ctx, "INSERT INTO tenants(id) VALUES($1)", tenant); e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { owner.Exec(context.Background(), "DELETE FROM tenants WHERE id=$1", tenant) })
	records, e := pgxpool.New(ctx, os.Getenv("TEST_RECORDS_URL"))
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(records.Close)
	now := time.Date(2026, 12, 9, 8, 25, 2, 0, time.UTC)
	svc := &Service{Pool: records, Files: bulkstore.Postgres{}, Records: stubRecords{}, Clock: func() time.Time { return now }}
	user := func(id string, sys policy.SystemPerms) policy.Principal {
		return policy.Principal{Tenant: tenant, User: id, Perms: policy.Union(policy.PermissionSet{System: sys})}
	}
	return fixture{
		ctx: ctx, t: t, owner: owner, svc: svc, tenant: tenant,
		a:     user("005000000000001AAA", policy.SystemPerms{APIEnabled: true}),
		b:     user("005000000000002AAA", policy.SystemPerms{APIEnabled: true}),
		admin: user("005000000000003AAA", policy.SystemPerms{APIEnabled: true, ModifyAllData: true, ViewAllData: true}),
		role: policy.Principal{Tenant: tenant, User: "005000000000004AAA", Role: "admin",
			Perms: policy.Union(policy.PermissionSet{System: policy.SystemPerms{APIEnabled: true, ModifyAllData: true}})},
	}
}

// stubRecords describes a fixed catalog. The real record service already
// folds the principal's object and field access into the description.
type stubRecords struct{}

func (stubRecords) Describe(_ context.Context, _ policy.Principal, object string) (metadata.Object, error) {
	f := func(name string, ext, unique bool) metadata.Field {
		return metadata.Field{Name: name, ExternalID: ext, Unique: unique, Createable: true, Updateable: true}
	}
	objects := []metadata.Object{
		{Name: "Account", Createable: true, Updateable: true, Deletable: true, Queryable: true,
			Fields: []metadata.Field{f("Id", false, false), f("Name", false, false), f("Compat_Key__c", true, false)}},
		{Name: "Contact", Createable: true, Updateable: true, Deletable: true, Queryable: true,
			Fields: []metadata.Field{f("Id", false, false), f("LastName", false, false), f("Email", false, false), f("Ext__c", true, false)}},
		{Name: "AccountHistory", Queryable: true, Fields: []metadata.Field{f("Id", false, false)}},
	}
	for _, o := range objects {
		if strings.EqualFold(o.Name, object) {
			return o, nil
		}
	}
	return metadata.Object{}, fmt.Errorf("describe %s: %w", object, ErrUnknownObject)
}

// Within: job management tests write no records.
func (stubRecords) Within(context.Context, policy.Principal, func(pgx.Tx, func(pgx.Tx) RecordOps) error) error {
	return fmt.Errorf("stubRecords: no record writes")
}

// Snapshot: job management tests read no records.
func (stubRecords) Snapshot(context.Context, policy.Principal, func(RecordOps) error) error {
	return fmt.Errorf("stubRecords: no record reads")
}

// observedError is one errors.json case.
type observedError struct {
	Case      string `json:"case"`
	Status    int    `json:"status"`
	ErrorCode string `json:"errorCode"`
	Message   string `json:"message"`
}

func observed(t *testing.T, name string) observedError {
	t.Helper()
	var all []observedError
	unmarshal(t, readFixture(t, "errors.json"), &all)
	for _, c := range all {
		if c.Case == name {
			return c
		}
	}
	t.Fatalf("errors.json has no case %q", name)
	return observedError{}
}

// wantError checks err against an errors.json case. The observed message
// carries the job's 15-character id where the case had one; id15 replaces it.
func wantError(t *testing.T, err error, name, id string) {
	t.Helper()
	o := observed(t, name)
	want := o.Message
	if id != "" {
		want = strings.ReplaceAll(want, "7505g00000Ab003", id[:15])
		want = strings.ReplaceAll(want, "7505g00000Ab002", id[:15])
	}
	be, ok := err.(*Error)
	if !ok {
		t.Fatalf("%s: error %v (%T), want *bulk.Error", name, err, err)
	}
	if be.Status != o.Status || be.Code != o.ErrorCode || be.Message != want {
		t.Fatalf("%s: got %d %s %q, want %d %s %q", name, be.Status, be.Code, be.Message, o.Status, o.ErrorCode, want)
	}
}

type rawJSON = json.RawMessage

func readFixture(t *testing.T, file string) []byte {
	t.Helper()
	b, e := os.ReadFile(filepath.Join("..", "platform", "testdata", "bulk", file))
	if e != nil {
		t.Fatal(e)
	}
	return b
}

func unmarshal(t *testing.T, b []byte, v any) {
	t.Helper()
	if e := json.Unmarshal(b, v); e != nil {
		t.Fatal(e)
	}
}

// fixtureKeys returns the ordered keys of a recorded response body.
func fixtureKeys(t *testing.T, file string) []string {
	t.Helper()
	var doc struct {
		Response struct {
			Body rawJSON `json:"body"`
		} `json:"response"`
	}
	unmarshal(t, readFixture(t, file), &doc)
	return orderedKeys(t, doc.Response.Body)
}

func orderedKeys(t *testing.T, raw []byte) []string {
	t.Helper()
	d := json.NewDecoder(strings.NewReader(string(raw)))
	if tok, e := d.Token(); e != nil || tok != json.Delim('{') {
		t.Fatalf("not an object: %s", raw)
	}
	var keys []string
	for d.More() {
		tok, e := d.Token()
		if e != nil {
			t.Fatal(e)
		}
		keys = append(keys, tok.(string))
		var skip json.RawMessage
		if e = d.Decode(&skip); e != nil {
			t.Fatal(e)
		}
	}
	return keys
}

func (f fixture) ingest(p policy.Principal) Job {
	f.t.Helper()
	j, e := f.svc.Create(f.ctx, p, JobSpec{Kind: KindIngest, Object: "Account", Operation: "insert"})
	if e != nil {
		f.t.Fatal(e)
	}
	return j
}

func (f fixture) upload(p policy.Principal, id, body string) {
	f.t.Helper()
	if e := f.svc.Upload(f.ctx, p, id, strings.NewReader(body)); e != nil {
		f.t.Fatal(e)
	}
}

// variantKeys returns the ordered body keys of one recorded variant.
func variantKeys(t *testing.T, file, name string) []string {
	t.Helper()
	var doc struct {
		Variants []struct {
			Case     string `json:"case"`
			Response struct {
				Body rawJSON `json:"body"`
			} `json:"response"`
		} `json:"variants"`
	}
	unmarshal(t, readFixture(t, file), &doc)
	for _, v := range doc.Variants {
		if v.Case == name {
			return orderedKeys(t, v.Response.Body)
		}
	}
	t.Fatalf("%s has no variant %q", file, name)
	return nil
}
