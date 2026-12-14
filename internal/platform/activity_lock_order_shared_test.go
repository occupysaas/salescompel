package platform

import (
	"context"
	"testing"

	"salescompel/internal/metadata"
)

// opportunityThenRole holds an Opportunity delete's first locks: the
// Opportunity, then one of its contact roles.
const opportunityThenRole = `WITH parent AS MATERIALIZED (
 SELECT id FROM public.opportunities WHERE tenant_id=$1
 AND id=(SELECT opportunity_id FROM public.opportunity_contact_roles WHERE tenant_id=$1 AND id=$2) FOR UPDATE)
 SELECT r.id FROM public.opportunity_contact_roles r JOIN parent ON parent.id=r.opportunity_id
 WHERE r.tenant_id=$1 AND r.id=$2 FOR UPDATE OF r`

func deleteOpportunityOp(o string) activityOperation {
	return func(ctx context.Context, s *Store, p Principal) error {
		return s.recordTx(p).Delete(ctx, "Opportunity", o)
	}
}

func deleteContactOp(c string) activityOperation {
	return func(ctx context.Context, s *Store, p Principal) error { return s.recordTx(p).Delete(ctx, "Contact", c) }
}

// dealContactObject creates a junction whose name sorts before
// OpportunityContactRole, with master-detail fields to both deleted parents.
func dealContactObject(t *testing.T, f writeFixture) {
	t.Helper()
	ctx := context.Background()
	if _, e := metadata.CreateObject(ctx, f.s.pool, f.tenant, metadata.ObjectInput{Name: "Deal_Contact__c", Label: "Deal Contact", PluralLabel: "Deal Contacts"}); e != nil {
		t.Fatal(e)
	}
	for _, master := range []string{"Contact", "Opportunity"} {
		in := metadata.FieldInput{Object: "Deal_Contact__c", Name: master + "__c", Label: master, Type: "MasterDetail", ReferenceTo: master}
		if _, e := metadata.CreateField(ctx, f.s.pool, f.tenant, in); e != nil {
			t.Fatal(e)
		}
	}
}

// Important C: the Contact delete cascades into the junction before the
// contact role; the Opportunity delete must not hold the role while it waits
// for the junction.
func TestContactDeleteConcurrentOpportunityDeleteWithJunction(t *testing.T) {
	f := newWriteFixture(t)
	dealContactObject(t, f)
	c := taskContact(t, f, f.account)
	o := mustCreate(t, f, f.user, "Opportunity", opportunityData())
	role := mustCreate(t, f, f.user, "OpportunityContactRole", map[string]any{"ContactId": c, "OpportunityId": o})
	deal := mustCreate(t, f, f.user, "Deal_Contact__c", map[string]any{"Name": "Deal", "Contact__c": c, "Opportunity__c": o})
	runActivityContenders(t, f, opportunityThenRole, role, deleteOpportunityOp(o), deleteContactOp(c))
	if f.setupCount("SELECT count(*) FROM sc_bin.opportunity_contact_roles WHERE tenant_id=$1 AND id=$2 AND delete_root=$3", role, o) != 1 {
		t.Error("contact role absent from Opportunity bin")
	}
	var table string
	if err := f.s.pool.QueryRow(context.Background(), "SELECT physical_table FROM sc_catalog.objects WHERE tenant_id=$1 AND api_name='Deal_Contact__c'", f.tenant).Scan(&table); err != nil {
		t.Fatal(err)
	}
	if f.setupCount("SELECT count(*) FROM sc_bin."+table+" WHERE tenant_id=$1 AND id=$2 AND delete_root=$3", deal, o) != 1 {
		t.Error("junction absent from Opportunity bin")
	}
}

