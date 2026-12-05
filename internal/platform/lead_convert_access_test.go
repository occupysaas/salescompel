package platform

import (
	"context"
	"errors"
	"salescompel/internal/records"
	"testing"
)

func TestConvertLeadSharingPrerequisite(t *testing.T) {
	f := newWriteFixture(t)
	owner := sharingUser(t, f, "lead-owner", "Standard User")
	peer := sharingUser(t, f, "lead-peer", "Standard User")
	id := mustCreate(t, f, owner, "Lead", map[string]any{"LastName": "Turner", "Company": "Example"})
	setOWD(t, f, "Lead", "Read")
	wantCode(t, "read-only lead", updateAs(t, f, peer, "Lead", id, map[string]any{"Company": "Changed"}), "INSUFFICIENT_ACCESS_OR_READONLY")
	setOWD(t, f, "Lead", "None")
	wantCode(t, "hidden lead", updateAs(t, f, peer, "Lead", id, map[string]any{"Company": "Changed"}), "NOT_FOUND")
}

func wantConvertError(t *testing.T, err error, code, message string) {
	t.Helper()
	wantCode(t, "conversion", err, code)
	var api *APIError
	if !errors.As(err, &api) || api.Message != message {
		t.Fatalf("got %v, want message %q", err, message)
	}
}
func conversionSQL(t *testing.T, f writeFixture, sql string, args ...any) {
	t.Helper()
	if _, err := f.s.pool.Exec(context.Background(), sql, append([]any{f.tenant}, args...)...); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.pool.Exec(context.Background(), "UPDATE sc_setup.revisions SET revision=revision+1 WHERE tenant_id=$1", f.tenant); err != nil {
		t.Fatal(err)
	}
}
func TestConvertValidation(t *testing.T) {
	f := newWriteFixture(t)
	id := conversionLead(t, f, f.user)
	for _, tc := range []struct{ status, account, contact, code, msg string }{
		{"", "", "003000000000000AAA", "REQUIRED_FIELD_MISSING", "convertedStatus is required."},
		{"New", "", "003000000000000AAA", "INVALID_STATUS", "invalid convertedStatus: New"},
		{"Bogus", "", "", "INVALID_STATUS", "invalid convertedStatus: Bogus"},
		{"Qualified", "", "003000000000000AAA", "REQUIRED_FIELD_MISSING", "accountId must be specified if contactId is not null"},
	} {
		_, err := convertAs(t, f, f.user, records.ConvertRequest{LeadID: id, ConvertedStatus: tc.status, AccountID: tc.account, ContactID: tc.contact})
		wantConvertError(t, err, tc.code, tc.msg)
	}
	conversionSQL(t, f, "UPDATE sc_setup.lead_statuses SET is_active=false WHERE tenant_id=$1 AND api_name='Qualified'")
	_, err := convertAs(t, f, f.user, records.ConvertRequest{LeadID: id, ConvertedStatus: "Qualified"})
	wantConvertError(t, err, "INVALID_STATUS", "invalid convertedStatus: Qualified")
}
func TestConvertAccess(t *testing.T) {
	f := newWriteFixture(t)
	peer := sharingUser(t, f, "convert-peer", "Standard User")
	id := conversionLead(t, f, f.user)
	req := records.ConvertRequest{LeadID: id, ConvertedStatus: "Qualified", DoNotCreateOpportunity: true}
	conversionSQL(t, f, `UPDATE sc_setup.permission_sets SET permissions_convert_leads=false WHERE tenant_id=$1 AND label='Standard User'`)
	_, err := convertAs(t, f, peer, req)
	wantConvertError(t, err, "INSUFFICIENT_ACCESS", "You don't have permission to convert leads.")
	_, err = convertAs(t, f, peer, records.ConvertRequest{LeadID: id})
	wantConvertError(t, err, "INSUFFICIENT_ACCESS", "You don't have permission to convert leads.")
	conversionSQL(t, f, `UPDATE sc_setup.permission_sets SET permissions_convert_leads=true WHERE tenant_id=$1 AND label='Standard User'`)
	setOWD(t, f, "Lead", "None")
	_, err = convertAs(t, f, peer, req)
	wantCode(t, "hidden lead", err, "NOT_FOUND")
	setOWD(t, f, "Lead", "Read")
	_, err = convertAs(t, f, peer, req)
	wantCode(t, "read-only sharing", err, "INSUFFICIENT_ACCESS_OR_READONLY")
	setOWD(t, f, "Lead", "Edit")
	conversionSQL(t, f, `UPDATE sc_setup.object_permissions SET permissions_edit=false,permissions_delete=false WHERE tenant_id=$1 AND sobject_type='Lead'`)
	_, err = convertAs(t, f, peer, req)
	wantCode(t, "object Edit", err, "INSUFFICIENT_ACCESS_OR_READONLY")
	conversionSQL(t, f, `UPDATE sc_setup.object_permissions SET permissions_edit=true,permissions_delete=true WHERE tenant_id=$1 AND sobject_type='Lead'`)
	setOWD(t, f, "Account", "None")
	for _, account := range []string{f.account, "001000000000000AAA"} {
		req.AccountID = account
		_, err = convertAs(t, f, peer, req)
		wantConvertError(t, err, "INSUFFICIENT_ACCESS_ON_CROSS_REFERENCE_ENTITY", "You do not have the required permissions. To continue, you must have the 'Read' permission on the selected account record.")
	}
	setOWD(t, f, "Account", "Read")
	req.AccountID = f.account
	contact := mustCreate(t, f, f.user, "Contact", map[string]any{"LastName": "Existing", "AccountId": f.account})
	setOWD(t, f, "Contact", "None")
	for _, contactID := range []string{contact, "003000000000000AAA"} {
		req.ContactID = contactID
		_, err = convertAs(t, f, peer, req)
		wantConvertError(t, err, "INSUFFICIENT_ACCESS_ON_CROSS_REFERENCE_ENTITY", "You do not have the required permissions. To continue, you must have the 'Read' permission on the selected contact record.")
	}
	setOWD(t, f, "Contact", "Read")
	req.ContactID = contact
	_, err = convertAs(t, f, peer, req)
	wantConvertError(t, err, "INSUFFICIENT_ACCESS_ON_CROSS_REFERENCE_ENTITY", "You do not have the required permissions. To continue, you must have the 'Edit' permission on the selected contact record.")
	setOWD(t, f, "Contact", "Edit")
	other := mustCreate(t, f, f.user, "Account", map[string]any{"Name": "Other"})
	req.AccountID = other
	_, err = convertAs(t, f, peer, req)
	wantConvertError(t, err, "INVALID_ID_FIELD", "We can't convert the lead because the contact isn't associated with the account.")
	req.AccountID = ""
	req.ContactID = ""
	for _, object := range []string{"Contact", "Opportunity"} {
		t.Run("missing Create on "+object, func(t *testing.T) {
			before := map[string]int{}
			for _, table := range []string{"accounts", "contacts", "opportunities", "opportunity_contact_roles"} {
				before[table] = f.setupCount("SELECT count(*) FROM public." + table + " WHERE tenant_id=$1")
			}
			setProfileObject(t, f, object, "permissions_create=false")
			req.DoNotCreateOpportunity = false
			_, err := convertAs(t, f, peer, req)
			wantCode(t, object+" Create", err, "INSUFFICIENT_ACCESS_OR_READONLY")
			for table, count := range before {
				if got := f.setupCount("SELECT count(*) FROM public." + table + " WHERE tenant_id=$1"); got != count {
					t.Errorf("%s rows after refused conversion: got %d, want %d", table, got, count)
				}
			}
			assertConversionFields(t, conversionRow(t, f, "Lead", id), map[string]any{"IsConverted": false, "ConvertedAccountId": nil, "ConvertedContactId": nil, "ConvertedOpportunityId": nil})
			setProfileObject(t, f, object, "permissions_create=true")
		})
	}
}
func TestConvertFieldSecurity(t *testing.T) {
	f := newWriteFixture(t)
	user := sharingUser(t, f, "convert-fls", "Standard User")
	id := conversionLead(t, f, user)
	conversionSQL(t, f, `UPDATE sc_setup.field_permissions SET permissions_edit=false WHERE tenant_id=$1 AND field='Contact.Title'`)
	conversionSQL(t, f, `UPDATE sc_setup.field_permissions SET permissions_read=false,permissions_edit=false WHERE tenant_id=$1 AND field='Lead.Email'`)
	result, err := convertAs(t, f, user, records.ConvertRequest{LeadID: id, ConvertedStatus: "Qualified"})
	if err != nil {
		t.Fatal(err)
	}
	assertConversionFields(t, conversionRow(t, f, "Contact", result.ContactID), map[string]any{"Title": nil, "Email": nil, "LastName": "Turner"})
}

func TestConvertExistingAccountReadOnly(t *testing.T) {
	f := newWriteFixture(t)
	peer := sharingUser(t, f, "read-account", "Standard User")
	id := conversionLead(t, f, peer)
	setOWD(t, f, "Account", "Read")
	setProfileObject(t, f, "Account", "permissions_create=false,permissions_edit=false,permissions_delete=false")
	result, err := convertAs(t, f, peer, records.ConvertRequest{LeadID: id, ConvertedStatus: "Qualified", AccountID: f.account, DoNotCreateOpportunity: true})
	if err != nil {
		t.Fatal(err)
	}
	if result.AccountID != f.account {
		t.Fatal(result)
	}
	assertConversionFields(t, conversionRow(t, f, "Account", f.account), map[string]any{"Name": "Write fixture", "Phone": nil})
}
