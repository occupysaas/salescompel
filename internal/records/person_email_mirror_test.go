package records

import (
	"context"
	"testing"
	"time"
)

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
	if b.count("select count(*) from accounts where tenant_id=$1 and id=$2 and person_has_opted_out_of_email is false and person_email_bounced_reason is null", business) != 1 {
		t.Fatal("a business account stored a person value or a blank opt-out")
	}
	personRefusal(b, "Account", business, map[string]any{"PersonEmailBouncedReason": "550"}, "INVALID_FIELD_FOR_INSERT_UPDATE", "Unable to create/update fields: PersonEmailBouncedReason")
	personRefusal(b, "Account", business, map[string]any{"PersonHasOptedOutOfEmail": true}, "INVALID_FIELD_FOR_INSERT_UPDATE", "Unable to create/update fields: PersonHasOptedOutOfEmail")
}

// A Lead converted into a new person account keeps its opt-out on the
// contact and the account (D80-15, D80-23).
func TestConvertLeadToPersonAccountKeepsOptOut(t *testing.T) {
	b, _ := personFixture(t, "")
	lead := b.create("Lead", map[string]any{"LastName": "Lee", "Email": "lee@example.org", "HasOptedOutOfEmail": true})
	r, err := convertPersonFixture(b, lead, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if b.count(`select count(*) from accounts a join contacts c on c.tenant_id=a.tenant_id and c.id=a.person_contact_id
 where a.tenant_id=$1 and a.id=$2 and a.is_person_account and c.has_opted_out_of_email and a.person_has_opted_out_of_email`, r.AccountID) != 1 {
		t.Fatal("the opt-out was lost", r)
	}
}

// A hard bounce of a person contact shows on its account too (D80-23).
func TestMarkBouncedPersonAccount(t *testing.T) {
	b, d := personFixture(t, "")
	id := b.create("Account", d)
	contact := b.text("select person_contact_id from accounts where tenant_id=$1 and id=$2", id)
	at := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	if err := b.binTx(b.p, func(tx *Tx) error {
		marked, err := tx.MarkBounced(b.ctx, EmailBounce{PersonID: contact, Address: "ADA@example.org", Hard: true, At: at, Reason: "550 unknown user"})
		if err == nil && !marked {
			t.Error("nothing marked")
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if b.count(`select count(*) from accounts a join contacts c on c.tenant_id=a.tenant_id and c.id=a.person_contact_id
 where a.tenant_id=$1 and a.id=$2 and c.email_bounced_date=$3 and a.person_email_bounced_date=$3
 and c.email_bounced_reason='550 unknown user' and a.person_email_bounced_reason='550 unknown user'`, id, at) != 1 {
		t.Fatal("the account does not show the bounce")
	}
}

// Deleting a person account locks it, then its Opportunities, then its
// contact. A bounce of mail related to such an Opportunity waits for the
// account before it locks anything of its own, so neither is a deadlock victim.
func TestMarkBouncedLocksPersonAccountFirst(t *testing.T) {
	b, d := personFixture(t, "")
	id := b.create("Account", d)
	contact := b.text("select person_contact_id from accounts where tenant_id=$1 and id=$2", id)
	stage := b.text("select api_name from sc_setup.opportunity_stages where tenant_id=$1 and not is_closed order by sort_order limit 1")
	opp := b.create("Opportunity", map[string]any{"Name": "Deal", "StageName": stage, "CloseDate": "2026-12-31", "AccountId": id})
	message := b.create("EmailMessage", map[string]any{"Subject": "Hi", "RelatedToId": opp})
	ctx := context.Background()
	hold, err := b.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer hold.Rollback(ctx)
	var blocker int
	if err = hold.QueryRow(ctx, "SELECT pg_backend_pid() FROM (SELECT set_config('salescompel.tenant_id',$1,true)) s", b.p.Tenant).Scan(&blocker); err != nil {
		t.Fatal(err)
	}
	if _, err = hold.Exec(ctx, "SELECT FROM public.accounts WHERE tenant_id=$1 AND id=$2 FOR UPDATE", b.p.Tenant, id); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		tx, err := b.pool.Begin(ctx)
		if err != nil {
			done <- err
			return
		}
		defer tx.Rollback(ctx)
		if _, err = tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", b.p.Tenant); err == nil {
			_, err = (&Tx{db: tx, principal: b.p, catalog: *b.p.Catalog}).MarkBounced(ctx, EmailBounce{PersonID: contact, EmailMessageID: message, Address: "ada@example.org", Hard: true, At: time.Now().UTC(), Reason: "550"})
		}
		if err == nil {
			err = tx.Commit(ctx)
		}
		done <- err
	}()
	for deadline := time.Now().Add(time.Minute); ; time.Sleep(10 * time.Millisecond) {
		if b.count("SELECT count(*) FROM pg_stat_activity WHERE $2::int=ANY(pg_blocking_pids(pid)) AND $1<>''", blocker) > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the bounce doesn't wait for the person account")
		}
	}
	for _, sql := range []string{
		"SELECT FROM public.opportunities WHERE tenant_id=$1 FOR UPDATE NOWAIT", "SELECT FROM public.contacts WHERE tenant_id=$1 FOR UPDATE NOWAIT",
		"SELECT FROM public.email_messages WHERE tenant_id=$1 FOR UPDATE NOWAIT",
	} {
		if _, err = hold.Exec(ctx, sql, b.p.Tenant); err != nil {
			t.Fatal("the bounce holds a lock already: ", err)
		}
	}
	if err = hold.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if err = <-done; err != nil {
		t.Fatal(err)
	}
	if b.count("select count(*) from accounts where tenant_id=$1 and id=$2 and person_email_bounced_reason='550'", id) != 1 {
		t.Fatal("the account does not show the bounce")
	}
}

// A soft bounce, or a hard one to an address the contact no longer has,
// leaves the person account as it is.
func TestMarkBouncedPersonAccountUnchanged(t *testing.T) {
	b, d := personFixture(t, "")
	id := b.create("Account", d)
	contact := b.text("select person_contact_id from accounts where tenant_id=$1 and id=$2", id)
	for _, bounce := range []EmailBounce{{Address: "ada@example.org"}, {Address: "old@example.org", Hard: true}} {
		bounce.PersonID, bounce.At, bounce.Reason = contact, time.Now().UTC(), "550"
		if err := b.binTx(b.p, func(tx *Tx) error { _, err := tx.MarkBounced(b.ctx, bounce); return err }); err != nil {
			t.Fatal(err)
		}
	}
	if b.count("select count(*) from accounts a join contacts c on c.id=a.person_contact_id where a.tenant_id=$1 and a.id=$2 and a.person_email_bounced_date is null and c.email_bounced_date is null", id) != 1 {
		t.Fatal("a soft or stale bounce marked the person")
	}
}