// Note D: the Contact delete clears a converted Lead whose Opportunity FK it
// then rechecks; it must reserve that Opportunity before locking the Lead.
func TestContactDeleteConcurrentOpportunityDeleteWithConvertedLead(t *testing.T) {
	f := newWriteFixture(t)
	c := taskContact(t, f, f.account)
	o := mustCreate(t, f, f.user, "Opportunity", opportunityData())
	lead := mustCreate(t, f, f.user, "Lead", map[string]any{"LastName": "Turner", "Company": "Example"})
	if _, err := f.s.pool.Exec(context.Background(), `UPDATE public.leads SET status='Qualified',is_converted=true,converted_date=(now() AT TIME ZONE 'UTC')::date,converted_account_id=$3,converted_contact_id=$4,converted_opportunity_id=$5 WHERE tenant_id=$1 AND id=$2`, f.tenant, lead, f.account, c, o); err != nil {
		t.Fatal(err)
	}
	runActivityContenders(t, f, "SELECT id FROM public.opportunities WHERE tenant_id=$1 AND id=$2 FOR UPDATE", o, deleteOpportunityOp(o), deleteContactOp(c))
	if f.setupCount("SELECT count(*) FROM public.leads WHERE tenant_id=$1 AND id=$2 AND converted_contact_id IS NULL AND converted_opportunity_id IS NULL", lead) != 1 {
		t.Error("converted Lead kept a deleted link")
	}
	if f.setupCount("SELECT count(*) FROM public.contacts WHERE tenant_id=$1 AND id=$2", c) != 0 {
		t.Error("Contact still live")
	}
}

// contactLookupOpportunity gives Opportunity a SetNull lookup to Contact and
// returns an Opportunity whose lookup and Task both name a new Contact.
func contactLookupOpportunity(t *testing.T, f writeFixture) (contact, opp, task string) {
	t.Helper()
	in := metadata.FieldInput{Object: "Opportunity", Name: "Primary_Contact__c", Label: "Primary Contact", Type: "Lookup", ReferenceTo: "Contact"}
	if _, e := metadata.CreateField(context.Background(), f.s.pool, f.tenant, in); e != nil {
		t.Fatal(e)
	}
	contact = taskContact(t, f, f.account)
	d := opportunityData()
	d["AccountId"] = f.account
	d["Primary_Contact__c"] = contact
	opp = mustCreate(t, f, f.user, "Opportunity", d)
	task = mustCreate(t, f, f.user, "Task", map[string]any{"WhoId": contact, "WhatId": opp})
	return
}

const holdOpportunityNKU = "SELECT id FROM public.opportunities WHERE tenant_id=$1 AND id=$2 FOR NO KEY UPDATE"

// Important E: restoreLinks rewrites the Opportunity, so the Contact delete
// must take that lock before the Task an account move syncs.
func TestContactDeleteConcurrentOpportunityMoveWithContactLookup(t *testing.T) {
	f := newWriteFixture(t)
	c, o, task := contactLookupOpportunity(t, f)
	a := taskAccount(t, f)
	runActivityContenders(t, f, holdOpportunityNKU, o,
		func(ctx context.Context, s *Store, p Principal) error {
			return s.recordTx(p).Update(ctx, "Opportunity", o, map[string]any{"AccountId": a})
		}, deleteContactOp(c))
	requireBinned(t, f, map[string]string{"Task": task}, c)
	if !t.Failed() {
		assertConversionFields(t, conversionRow(t, f, "Opportunity", o), map[string]any{"AccountId": a, "Primary_Contact__c": nil})
	}
}

// The same upgrade against an OCR edit, which locks the Opportunity first.
func TestContactDeleteConcurrentContactRoleEditWithContactLookup(t *testing.T) {
	f := newWriteFixture(t)
	c, o, _ := contactLookupOpportunity(t, f)
	role := mustCreate(t, f, f.user, "OpportunityContactRole", map[string]any{"ContactId": c, "OpportunityId": o})
	runActivityContenders(t, f, holdOpportunityNKU, o,
		func(ctx context.Context, s *Store, p Principal) error {
			return s.recordTx(p).Update(ctx, "OpportunityContactRole", role, map[string]any{"IsPrimary": true})
		}, deleteContactOp(c))
	if f.setupCount("SELECT count(*) FROM sc_bin.opportunity_contact_roles WHERE tenant_id=$1 AND id=$2 AND delete_root=$3 AND is_primary", role, c) != 1 {
		t.Error("contact role absent from Contact bin or lost the committed edit")
	}
}
