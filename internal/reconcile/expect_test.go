package reconcile

import (
	"context"
	"fmt"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/load"
	"salescompel/internal/metadata"
	"salescompel/internal/migration"
)

const accountSource = "001AC0000000001"
const accountTarget = "001AC0000000002YAA"
const actor = "005US0000000001YAA"
const aliasUser = "005US0000000002"
const queue = "00G000000000001"

type expectFixture struct {
	cat    metadata.Snapshot
	tx     pgx.Tx
	mapper Mapper
}

func setupExpect(t *testing.T) expectFixture {
	t.Helper()
	if testing.Short() {
		t.Skip("database test")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := migration.Up(ctx, pool); err != nil {
		t.Fatal(err)
	}
	tenant := fmt.Sprintf("expect-%d", time.Now().UnixNano())
	if _, err := pool.Exec(ctx, "INSERT INTO tenants(id) VALUES($1)", tenant); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, "DELETE FROM tenants WHERE id=$1", tenant) })
	run, unlock, err := load.OpenRun(ctx, pool, tenant, "hash", "org", actor, load.Options{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(unlock)
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback(ctx) })
	if _, err := tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", tenant); err != nil {
		t.Fatal(err)
	}
	if _, err := metadata.SeedTenant(ctx, tx, tenant); err != nil {
		t.Fatal(err)
	}
	cat, err := metadata.Load(ctx, tx, tenant)
	if err != nil {
		t.Fatal(err)
	}
	ids := load.NewIDMap(run)
	if err := ids.Put(ctx, tx, accountSource, "Account", accountTarget); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{actor, aliasUser, queue} {
		if err := ids.Bind(ctx, tx, id, "User", actor); err != nil {
			t.Fatal(err)
		}
	}
	return expectFixture{cat, tx, LoadMapper(run)}
}

func (f expectFixture) row(t *testing.T, object, mode string, header, cells []string) Expected {
	t.Helper()
	o, err := f.cat.Object(object)
	if err != nil {
		t.Fatal(err)
	}
	m := f.mapper
	if mode == "export" {
		m = IdentityMapper(f.cat)
	}
	got, err := NewExpecter(f.cat, o, header, m, actor, mode).Expect(context.Background(), f.tx, cells)
	if err != nil {
		t.Fatal(err)
	}
	return got
}
func TestExpectReferenceMapped(t *testing.T) {
	f := setupExpect(t)
	got := f.row(t, "Contact", "load", []string{"AccountId"}, []string{accountSource})
	if got.Values["AccountId"] != accountTarget || len(got.Rules) != 0 {
		t.Fatal(got)
	}
}
func TestExpectUnresolvedNillable(t *testing.T) {
	f := setupExpect(t)
	for _, id := range []string{"001AC0000000099", actor} {
		got := f.row(t, "Contact", "load", []string{"AccountId"}, []string{id})
		if v, ok := got.Values["AccountId"]; !ok || v != "" || got.Rules["AccountId"] != CodeReferenceUnresolved {
			t.Fatal(got)
		}
	}
}
func TestExpectOwnerRules(t *testing.T) {
	f := setupExpect(t)
	for id, rule := range map[string]string{aliasUser: CodeUserSkipped, queue: CodeOwnerQueueMapped, "005US0000000099": CodeOwnerSubstituted, actor: ""} {
		got := f.row(t, "Account", "load", []string{"OwnerId"}, []string{id})
		if got.Values["OwnerId"] != actor || got.Rules["OwnerId"] != rule {
			t.Fatal(got)
		}
	}
}
func TestExpectAuditBlank(t *testing.T) {
	f := setupExpect(t)
	got := f.row(t, "Account", "load", []string{"CreatedById", "LastModifiedById", "CreatedDate", "LastModifiedDate"}, []string{"", aliasUser, "", ""})
	for _, name := range []string{"CreatedById", "LastModifiedById"} {
		if got.Values[name] != actor || got.Rules[name] != CodeAuditUserSubstituted {
			t.Fatal(got)
		}
	}
	if !slices.Equal(got.NotCompared, []string{"CreatedDate", "LastModifiedDate"}) {
		t.Fatal(got)
	}
}
func TestExpectRemappedID(t *testing.T) {
	f := setupExpect(t)
	got := f.row(t, "Account", "load", []string{"Id"}, []string{accountSource})
	if got.TargetID != accountTarget || got.Values["Id"] != accountTarget || got.Rules["Id"] != CodeIDRemapped {
		t.Fatal(got)
	}
}
func TestExpectStageBlankNotCompared(t *testing.T) {
	f := setupExpect(t)
	fields := []string{"Probability", "ForecastCategoryName", "IsClosed", "IsWon"}
	got := f.row(t, "Opportunity", "load", fields, nil)
	if !slices.Equal(got.NotCompared, fields) || len(got.Values) != 0 {
		t.Fatal(got)
	}
	got = f.row(t, "CampaignMember", "load", []string{"FirstRespondedDate"}, []string{"2021-01-05"})
	if !slices.Equal(got.NotCompared, []string{"FirstRespondedDate"}) || got.Rules["FirstRespondedDate"] != CodeLoadGap {
		t.Fatal(got)
	}
}
func TestExpectExportIdentity(t *testing.T) {
	f := setupExpect(t)
	got := f.row(t, "Account", "export", []string{"Id", "OwnerId", "CreatedDate"}, []string{accountSource, aliasUser, ""})
	if got.TargetID != accountSource+"YAA" || got.Values["OwnerId"] != aliasUser+"YAA" || len(got.Rules) != 0 || len(got.NotCompared) != 0 {
		t.Fatal(got)
	}
}

