package platform

import (
	"testing"

	"salescompel/internal/records"
)

func checkConvertedActivities(t *testing.T, noOpp bool) {
	t.Helper()
	f := newWriteFixture(t)
	lead := taskLead(t, f)
	ids := lifecycleActivities(t, f, lead, "")
	checkAudit := checkSystemRewrite(t, f, ids)
	r, err := convertAs(t, f, f.user, records.ConvertRequest{LeadID: lead, ConvertedStatus: "Qualified", DoNotCreateOpportunity: noOpp})
	if err != nil {
		t.Fatal(err)
	}
	checkAudit()
	var what any
	if !noOpp {
		if r.OpportunityID == nil {
			t.Fatal("missing opportunity")
		}
		what = *r.OpportunityID
	}
	for obj, id := range ids {
		assertConversionFields(t, conversionRow(t, f, obj, id), map[string]any{"WhoId": r.ContactID, "WhatId": what, "AccountId": r.AccountID})
	}
}
func TestConvertMovesActivities(t *testing.T)     { checkConvertedActivities(t, false) }
func TestConvertNoOppLeavesWhatNull(t *testing.T) { checkConvertedActivities(t, true) }
func TestConvertMovesNotes(t *testing.T) {
	f := newWriteFixture(t)
	lead := taskLead(t, f)
	id := mustCreate(t, f, f.user, "Note", map[string]any{"ParentId": lead, "Title": "Follow up"})
	checkAudit := checkSystemRewrite(t, f, map[string]string{"Note": id})
	r, err := convertAs(t, f, f.user, records.ConvertRequest{LeadID: lead, ConvertedStatus: "Qualified"})
	if err != nil {
		t.Fatal(err)
	}
	checkAudit()
	assertConversionFields(t, conversionRow(t, f, "Note", id), map[string]any{"ParentId": r.ContactID})
}
