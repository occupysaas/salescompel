package validation

import (
	"context"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"os"
	"salescompel/internal/fieldtype"
	"salescompel/internal/metadata"
	"salescompel/internal/migration"
	"strings"
	"testing"
	"time"
)

func snapshot() *metadata.Snapshot {
	return &metadata.Snapshot{Objects: []metadata.Object{{Name: "Account", Fields: []metadata.Field{{Name: "Name", Column: "name", Options: metadata.Options{Kind: fieldtype.Text}}}}}}
}
func TestCheckRefusesGlobals(t *testing.T) {
	_, p := Check(snapshot(), Rule{Object: "Account", Formula: "$Label.Later <> null"})
	if len(p) == 0 {
		t.Fatal("accepted global")
	}
}
func TestCheckRefusesUnknownField(t *testing.T) {
	_, p := Check(snapshot(), Rule{Object: "Account", Formula: "NoSuchField__c > 0"})
	if len(p) != 1 || p[0].Message != "Field NoSuchField__c does not exist. Check spelling." {
		t.Fatal(p)
	}
}
func ruleDB(t *testing.T) (pgx.Tx, *metadata.Snapshot) {
	t.Helper()
	ctx := t.Context()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL unset")
	}
	p, e := pgxpool.New(ctx, url)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(p.Close)
	if e = migration.Up(ctx, p); e != nil {
		t.Fatal(e)
	}
	tx, e := p.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { tx.Rollback(context.Background()) })
	s := snapshot()
	s.Tenant = fmt.Sprintf("validation-%d", time.Now().UnixNano())
	for _, q := range []string{"INSERT INTO tenants(id) VALUES($1)", "SELECT set_config('salescompel.tenant_id',$1,true)", "INSERT INTO sc_catalog.revisions VALUES($1,0)"} {
		if _, e = tx.Exec(ctx, q, s.Tenant); e != nil {
			t.Fatal(e)
		}
	}
	if _, e = tx.Exec(ctx, "SET LOCAL ROLE salescompel_owner"); e != nil {
		t.Fatal(e)
	}
	return tx, s
}
func saveRule(t *testing.T, tx pgx.Tx, s *metadata.Snapshot, r Rule) {
	t.Helper()
	p, e := Save(t.Context(), tx, s, s.Tenant, "actor", r)
	if e != nil || len(p) != 0 {
		t.Fatal(p, e)
	}
}
func sample() Rule {
	return Rule{Object: "account", Name: "Limit", Formula: "ISNEW()", Message: "Required", Active: true}
}
func TestSaveListDelete(t *testing.T) {
	tx, s := ruleDB(t)
	ctx := t.Context()
	r := sample()
	r.DisplayField = "name"
	saveRule(t, tx, s, r)
	r.Name = "LIMIT"
	r.Description = "changed"
	saveRule(t, tx, s, r)
	list, e := List(ctx, tx, s.Tenant, "")
	if e != nil || len(list) != 1 {
		t.Fatal(list, e)
	}
	got, e := Get(ctx, tx, s.Tenant, "ACCOUNT.limit")
	if e != nil || got.Name != "LIMIT" || got.Description != "changed" || got.Object != "Account" || got.DisplayField != "Name" || got.ModifiedBy != "actor" || got.ModifiedAt.IsZero() {
		t.Fatal(got, e)
	}
	for _, change := range []func(*Rule){func(r *Rule) { r.Name = "Bad__Name" }, func(r *Rule) { r.Object = "Missing" }, func(r *Rule) { r.DisplayField = "Missing" }, func(r *Rule) { r.Message = strings.Repeat("x", 256) }, func(r *Rule) { r.Message = "" }, func(r *Rule) { r.Description = strings.Repeat("é", 1001) }, func(r *Rule) { r.Formula = strings.Repeat("é", 3901) }} {
		bad := r
		change(&bad)
		if _, e := Save(ctx, tx, s, s.Tenant, "actor", bad); e == nil {
			t.Fatal(bad)
		}
	}
	if e = Delete(ctx, tx, s.Tenant, "account.limit"); e != nil {
		t.Fatal(e)
	}
	if _, e = Get(ctx, tx, s.Tenant, "account.limit"); !errors.Is(e, pgx.ErrNoRows) {
		t.Fatal(e)
	}
}
func TestSaveBumpsRevision(t *testing.T) {
	tx, s := ruleDB(t)
	saveRule(t, tx, s, sample())
	revision := func() int {
		var n int
		if e := tx.QueryRow(t.Context(), "SELECT revision FROM sc_catalog.revisions WHERE tenant_id=$1", s.Tenant).Scan(&n); e != nil {
			t.Fatal(e)
		}
		return n
	}
	if revision() != 1 {
		t.Fatal("save revision")
	}
	if e := Delete(t.Context(), tx, s.Tenant, "Account.Limit"); e != nil || revision() != 2 {
		t.Fatal("delete revision", e)
	}
}
func TestCacheFollowsRevision(t *testing.T) {
	tx, s := ruleDB(t)
	ctx := t.Context()
	r := sample()
	saveRule(t, tx, s, r)
	r.Name = "ZField"
	r.DisplayField = "Name"
	saveRule(t, tx, s, r)
	r.Name = "Inactive"
	r.Active = false
	saveRule(t, tx, s, r)
	active := func() []Compiled {
		a, e := Active(ctx, tx, s, "account")
		if e != nil || len(a) != 2 || a[0].Rule.Name != "ZField" {
			t.Fatal(a, e)
		}
		return a
	}
	a := active()
	if active()[0].Checked != a[0].Checked {
		t.Fatal("cache miss")
	}
	r = sample()
	r.Formula = "ISCHANGED(Name)"
	saveRule(t, tx, s, r)
	s.Revision++
	if active()[1].Rule.Formula != r.Formula {
		t.Fatal("stale rule")
	}
}
func TestReferencing(t *testing.T) {
	tx, s := ruleDB(t)
	r := sample()
	r.Active = false
	r.Formula = "ISCHANGED(Name)"
	saveRule(t, tx, s, r)
	r.Name = "Broken"
	r.Active = true
	r.Formula = "Unknown(nAmE)"
	p, e := Save(t.Context(), tx, s, s.Tenant, "actor", r)
	if e != nil || len(p) == 0 {
		t.Fatal(p, e)
	}
	names, e := Referencing(t.Context(), tx, s, "Account", "Name")
	if e != nil || strings.Join(names, ",") != "Account.Broken,Account.Limit" {
		t.Fatal(names, e)
	}
	a, e := Active(t.Context(), tx, s, "Account")
	if e != nil || len(a) != 0 {
		t.Fatal(a, e)
	}
}

