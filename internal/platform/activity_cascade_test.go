package platform

import (
	"context"
	"fmt"
	"strings"
	"testing"
)

func lifecycleActivities(t *testing.T, f writeFixture, who, what string) map[string]string {
	t.Helper()
	ids := map[string]string{}
	for _, obj := range []string{"Task", "Event"} {
		d := map[string]any{"Subject": "Follow up"}
		if who != "" {
			d["WhoId"] = who
		}
		if what != "" {
			d["WhatId"] = what
		}
		if obj == "Event" {
			d["StartDateTime"] = "2026-12-11T09:00:00Z"
			d["EndDateTime"] = "2026-12-11T09:30:00Z"
		}
		ids[obj] = mustCreate(t, f, f.user, obj, d)
	}
	return ids
}

// Backdate only the system stamp so the assertion is independent of clock resolution.
func checkSystemRewrite(t *testing.T, f writeFixture, ids map[string]string) func() {
	t.Helper()
	before := map[string]map[string]any{}
	for obj, id := range ids {
		table := strings.ToLower(obj) + "s"
		conversionSQL(t, f, "UPDATE public."+table+" SET system_modstamp='2000-01-01' WHERE tenant_id=$1 AND id=$2", id)
		row := conversionRow(t, f, obj, id)
		before[obj] = map[string]any{"LastModifiedDate": row["LastModifiedDate"], "LastModifiedById": row["LastModifiedById"]}
	}
	return func() {
		t.Helper()
		for obj, id := range ids {
			table := strings.ToLower(obj) + "s"
			if f.setupCount("SELECT count(*) FROM public."+table+" WHERE tenant_id=$1 AND id=$2 AND system_modstamp>'2000-01-01'", id) != 1 {
				t.Errorf("%s SystemModstamp did not advance", obj)
			}
			assertConversionFields(t, conversionRow(t, f, obj, id), before[obj])
		}
	}
}

func requireBinned(t *testing.T, f writeFixture, ids map[string]string, root string) {
	t.Helper()
	for obj, id := range ids {
		table := strings.ToLower(obj) + "s"
		if n := f.setupCount("SELECT count(*) FROM public."+table+" WHERE tenant_id=$1 AND id=$2", id); n != 0 {
			t.Errorf("%s still live", obj)
		}
		if n := f.setupCount("SELECT count(*) FROM sc_bin."+table+" WHERE tenant_id=$1 AND id=$2 AND delete_root=$3", id, root); n != 1 {
			t.Errorf("%s absent from parent bin", obj)
		}
	}
}

func TestDeleteWhatBinsActivities(t *testing.T) {
	f := newWriteFixture(t)
	c := taskContact(t, f, taskAccount(t, f))
	ids := lifecycleActivities(t, f, c, f.account)
	ids["Note"] = mustCreate(t, f, f.user, "Note", map[string]any{"ParentId": f.account, "Title": "Remember"})
	if err := deleteAs(t, f, f.user, "Account", f.account); err != nil {
		t.Fatal(err)
	}
	requireBinned(t, f, ids, f.account)
}

func TestDeleteWhoBinsActivitiesEvenWithWhat(t *testing.T) {
	f := newWriteFixture(t)
	c := taskContact(t, f, f.account)
	ids := lifecycleActivities(t, f, c, f.account)
	if err := deleteAs(t, f, f.user, "Contact", c); err != nil {
		t.Fatal(err)
	}
	requireBinned(t, f, ids, c)
}

func TestDeleteContactBinsOthersTasks(t *testing.T) {
	f := newWriteFixture(t)
	u := sharingUser(t, f, "contact-owner", "Standard User")
	c := mustCreate(t, f, u, "Contact", map[string]any{"LastName": "Owner"})
	task := mustCreate(t, f, f.user, "Task", map[string]any{"WhoId": c})
	conversionSQL(t, f, `DELETE FROM sc_setup.object_permissions o USING sc_setup.profiles p WHERE o.tenant_id=$1 AND p.tenant_id=o.tenant_id AND p.permission_set_id=o.parent_id AND p.name='Standard User' AND o.sobject_type='Task'`)
	if err := as(t, f, u, func(s *Store, p Principal) error {
		_, e := s.recordTx(p).Read(context.Background(), "Task", task)
		return e
	}); err == nil {
		t.Fatal("task visible before delete")
	}
	if err := deleteAs(t, f, u, "Contact", c); err != nil {
		t.Fatal(err)
	}
	requireBinned(t, f, map[string]string{"Task": task}, c)
}

func TestUndeleteRestoresActivities(t *testing.T) {
	f := newWriteFixture(t)
	c := taskContact(t, f, f.account)
	d := opportunityData()
	old := taskAccount(t, f)
	d["AccountId"] = old
	opp := mustCreate(t, f, f.user, "Opportunity", d)
	note := mustCreate(t, f, f.user, "Note", map[string]any{"ParentId": c, "Title": "Remember"})
	ids := lifecycleActivities(t, f, c, opp)
	if err := deleteAs(t, f, f.user, "Contact", c); err != nil {
		t.Fatal(err)
	}
	a := taskAccount(t, f)
	if err := updateAs(t, f, f.user, "Opportunity", opp, map[string]any{"AccountId": a}); err != nil {
		t.Fatal(err)
	}
	if err := deleteAs(t, f, f.user, "Account", old); err != nil {
		t.Fatal(err)
	}
	if err := as(t, f, f.user, func(s *Store, p Principal) error {
		r, e := s.recordTx(p).Undelete(context.Background(), []string{c})
		if e == nil && !r[0].Success {
			return fmt.Errorf("restore: %v", r[0].Err)
		}
		return e
	}); err != nil {
		t.Fatal(err)
	}
	assertConversionFields(t, conversionRow(t, f, "Note", note), map[string]any{"ParentId": c})
	for obj, id := range ids {
		assertConversionFields(t, conversionRow(t, f, obj, id), map[string]any{"WhoId": c, "WhatId": opp, "AccountId": a})
	}
}

func TestContactMoveMovesTaskAccount(t *testing.T) {
	f := newWriteFixture(t)
	c := taskContact(t, f, f.account)
	a := taskAccount(t, f)
	d := opportunityData()
	d["AccountId"] = f.account
	opp := mustCreate(t, f, f.user, "Opportunity", d)
	for _, what := range []string{"", opp, f.account} {
		ids := lifecycleActivities(t, f, c, what)
		if err := updateAs(t, f, f.user, "Contact", c, map[string]any{"AccountId": a}); err != nil {
			t.Fatal(err)
		}
		want := f.account
		if what == "" {
			want = a
		}
		for obj, id := range ids {
			assertConversionFields(t, conversionRow(t, f, obj, id), map[string]any{"AccountId": want})
		}
		if err := updateAs(t, f, f.user, "Contact", c, map[string]any{"AccountId": f.account}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestOpportunityMoveMovesTaskAccount(t *testing.T) {
	f := newWriteFixture(t)
	d := opportunityData()
	d["AccountId"] = f.account
	opp := mustCreate(t, f, f.user, "Opportunity", d)
	ids := lifecycleActivities(t, f, taskContact(t, f, f.account), opp)
	checkAudit := checkSystemRewrite(t, f, ids)
	a := taskAccount(t, f)
	if err := updateAs(t, f, f.user, "Opportunity", opp, map[string]any{"AccountId": a}); err != nil {
		t.Fatal(err)
	}
	for obj, id := range ids {
		assertConversionFields(t, conversionRow(t, f, obj, id), map[string]any{"AccountId": a})
	}
	checkAudit()
}
