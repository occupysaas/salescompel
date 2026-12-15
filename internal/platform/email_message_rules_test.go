package platform

import (
	"errors"
	"testing"
)

// Plan 52, D52-16: REST writes of EmailMessage.

func createEmail(t *testing.T, f writeFixture, data map[string]any) string {
	t.Helper()
	return mustCreate(t, f, f.user, "EmailMessage", data)
}

func wantDraftRefusal(t *testing.T, what string, err error) {
	t.Helper()
	var api *APIError
	if !errors.As(err, &api) || api.Code != "INSUFFICIENT_ACCESS_OR_READONLY" || api.Message != "Can only be updated in the draft state" {
		t.Fatalf("%s: got %v, want the draft state refusal", what, err)
	}
}

func TestEmailMessageDraftDefault(t *testing.T) {
	f := newWriteFixture(t)
	u := sharingUser(t, f, "email-creator", "Standard User")
	id := mustCreate(t, f, u, "EmailMessage", map[string]any{"Subject": "Hello"})
	assertConversionFields(t, conversionRow(t, f, "EmailMessage", id), map[string]any{"Status": "5"})
	if f.setupCount("SELECT count(*) FROM public.email_messages WHERE tenant_id=$1 AND id=$2 AND owner_id=$3", id, u) != 1 {
		t.Error("creator does not own the email")
	}
	sent := createEmail(t, f, map[string]any{"Subject": "Sent", "Status": "3"})
	assertConversionFields(t, conversionRow(t, f, "EmailMessage", sent), map[string]any{"Status": "3"})
}

func TestEmailMessageSentNotEditable(t *testing.T) {
	f := newWriteFixture(t)
	id := createEmail(t, f, map[string]any{"Subject": "Sent", "Status": "3"})
	wantDraftRefusal(t, "subject edit", updateAs(t, f, f.user, "EmailMessage", id, map[string]any{"Subject": "Edited"}))
	// The stored status decides, not the one sent.
	wantDraftRefusal(t, "back to draft", updateAs(t, f, f.user, "EmailMessage", id, map[string]any{"Status": "5", "Subject": "Edited"}))
	assertConversionFields(t, conversionRow(t, f, "EmailMessage", id), map[string]any{"Status": "3", "Subject": "Sent"})
}

func TestEmailMessageDraftEditable(t *testing.T) {
	f := newWriteFixture(t)
	id := createEmail(t, f, map[string]any{"Subject": "Draft"})
	if err := updateAs(t, f, f.user, "EmailMessage", id, map[string]any{"Subject": "Edited", "Status": "3"}); err != nil {
		t.Fatal(err)
	}
	assertConversionFields(t, conversionRow(t, f, "EmailMessage", id), map[string]any{"Status": "3", "Subject": "Edited"})
	wantDraftRefusal(t, "after sending", updateAs(t, f, f.user, "EmailMessage", id, map[string]any{"Subject": "Again"}))
}

func TestEmailMessageNameIsSubject(t *testing.T) {
	f := newWriteFixture(t)
	id := createEmail(t, f, map[string]any{"Subject": "Hello"})
	assertConversionFields(t, conversionRow(t, f, "EmailMessage", id), map[string]any{"Name": "Hello"})
	if err := updateAs(t, f, f.user, "EmailMessage", id, map[string]any{"Subject": "Renamed"}); err != nil {
		t.Fatal(err)
	}
	assertConversionFields(t, conversionRow(t, f, "EmailMessage", id), map[string]any{"Name": "Renamed"})
}

func TestEmailRelationObjectType(t *testing.T) {
	f := newWriteFixture(t)
	message := createEmail(t, f, map[string]any{"Subject": "Hello"})
	c := taskContact(t, f, f.account)
	lead := taskLead(t, f)
	for want, person := range map[string]any{"Contact": c, "Lead": lead, "<nil>": nil} {
		d := map[string]any{"EmailMessageId": message, "RelationType": "ToAddress", "RelationAddress": "to@example.com"}
		if person != nil {
			d["RelationId"] = person
		}
		id := mustCreate(t, f, f.user, "EmailMessageRelation", d)
		assertConversionFields(t, conversionRow(t, f, "EmailMessageRelation", id), map[string]any{"RelationObjectType": want})
	}
}