func TestExpectHeaderAndConversion(t *testing.T) {
	f := setupExpect(t)
	o, err := f.cat.Object("Campaign")
	if err != nil {
		t.Fatal(err)
	}
	e := NewExpecter(f.cat, o, []string{"Id", " id ", "Missing__c", "SystemModstamp", "NumberOfContacts", "BudgetedCost", "IsActive"}, f.mapper, actor, "load")
	if got := e.Ignored(); !slices.Equal(got, []string{"Missing__c", "SystemModstamp"}) {
		t.Fatal(got)
	}
	r, err := e.Expect(context.Background(), f.tx, []string{"", "", "", "", "17", "12.50", "invalid"})
	if err != nil || len(r.Values) != 2 || r.Values["NumberOfContacts"] != "17" || r.Values["BudgetedCost"] != "12.5" {
		t.Fatal(r, err)
	}
}

func TestExpectLinePrice(t *testing.T) {
	f := setupExpect(t)
	fields := []string{"UnitPrice", "TotalPrice"}
	r := f.row(t, "OpportunityLineItem", "load", fields, []string{"5", "10"})
	if !slices.Equal(r.NotCompared, []string{"TotalPrice"}) || r.Values["UnitPrice"] != "5" {
		t.Fatal(r)
	}
	r = f.row(t, "OpportunityLineItem", "load", fields, []string{"", "10"})
	if len(r.NotCompared) != 0 || r.Values["TotalPrice"] != "10" {
		t.Fatal(r)
	}
}

func TestExpectBlankTakesCreateDefault(t *testing.T) {
	f := expectFixture{cat: metadata.Snapshot{Objects: metadata.CampaignObjects()}}
	o, err := f.cat.Object("Campaign")
	if err != nil {
		t.Fatal(err)
	}
	for i := range o.Fields {
		field := &o.Fields[i]
		switch field.Name {
		case "IsActive":
			field.DefaultValue = true
		case "Status":
			for j := range field.PicklistValues {
				field.PicklistValues[j].DefaultValue = false
			}
		}
	}
	fields := []string{"Type", "IsActive", "Status"}
	for _, mode := range []string{"load", "export"} {
		got := f.row(t, "Campaign", mode, fields, []string{"", "", ""})
		want := []string{"Advertisement", "true", ""}
		if mode == "export" {
			want = []string{"", "", ""}
		}
		for i, name := range fields {
			if v, ok := got.Values[name]; !ok || v != want[i] {
				t.Errorf("%s %s: got %q (present %t), want %q", mode, name, v, ok, want[i])
			}
		}
	}
}

