package extsvc

import (
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/migration"
	"salescompel/internal/openapi"
)

// storeDoc has two operations and three object schemas: Pet (used by
// getPet, two properties, one naming Owner), Owner (used by listOwners and
// by Pet) and Unused.
const storeDoc = `{"openapi":"3.0.3","info":{"title":"Pets","version":"1"},"paths":{` +
	`"/pets/{id}":{"get":{"operationId":"getPet","parameters":[{"name":"id","in":"path","required":true,"schema":{"type":"string"}}],` +
	`"responses":{"200":{"description":"ok","content":{"application/json":{"schema":{"$ref":"#/components/schemas/Pet"}}}}}}},` +
	`"/owners":{"get":{"operationId":"listOwners","responses":{"200":{"description":"ok","content":{"application/json":{"schema":{"$ref":"#/components/schemas/Owner"}}}}}}}},` +
	`"components":{"schemas":{"Pet":{"type":"object","required":["name"],"properties":{"name":{"type":"string"},"owner":{"$ref":"#/components/schemas/Owner"}}},` +
	`"Owner":{"type":"object","properties":{"city":{"type":"string"}}},"Unused":{"type":"object","properties":{"x":{"type":"string"}}}}}}`

// TestExternalServiceUsage: what a model counts, active objects through an
// active object's fields (D105-10), and the first limit each count passes.
func TestExternalServiceUsage(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		active map[string]bool
		want   Usage
	}{
		{nil, Usage{Registrations: 1, Operations: 2, Objects: 3, Properties: 4}},
		{map[string]bool{"getPet": true}, Usage{1, 2, 1, 3, 2, 4}},
		{map[string]bool{"listOwners": true}, Usage{1, 2, 1, 3, 1, 4}},
	} {
		m := buildDoc(t, Registration{Name: "Pets", Active: c.active}, storeDoc)
		if got := m.Usage(); got != c.want {
			t.Errorf("%v: %+v, want %+v", c.active, got, c.want)
		}
	}
	u := Usage{Registrations: 2, Operations: 4, ActiveOperations: 3, Objects: 5, ActiveObjects: 3, Properties: 7}
	if u.Plus(Usage{1, 1, 1, 1, 1, 1}) != (Usage{3, 5, 4, 6, 4, 8}) {
		t.Fatal("Plus")
	}
	at := Limits{Registrations: 2, TotalOperations: 4, ActiveOperations: 3, TotalObjects: 5, ActiveObjects: 3, Properties: 7}
	if err := at.Check(u); err != nil {
		t.Fatalf("at the limits: %v", err)
	}
	if err := DefaultLimits().Check(u); err != nil {
		t.Fatal(err)
	}
	for what, lower := range map[string]func(*Limits){
		"External Service registrations":     func(l *Limits) { l.Registrations-- },
		"External Service operations":        func(l *Limits) { l.TotalOperations-- },
		"active External Service operations": func(l *Limits) { l.ActiveOperations-- },
		"External Service objects":           func(l *Limits) { l.TotalObjects-- },
		"active External Service objects":    func(l *Limits) { l.ActiveObjects-- },
		"External Service properties":        func(l *Limits) { l.Properties-- },
	} {
		l := at
		lower(&l)
		var le *LimitError
		if err := l.Check(u); !errors.As(err, &le) || le.What != what || le.Count != le.Limit+1 {
			t.Errorf("%s: %v", what, err)
		}
	}
	if d := DefaultLimits(); d != (Limits{700, 3000, 10000, 3000, 10000, 400000}) {
		t.Fatalf("%+v", d)
	}
}

// storeTestTenant migrates the test database and adds a tenant.
func storeTestTenant(t *testing.T) (*pgxpool.Pool, string) {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Fatal("TEST_DATABASE_URL required")
	}
	ctx := context.Background()
	p, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	if err = migration.Up(ctx, p); err != nil {
		t.Fatal(err)
	}
	tenant := fmt.Sprintf("extsvc%d", time.Now().UnixNano())
	if _, err = p.Exec(ctx, "insert into tenants(id) values($1)", tenant); err != nil {
		t.Fatal(err)
	}
	return p, tenant
}

