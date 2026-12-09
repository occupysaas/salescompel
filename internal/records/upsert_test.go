package records

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
	"salescompel/internal/recordid"
)

// externalKeyFixture creates Keyed__c with a text field Key__c that is
// marked External ID, and an External ID field Ext__c on Opportunity.
// SalesCompel's field admin has no External ID switch yet, so the test
// sets the flag in the stored definition and reloads the catalog.
func externalKeyFixture(t *testing.T) *binDB {
	t.Helper()
	b := newBinDB(t)
	b.customObjects([]string{"Keyed__c"}, []metadata.FieldInput{
		{Object: "Keyed__c", Name: "Key__c", Label: "Key", Type: "Text", Length: 40},
		{Object: "Keyed__c", Name: "Note__c", Label: "Note", Type: "Text", Length: 40},
		{Object: "Opportunity", Name: "Ext__c", Label: "Ext", Type: "Text", Length: 40},
	})
	for _, f := range [][2]string{{"Keyed__c", "Key__c"}, {"Opportunity", "Ext__c"}} {
		if _, err := b.pool.Exec(b.ctx, `UPDATE sc_catalog.fields f SET definition=jsonb_set(f.definition::jsonb,'{field,externalId}','true') FROM sc_catalog.objects o
			WHERE f.tenant_id=$1 AND o.id=f.object_id AND o.tenant_id=$1 AND o.api_name=$2 AND f.api_name=$3`, b.p.Tenant, f[0], f[1]); err != nil {
			t.Fatal(err)
		}
	}
	b.do(func(db database) {
		catalog, err := metadata.Load(b.ctx, db.(pgx.Tx), b.p.Tenant)
		if err != nil {
			t.Fatal(err)
		}
		b.p.Catalog = &catalog
	})
	return b
}

// upsert runs UpsertBy in its own transaction and commits when it succeeds.
func (b *binDB) upsert(object, field, value string, data map[string]any) (id string, created bool, err error) {
	b.t.Helper()
	return upsertIn(b.ctx, b.pool, b.p, object, field, value, data)
}

type txBeginner interface {
	Begin(context.Context) (pgx.Tx, error)
}

func upsertIn(ctx context.Context, pool txBeginner, p Principal, object, field, value string, data map[string]any) (string, bool, error) {
	tx, err := pool.Begin(ctx)
	if err != nil {
		return "", false, err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", p.Tenant); err != nil {
		return "", false, err
	}
	id, created, err := (&Tx{db: tx, principal: p, catalog: *p.Catalog}).UpsertBy(ctx, object, field, value, data, nil)
	if err != nil {
		return "", false, err
	}
	return id, created, tx.Commit(ctx)
}

// fieldValue reads one custom field through the record service.
func (b *binDB) fieldValue(object, id, name string) any {
	b.t.Helper()
	var out any
	b.do(func(db database) {
		o := b.object(object)
		var col string
		for _, f := range o.Fields {
			if f.Name == name {
				col = f.Column
			}
		}
		if err := db.QueryRow(b.ctx, "SELECT "+pgx.Identifier{col}.Sanitize()+" FROM "+o.TableSQL()+" WHERE tenant_id=$1 AND id=$2", b.p.Tenant, id).Scan(&out); err != nil {
			b.t.Fatal(err)
		}
	})
	return out
}

func (b *binDB) rowCount(object string) int {
	b.t.Helper()
	return b.count("SELECT count(*) FROM " + b.object(object).TableSQL() + " WHERE tenant_id=$1")
}

func TestUpsertByCreatesWhenNoMatch(t *testing.T) {
	b := externalKeyFixture(t)
	id, created, err := b.upsert("Keyed__c", "Key__c", "K-1", map[string]any{"Name": "One", "Note__c": "n"})
	if err != nil || !created || id == "" {
		t.Fatal(id, created, err)
	}
	if got := b.fieldValue("Keyed__c", id, "Key__c"); got != "K-1" {
		t.Fatal("stored key", got)
	}
	if b.rowCount("Keyed__c") != 1 {
		t.Fatal("rows", b.rowCount("Keyed__c"))
	}
}

func TestUpsertByUpdatesOneMatch(t *testing.T) {
	b := externalKeyFixture(t)
	first, _, err := b.upsert("Keyed__c", "Key__c", "K-1", map[string]any{"Name": "One"})
	if err != nil {
		t.Fatal(err)
	}
	// The key matches without regard to case.
	id, created, err := b.upsert("Keyed__c", "key__c", "k-1", map[string]any{"Name": "Two", "Note__c": "changed"})
	if err != nil || created || id != first {
		t.Fatal(id, created, err)
	}
	if b.fieldValue("Keyed__c", id, "Name") != "Two" || b.fieldValue("Keyed__c", id, "Note__c") != "changed" {
		t.Fatal("data not applied")
	}
	if b.fieldValue("Keyed__c", id, "Key__c") != "K-1" {
		t.Fatal("key must not change on update")
	}
}

// The Plan 38 stage rule runs for an upsert that updates an Opportunity.
func TestUpsertByUpdateRunsOpportunityHook(t *testing.T) {
	b := externalKeyFixture(t)
	id, created, err := b.upsert("Opportunity", "Ext__c", "O-1", map[string]any{"Name": "Deal", "StageName": "Qualify", "CloseDate": "2030-12-31"})
	if err != nil || !created {
		t.Fatal(id, created, err)
	}
	same, created, err := b.upsert("Opportunity", "Ext__c", "O-1", map[string]any{"StageName": "Closed Won"})
	if err != nil || created || same != id {
		t.Fatal(same, created, err)
	}
	if n := b.count("SELECT count(*) FROM public.opportunities WHERE tenant_id=$1 AND id=$2 AND probability=100 AND is_won", id); n != 1 {
		t.Fatal("stage rule did not set probability and won")
	}
}