func TestExpectPaddedId(t *testing.T) {
	f := setupExpect(t)
	got := f.row(t, "Account", "load", []string{"Id"}, []string{" " + accountSource + "\t"})
	if got.TargetID != accountTarget || got.Rules["Id"] != CodeIDRemapped {
		t.Fatal(got)
	}
}

func TestExpectCanonicalFailureNotCompared(t *testing.T) {
	f := setupExpect(t)
	got := f.row(t, "Contact", "export", []string{"AccountId"}, []string{"invalid"})
	if !slices.Equal(got.NotCompared, []string{"AccountId"}) || len(got.Values) != 0 {
		t.Fatal(got)
	}
}

func TestExpectPersonContactGap(t *testing.T) {
	f := setupExpect(t)
	f.cat.PersonAccounts = true
	for i, o := range f.cat.Objects {
		if o.Name == "Contact" {
			f.cat.Objects[i].Fields = append(o.Fields, metadata.Field{Name: "IsPersonAccount", Type: "boolean"})
		}
	}
	got := f.row(t, "Contact", "load", []string{"IsPersonAccount", "Phone", "Description", "Fax", "CreatedDate"}, []string{"true", "555", "notes", "", "2020-01-01"})
	if len(got.Rules) != 2 || got.Rules["Phone"] != CodeLoadGap || got.Rules["Description"] != CodeLoadGap {
		t.Fatal(got)
	}
}

// A business Account stores no person checkbox, so false or blank reads
// empty, or false for the opt-out, which is never blank (D80-23); true and a
// person row keep their value.
func TestExpectBusinessAccountPersonCheckbox(t *testing.T) {
	f := setupExpect(t)
	f.cat.PersonAccounts = true
	opt, err := f.cat.Field("Contact", "HasOptedOutOfEmail")
	if err != nil {
		t.Fatal(err)
	}
	opt.Name, opt.Column = "PersonHasOptedOutOfEmail", "person_"+opt.Column
	// A Contact checkbox that the test catalog lacks, so that Account
	// mirrors it as PersonDoNotCall, which can be blank.
	dnc := opt
	dnc.Name, dnc.Column = "DoNotCall", "do_not_call"
	call := opt
	call.Name, call.Column, call.Nillable = "PersonDoNotCall", "person_do_not_call", true
	for i, o := range f.cat.Objects {
		if o.Name == "Contact" {
			f.cat.Objects[i].Fields = append(o.Fields, dnc)
		}
		if o.Name == "Account" {
			f.cat.Objects[i].Fields = append(o.Fields, metadata.Field{Name: "IsPersonAccount", Type: "boolean"}, opt, call)
		}
	}
	header := []string{"IsPersonAccount", "PersonHasOptedOutOfEmail", "PersonDoNotCall"}
	for _, c := range []struct{ person, cell, optOut, doNotCall string }{
		{"false", "false", "false", ""}, {"", "", "false", ""}, {"false", "true", "true", "true"}, {"true", "false", "false", "false"}, {"true", "true", "true", "true"},
	} {
		got := f.row(t, "Account", "load", header, []string{c.person, c.cell, c.cell})
		if v, ok := got.Values["PersonHasOptedOutOfEmail"]; !ok || v != c.optOut {
			t.Fatal(c, got)
		}
		if v, ok := got.Values["PersonDoNotCall"]; !ok || v != c.doNotCall {
			t.Fatal(c, got)
		}
	}
}