// TestExternalServiceStore writes, rewrites and reads one registration in
// one transaction scoped to the tenant: the row and its revision, the
// operation rows, an unchanged write, a rename in another case, and what
// it counts (Usages).
func TestExternalServiceStore(t *testing.T) {
	p, tenant := storeTestTenant(t)
	ctx := context.Background()
	tx, err := p.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "select set_config('salescompel.tenant_id',$1,true)", tenant); err != nil {
		t.Fatal(err)
	}
	res := convertResult(t, storeDoc, nil)
	w := Write{Tenant: tenant, User: "005000000000001AAA", Name: "Pets", Label: "Pets", NamedCredential: "Api", Status: StatusIncomplete}
	w.ProviderType, w.SystemVersion, w.Properties = ProviderCustom, 9, 4
	w.Source, w.Document, w.SourceVersion, w.SourceFormat = []byte(storeDoc), res.Document, res.SourceVersion, res.SourceFormat
	w.Notes = []openapi.Note{{Code: "n", Pointer: "/a", Text: "note"}}
	w.Warnings = []openapi.Note{{Code: "w", Pointer: "/b", Text: "warning"}}
	w.StoredFields = map[string]string{"schemaUploadFileName": "pets"}
	w.Operations = []OperationSetting{{"getPet", true}, {"listOwners", false}}
	save := func(w Write, created, changed bool, revision int64) Saved {
		t.Helper()
		s, err := Store(ctx, tx, w)
		if err != nil {
			t.Fatal(err)
		}
		if s.Created != created || s.Changed != changed || s.Revision != revision || len(s.ID) != 18 || s.ID[:3] != PrefixRegistration {
			t.Fatalf("%+v, want created %t changed %t revision %d", s, created, changed, revision)
		}
		return s
	}
	ops := func() []OperationSetting {
		t.Helper()
		s, err := Load(ctx, tx, tenant, "pets")
		if err != nil || s == nil {
			t.Fatal(s, err)
		}
		return s.Operations
	}
	first := save(w, true, true, 1)
	s, err := Load(ctx, tx, tenant, "PETS")
	if err != nil || s == nil {
		t.Fatal(s, err)
	}
	if s.ID != first.ID || s.Name != "Pets" || s.Label != "Pets" || s.Description != "" || s.NamedCredential != "Api" || s.Status != StatusIncomplete ||
		s.ProviderType != ProviderCustom || s.SystemVersion != 9 || s.ServiceBinding != "" || string(s.Source) != storeDoc ||
		string(s.Document) != string(res.Document) || s.SourceVersion != "3.0.3" || s.SourceFormat != "json" || s.Properties != 4 ||
		s.StoredFields["schemaUploadFileName"] != "pets" || s.Revision != 1 ||
		!slices.Equal(s.Operations, []OperationSetting{{"getPet", true}, {"listOwners", false}}) {
		t.Fatalf("%+v", s)
	}
	var nulls, warnings int
	if err := tx.QueryRow(ctx, `select (description is null and service_binding is null)::int, jsonb_array_length(jsonb_path_query_array(notes,'$[*] ? (@.warning == true)'))
 from sc_setup.external_service_registrations where tenant_id=$1 and id=$2`, tenant, first.ID).Scan(&nulls, &warnings); err != nil || nulls != 1 || warnings != 1 {
		t.Fatal(nulls, warnings, err)
	}
	m, err := s.Model()
	if err != nil || m.Usage() != (Usage{1, 2, 1, 3, 2, 4}) {
		t.Fatal(err)
	}

	save(w, false, false, 1)
	w.Label = "Pet Store"
	save(w, false, true, 2)
	w.Operations = []OperationSetting{{"getPet", true}, {"listOwners", true}}
	save(w, false, true, 3)
	if got := ops(); !slices.Equal(got, []OperationSetting{{"getPet", true}, {"listOwners", true}}) {
		t.Fatal(got)
	}
	// A name in another case replaces the row; an operation no longer
	// listed loses its row.
	w.Operations = []OperationSetting{{"GETPET", false}}
	w.Name, w.ServiceBinding, w.Description = "PETS", `{"compatibleMediaTypes":{}}`, "d"
	if again := save(w, false, true, 4); again.ID != first.ID {
		t.Fatal("the row changed its id")
	}
	if got := ops(); !slices.Equal(got, []OperationSetting{{"GETPET", false}}) {
		t.Fatal(got)
	}
	if rev, err := Revision(ctx, tx, tenant, "pets"); err != nil || rev != 4 {
		t.Fatal(rev, err)
	}
	if rev, err := Revision(ctx, tx, tenant, "Nothing"); err != nil || rev != 0 {
		t.Fatal(rev, err)
	}
	if none, err := Load(ctx, tx, tenant, "Nothing"); err != nil || none != nil {
		t.Fatal(none, err)
	}
	usages, err := Usages(ctx, tx, tenant)
	if err != nil {
		t.Fatal(err)
	}
	if len(usages) != 1 || usages["pets"] != (Usage{Registrations: 1, Operations: 2, Objects: 3, Properties: 4}) {
		t.Fatalf("%+v", usages)
	}
	var rows int
	if err := tx.QueryRow(ctx, "select count(*) from sc_setup.external_service_operations where tenant_id=$1", tenant).Scan(&rows); err != nil || rows != 1 {
		t.Fatal(rows, err)
	}
	if _, err := tx.Exec(ctx, "savepoint s"); err != nil {
		t.Fatal(err)
	}
	bad := w
	bad.Status = "complete"
	if _, err := Store(ctx, tx, bad); err == nil {
		t.Fatal("a status the table does not hold was stored")
	}
	if _, err := tx.Exec(ctx, "rollback to savepoint s"); err != nil {
		t.Fatal(err)
	}
}
