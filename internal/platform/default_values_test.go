package platform

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
)

// defaultField adds a custom Account field with a default-value formula and
// returns its physical column. The column is dropped when the test ends,
// as the Account table is shared by every tenant of the test database.
func defaultField(t *testing.T, f writeFixture, in metadata.FieldInput, source string) string {
	t.Helper()
	ctx := context.Background()
	in.Object, in.Label, in.DefaultFormula = "Account", strings.TrimSuffix(in.Name, "__c"), &source
	field, e := metadata.CreateField(ctx, f.s.pool, f.tenant, in)
	if e != nil {
		t.Fatal(e)
	}
	column := pgx.Identifier{field.Column}.Sanitize()
	t.Cleanup(func() {
		if _, e := f.s.pool.Exec(ctx, `ALTER TABLE public.accounts DROP COLUMN `+column); e != nil {
			t.Error(e)
		}
	})
	return column
}

// TestDefaultValuesEndpoint: GET candidate/sobjects/{object}/defaultValues
// gives the caller's evaluated defaults and the usual 404, 403 and 405.
func TestDefaultValuesEndpoint(t *testing.T) {
	f := newWriteFixture(t)
	defaultField(t, f, metadata.FieldInput{Name: "Dv_Text__c", Type: "Text", Length: 20}, `"x"&"y"`)
	defaultField(t, f, metadata.FieldInput{Name: "Dv_Num__c", Type: "Number", Precision: 18, Scale: 2}, "1/3")
	defaultField(t, f, metadata.FieldInput{Name: "Dv_Who__c", Type: "Text", Length: 120}, "$User.Username")
	const path = "candidate/sobjects/Account/defaultValues"
	code, body := f.do("GET", path, "", false)
	values, _ := body.(map[string]any)["defaultValues"].(map[string]any)
	if code != 200 || values["Dv_Text__c"] != "xy" || values["Dv_Num__c"] != 0.33 || values["Dv_Who__c"] != f.one("SELECT Username FROM User WHERE Id = '"+f.user+"'", "Username") || len(values) != 3 {
		t.Fatalf("administrator: %d %v", code, body)
	}
	// A Standard User can create accounts but can't read the new fields, so
	// none of their defaults is shown (the create still stores them).
	code, body = f.newUser("defaults", "Standard User").do("GET", path, "", false)
	if mine, ok := body.(map[string]any)["defaultValues"].(map[string]any); code != 200 || !ok || len(mine) != 0 {
		t.Fatalf("standard user: %d %v", code, body)
	}
	code, body = f.do("GET", "candidate/sobjects/Nope__c/defaultValues", "", false)
	wantREST(t, "unknown object", code, body, 404, "NOT_FOUND")
	code, body = f.newUser("defaults-ro", "Read Only").do("GET", path, "", false)
	wantREST(t, "read only", code, body, 403, "INSUFFICIENT_ACCESS_OR_READONLY")
	if code, _ = f.do("POST", path, "{}", false); code != 405 {
		t.Fatalf("POST: %d", code)
	}
}

// TestCreateDefaultEveryPath: REST, Collections, Composite and Bulk creates
// that omit the field store its default, and every record of one
// Collections request reads the same NOW().
func TestCreateDefaultEveryPath(t *testing.T) {
	f := newWriteFixture(t)
	defaultField(t, f, metadata.FieldInput{Name: "Dv_Text__c", Type: "Text", Length: 20}, `"x"&"y"`)
	at := defaultField(t, f, metadata.FieldInput{Name: "Dv_At__c", Type: "DateTime"}, "NOW()")
	check := func(path, id string) {
		t.Helper()
		if got := f.one("SELECT Dv_Text__c FROM Account WHERE Id = '"+id+"'", "Dv_Text__c"); got != "xy" {
			t.Errorf("%s: %q, want xy", path, got)
		}
	}
	check("REST", f.created("Account", `{"Name":"Dv REST"}`))

	code, out := f.do("POST", "composite/sobjects", `{"records":[{"attributes":{"type":"Account"},"Name":"Dv C1"},{"attributes":{"type":"Account"},"Name":"Dv C2"}]}`, false)
	items, _ := out.([]any)
	if code != 200 || len(items) != 2 {
		t.Fatalf("collections: %d %v", code, out)
	}
	var ids []string
	for _, item := range items {
		id, _ := item.(map[string]any)["id"].(string)
		check("Collections", id)
		ids = append(ids, id)
	}
	var instants int
	if e := f.s.pool.QueryRow(context.Background(), "SELECT count(DISTINCT "+at+") FROM public.accounts WHERE tenant_id=$1 AND id = ANY($2) AND "+at+" IS NOT NULL", f.tenant, ids).Scan(&instants); e != nil || instants != 1 {
		t.Fatalf("one NOW() per Collections request: %d instants, %v", instants, e)
	}

	code, out = f.do("POST", "composite", `{"compositeRequest":[{"method":"POST","url":"/services/data/v65.0/sobjects/Account","referenceId":"a","body":{"Name":"Dv composite"}}]}`, false)
	responses, _ := out.(map[string]any)["compositeResponse"].([]any)
	if code != 200 || len(responses) != 1 {
		t.Fatalf("composite: %d %v", code, out)
	}
	sub, _ := responses[0].(map[string]any)
	id, _ := sub["body"].(map[string]any)["id"].(string)
	check("Composite", id)

	job := f.closedIngest(`{"object":"Account","operation":"insert"}`, "Name\nDv bulk\n")
	f.runBulkJob(job)
	check("Bulk", f.one("SELECT Id FROM Account WHERE Name = 'Dv bulk'", "Id"))
}
