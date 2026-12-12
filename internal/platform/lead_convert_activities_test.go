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
	r, err := convertAs(t, f, f.user, records.ConvertRequest{LeadID: lead, ConvertedStatus: "Qualified", DoNotCreateOpportunity: noOpp})
	if err != nil {
		t.Fatal(err)
	}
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
	r, err := convertAs(t, f, f.user, records.ConvertRequest{LeadID: lead, ConvertedStatus: "Qualified"})
	if err != nil {
		t.Fatal(err)
	}
	assertConversionFields(t, conversionRow(t, f, "Note", id), map[string]any{"ParentId": r.ContactID})
}