func TestValidationRuleNameOrder(t *testing.T) {
	tx, s := ruleDB(t)
	for _, name := range []string{"AB", "a_c", "b", "Zed"} {
		r := sample()
		r.Name = name
		saveRule(t, tx, s, r)
	}
	rules, err := List(t.Context(), tx, s.Tenant, "Account")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, r := range rules {
		names = append(names, r.Name)
	}
	if strings.Join(names, ",") != "a_c,AB,b,Zed" {
		t.Fatal(names)
	}
}
func TestValidationRelationshipReferences(t *testing.T) {
	tx, s := ruleDB(t)
	rel := "Account"
	number := metadata.Field{Name: "Foo__c", Column: "foo", Options: metadata.Options{Kind: fieldtype.Number}}
	s.Objects[0].Fields = append(s.Objects[0].Fields, number)
	s.Objects = append(s.Objects, metadata.Object{Name: "Contact", Fields: []metadata.Field{number, s.Objects[0].Fields[0], {Name: "AccountId", Column: "account_id", RelationshipName: &rel, ReferenceTo: []string{"Account"}, Options: metadata.Options{Kind: fieldtype.Lookup}}}})
	for name, src := range map[string]string{"Parent": "Account.Foo__c > 0", "ParentName": `Account.Name = "x"`, "Broken": "Bogus(Account.Name)"} {
		r := sample()
		r.Object = "Contact"
		r.Name = name
		r.Formula = src
		p, e := Save(t.Context(), tx, s, s.Tenant, "actor", r)
		if e != nil || (len(p) > 0) != (name == "Broken") {
			t.Fatal(name, p, e)
		}
	}
	for _, tc := range [][3]string{{"Account", "Foo__c", "Contact.Parent"}, {"Contact", "Foo__c", ""}, {"Account", "Name", "Contact.Broken,Contact.ParentName"}, {"Contact", "Name", ""}, {"Contact", "AccountId", "Contact.Broken,Contact.Parent,Contact.ParentName"}} {
		got, e := Referencing(t.Context(), tx, s, tc[0], tc[1])
		if e != nil || strings.Join(got, ",") != tc[2] {
			t.Errorf("%v: got %v, %v", tc, got, e)
		}
	}
}
func TestDeferredFeature(t *testing.T) {
	_, global := Check(snapshot(), Rule{Object: "Account", Formula: "$Label.Later <> null"})
	_, unknown := Check(snapshot(), Rule{Object: "Account", Formula: "NoSuchField__c > 0"})
	if len(global) != 1 || !DeferredFeature(global[0].Code) {
		t.Fatal("global not deferred", global)
	}
	if len(unknown) != 1 || DeferredFeature(unknown[0].Code) {
		t.Fatal("unknown field deferred", unknown)
	}
}
func TestSetupObjectRuleDeferred(t *testing.T) {
	user := metadata.Object{Name: "User", Fields: []metadata.Field{{Name: "Title", Column: "title", Options: metadata.Options{Kind: fieldtype.Text}}}}
	s := snapshot()
	s.Objects = append(s.Objects, user)
	r := Rule{Object: "User", Name: "NoTitle", Formula: "ISBLANK(Title)", Message: "Title", Active: true}
	c, p := Check(s, r)
	if c == nil || len(p) != 1 || p[0].Code != CodeSetupObject || p[0].Message != "Validation rules on setup objects aren't enforced yet." || !DeferredFeature(p[0].Code) {
		t.Fatal(c, p)
	}
	if _, p = Check(s, Rule{Object: "Account", Formula: "ISNEW()"}); len(p) != 0 {
		t.Fatal(p)
	}
	tx, db := ruleDB(t)
	db.Objects = append(db.Objects, user)
	if got, e := Save(t.Context(), tx, db, db.Tenant, "actor", r); e != nil || len(got) != 1 {
		t.Fatal(got, e)
	}
	if a, e := Active(t.Context(), tx, db, "User"); e != nil || len(a) != 0 {
		t.Fatal("setup rule loaded", a, e)
	}
	if names, e := Referencing(t.Context(), tx, db, "User", "Title"); e != nil || strings.Join(names, ",") != "User.NoTitle" {
		t.Fatal(names, e)
	}
}
