package records

import "testing"

// A person account's opt-out and bounce fields reach its contact; a business
// account has none (Plan 80, D80-23).
func TestPersonAccountEmailMirrors(t *testing.T) {
	b, d := personFixture(t, "")
	id := b.create("Account", d)
	const pair = `select count(*) from accounts a join contacts c on c.tenant_id=a.tenant_id and c.id=a.person_contact_id
 where a.tenant_id=$1 and a.id=$2 and `
	if b.count(pair+"a.person_has_opted_out_of_email is false and c.has_opted_out_of_email is false", id) != 1 {
		t.Fatal("a new person account is not opted in on both rows")
	}
	b.update("Account", id, map[string]any{"PersonHasOptedOutOfEmail": true, "PersonEmailBouncedDate": "2026-12-01T10:00:00.000+0000", "PersonEmailBouncedReason": "550 unknown user"})
	if b.count(pair+`c.has_opted_out_of_email and c.email_bounced_date='2026-12-01T10:00:00Z' and c.email_bounced_reason='550 unknown user'
 and a.person_email_bounced_date=c.email_bounced_date and a.person_email_bounced_reason=c.email_bounced_reason`, id) != 1 {
		t.Fatal("the contact did not get the opt-out and the bounce")
	}
	b.update("Account", id, map[string]any{"PersonEmailBouncedDate": nil, "PersonEmailBouncedReason": nil})
	if b.count(pair+"c.email_bounced_date is null and c.email_bounced_reason is null and a.person_email_bounced_date is null", id) != 1 {
		t.Fatal("clearing the bounce on the account left it on the contact")
	}

	business := b.create("Account", map[string]any{"Name": "Acme", "PersonHasOptedOutOfEmail": false, "PersonEmailBouncedReason": nil})
	if b.count("select count(*) from accounts where tenant_id=$1 and id=$2 and person_has_opted_out_of_email is null and person_email_bounced_reason is null", business) != 1 {
		t.Fatal("a business account stored a person value")
	}
	personRefusal(b, "Account", business, map[string]any{"PersonEmailBouncedReason": "550"}, "INVALID_FIELD_FOR_INSERT_UPDATE", "Unable to create/update fields: PersonEmailBouncedReason")
	personRefusal(b, "Account", business, map[string]any{"PersonHasOptedOutOfEmail": true}, "INVALID_FIELD_FOR_INSERT_UPDATE", "Unable to create/update fields: PersonHasOptedOutOfEmail")
}
