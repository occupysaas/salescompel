package layout_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/layout"
	"salescompel/internal/metadata"
	"salescompel/internal/migration"
)

func layoutPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	ctx := context.Background()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Fatal("TEST_DATABASE_URL required")
	}
	root, e := pgxpool.New(ctx, url)
	if e != nil {
		t.Fatal(e)
	}
	name := fmt.Sprintf("layout_%d", time.Now().UnixNano())
	if _, e = root.Exec(ctx, "CREATE DATABASE "+name); e != nil {
		t.Fatal(e)
	}
	cfg, e := pgxpool.ParseConfig(url)
	if e != nil {
		t.Fatal(e)
	}
	cfg.ConnConfig.Database = name
	p, e := pgxpool.NewWithConfig(ctx, cfg)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { p.Close(); root.Exec(ctx, "DROP DATABASE "+name+" WITH (FORCE)"); root.Close() })
	if e = migration.Up(ctx, p); e != nil {
		t.Fatal(e)
	}
	tx, e := p.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback(ctx)
	if _, e = tx.Exec(ctx, "INSERT INTO tenants VALUES('layouts')"); e != nil {
		t.Fatal(e)
	}
	if _, e = metadata.SeedTenant(ctx, tx, "layouts"); e != nil {
		t.Fatal(e)
	}
	if e = layout.SeedDefaults(ctx, tx, "layouts"); e != nil {
		t.Fatal(e)
	}
	if e = layout.SeedDefaults(ctx, tx, "layouts"); e != nil {
		t.Fatal("idempotence:", e)
	}
	if e = tx.Commit(ctx); e != nil {
		t.Fatal(e)
	}
	return p
}
func TestResolve(t *testing.T) {
	p := layoutPool(t)
	ctx := context.Background()
	tx, e := p.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback(ctx)
	s, e := metadata.Load(ctx, tx, "layouts")
	if e != nil {
		t.Fatal(e)
	}
	o, _ := s.Object("Account")
	var profile string
	if e = tx.QueryRow(ctx, "SELECT id FROM sc_setup.profiles WHERE tenant_id='layouts' AND name='Standard User'").Scan(&profile); e != nil {
		t.Fatal(e)
	}
	got, e := layout.Resolve(ctx, tx, s, "layouts", profile, "account")
	if e != nil || got.Generated || got.Name != "Account Layout" || !reflect.DeepEqual(got.Body, layout.DefaultBody("Account")) {
		t.Fatal(got, e)
	}
	b := layout.DefaultBody("Account")
	b.Detail[0].Rows[0][0] = "RemovedLater__c"
	raw, _ := json.Marshal(b)
	if _, e = tx.Exec(ctx, "INSERT INTO sc_setup.layouts VALUES('layouts','00h000000000001AAA',$1,'Assigned',$2)", o.ID, raw); e != nil {
		t.Fatal(e)
	}
	if _, e = tx.Exec(ctx, "INSERT INTO sc_setup.layout_assignments VALUES('layouts',$1,$2,'00h000000000001AAA')", profile, o.ID); e != nil {
		t.Fatal(e)
	}
	got, e = layout.Resolve(ctx, tx, s, "layouts", profile, "Account")
	if e != nil || got.Name != "Assigned" || !reflect.DeepEqual(got.Body, b) {
		t.Fatal("assigned unfiltered:", got, e)
	}
	if _, e = tx.Exec(ctx, "DELETE FROM sc_setup.layout_assignments; DELETE FROM sc_setup.layouts"); e != nil {
		t.Fatal(e)
	}
	got, e = layout.Resolve(ctx, tx, s, "layouts", profile, "Account")
	if e != nil || !got.Generated || !reflect.DeepEqual(got, layout.Generated(s, "Account")) {
		t.Fatal(got, e)
	}
	if _, e = layout.Resolve(ctx, tx, s, "layouts", profile, "Missing"); e == nil {
		t.Fatal("unknown object accepted")
	}
	// A closed transaction must return its query error, not a generated layout.
	tx.Rollback(ctx)
	if _, e = layout.Resolve(ctx, tx, s, "layouts", profile, "Account"); e == nil {
		t.Fatal("query error swallowed")
	}
}
func TestGeneratedLayoutForNewCustomObject(t *testing.T) {
	p := layoutPool(t)
	ctx := context.Background()
	parent, e := metadata.CreateObject(ctx, p, "layouts", metadata.ObjectInput{Name: "Project__c", Label: "Project", PluralLabel: "Projects"})
	if e != nil {
		t.Fatal(e)
	}
	_, e = metadata.CreateObject(ctx, p, "layouts", metadata.ObjectInput{Name: "Work__c", Label: "Work", PluralLabel: "Work items"})
	if e != nil {
		t.Fatal(e)
	}
	_, e = metadata.CreateField(ctx, p, "layouts", metadata.FieldInput{Object: "Work__c", Name: "Project__c", Label: "Project", Type: "Lookup", ReferenceTo: "Project__c"})
	if e != nil {
		t.Fatal(e)
	}
	tx, e := p.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback(ctx)
	s, e := metadata.Load(ctx, tx, "layouts")
	if e != nil {
		t.Fatal(e)
	}
	got, e := layout.Resolve(ctx, tx, s, "layouts", "", "Project__c")
	if e != nil || !got.Generated || len(got.Body.Detail) != 1 || got.Body.Detail[0].Columns != 2 {
		t.Fatal(got, e)
	}
	var fields []string
	for _, row := range got.Body.Detail[0].Rows {
		fields = append(fields, row...)
	}
	o, _ := s.Object(parent.Name)
	var want []string
	for _, f := range o.Fields {
		want = append(want, f.Name)
	}
	if !reflect.DeepEqual(fields, want) {
		t.Fatal(fields, want)
	}
	// Attachments, links and approval requests are children of every record
	// object; they are left out of generated layouts.
	rels := slices.DeleteFunc(s.ChildRelationships(parent.Name), func(r metadata.ChildRelationship) bool {
		return metadata.IsFileObject(r.ChildSObject) || metadata.IsApprovalObject(r.ChildSObject)
	})
	if len(rels) != 4 || len(got.Body.Related) != len(rels) {
		t.Fatal(rels, got)
	}
	for i, rel := range rels {
		child, _ := s.Object(rel.ChildSObject)
		name := ""
		for _, f := range child.Fields {
			if f.NameField {
				name = f.Name
				break
			}
		}
		r := got.Body.Related[i]
		if r.Relationship != rel.RelationshipName || !reflect.DeepEqual(r.Columns, []string{name}) || r.Sort != name || r.Limit != 5 {
			t.Fatal(r)
		}
	}
	if e = layout.Validate(s, parent.Name, got.Body); e != nil {
		t.Fatal(e)
	}
}