func TestUpsertByMultipleMatches(t *testing.T) {
	b := externalKeyFixture(t)
	// Key__c is External ID but not unique, so two rows can share a key.
	one := b.create("Keyed__c", map[string]any{"Name": "A", "Key__c": "dup"})
	two := b.create("Keyed__c", map[string]any{"Name": "B", "Key__c": "DUP"})
	_, _, err := b.upsert("Keyed__c", "Key__c", "dup", map[string]any{"Name": "changed"})
	var multi *MultipleMatchError
	if !errors.As(err, &multi) {
		t.Fatal(err)
	}
	want := []string{one, two}
	if want[0] > want[1] {
		want[0], want[1] = want[1], want[0]
	}
	if !reflect.DeepEqual(multi.IDs, want) {
		t.Fatal(multi.IDs, want)
	}
	if b.fieldValue("Keyed__c", one, "Name") != "A" || b.fieldValue("Keyed__c", two, "Name") != "B" || b.rowCount("Keyed__c") != 2 {
		t.Fatal("nothing may change")
	}
}

// upsert-bad-field.json: a field that is not a key is NOT_FOUND, with the
// observed message.
func TestUpsertByRejectsNonKeyField(t *testing.T) {
	b := externalKeyFixture(t)
	raw, err := os.ReadFile("../platform/testdata/bulk/upsert-bad-field.json")
	if err != nil {
		t.Fatal(err)
	}
	var fixture struct {
		Response struct {
			Status int
			Body   []struct{ ErrorCode, Message string }
		}
	}
	if err = json.Unmarshal(raw, &fixture); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Nope__c", "Note__c", "Name"} {
		_, _, err = b.upsert("Keyed__c", name, "x", map[string]any{"Name": "zz"})
		var api *APIError
		if !errors.As(err, &api) || api.Status != fixture.Response.Status || api.Code != fixture.Response.Body[0].ErrorCode {
			t.Fatal(name, err)
		}
		if want := "Provided external ID field does not exist or is not accessible: " + name; api.Message != want {
			t.Fatal(api.Message, want)
		}
	}
	if fixture.Response.Body[0].Message != "Provided external ID field does not exist or is not accessible: Nope__c" {
		t.Fatal("fixture message changed", fixture.Response.Body[0].Message)
	}
	if b.rowCount("Keyed__c") != 0 {
		t.Fatal("nothing may be created")
	}
}

func TestUpsertByRejectsKeyInBody(t *testing.T) {
	b := externalKeyFixture(t)
	_, _, err := b.upsert("Keyed__c", "Key__c", "x", map[string]any{"Name": "zz", "Key__c": "x"})
	var api *APIError
	if !errors.As(err, &api) || api.Code != "INVALID_FIELD" || api.Message != "The Key__c field should not be specified in the sobject data." {
		t.Fatal(err)
	}
}

func TestUpsertByIdField(t *testing.T) {
	b := externalKeyFixture(t)
	id := b.create("Keyed__c", map[string]any{"Name": "A"})
	got, created, err := b.upsert("Keyed__c", "Id", id, map[string]any{"Name": "B"})
	if err != nil || created || got != id || b.fieldValue("Keyed__c", id, "Name") != "B" {
		t.Fatal(got, created, err)
	}
	// A malformed Id is MALFORMED_ID with the observed message.
	_, _, err = b.upsert("Keyed__c", "Id", "zzz", map[string]any{"Name": "B"})
	var api *APIError
	if !errors.As(err, &api) || api.Status != 400 || api.Code != "MALFORMED_ID" || api.Message != "Id in upsert is not valid" {
		t.Fatal(err)
	}
	// An Id with the right prefix that matches no record is NOT_FOUND.
	missing, err := recordid.New(id[:3])
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = b.upsert("Keyed__c", "Id", missing, map[string]any{"Name": "B"})
	if !errors.As(err, &api) || api.Status != 404 {
		t.Fatal(err)
	}
	// A blank Id creates.
	got, created, err = b.upsert("Keyed__c", "Id", "", map[string]any{"Name": "C"})
	if err != nil || !created || got == id {
		t.Fatal(got, created, err)
	}
}

// Two transactions upsert one new key at the same moment: the key lock makes
// one create and the other update, leaving one row.
func TestUpsertBySameKeyConcurrent(t *testing.T) {
	b := externalKeyFixture(t)
	start := make(chan struct{})
	type result struct {
		id      string
		created bool
		err     error
	}
	results := make([]result, 2)
	var wg sync.WaitGroup
	for i := range results {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			id, created, err := upsertIn(b.ctx, b.pool, b.p, "Keyed__c", "Key__c", "same", map[string]any{"Name": "racer"})
			results[i] = result{id, created, err}
		}()
	}
	close(start)
	wg.Wait()
	creates := 0
	for _, r := range results {
		if r.err != nil {
			t.Fatal(r.err)
		}
		if r.created {
			creates++
		}
	}
	if creates != 1 || results[0].id != results[1].id || b.rowCount("Keyed__c") != 1 {
		t.Fatal(results, b.rowCount("Keyed__c"))
	}
}
