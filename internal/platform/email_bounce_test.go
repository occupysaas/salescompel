package platform

import (
	"testing"
	"time"

	"salescompel/internal/mail/bounce"
	"salescompel/internal/mail/mailtest"
)

func trackingFixture(t *testing.T) (emailFixture, bounce.Base) {
	t.Helper()
	f := newEmailFixture(t)
	b, err := bounce.ParseBase("bounces@example.com")
	if err != nil {
		t.Fatal(err)
	}
	f.s.SetBounceBase(b)
	return f, b
}

type bounceToken struct{ address, person, message string }

// String leaves the address out: test output holds none.
func (b bounceToken) String() string { return "person " + b.person + ", message " + b.message }

func (f emailFixture) bounceTokens() []bounceToken {
	f.t.Helper()
	rows, err := f.s.pool.Query(f.t.Context(), "SELECT address,coalesce(person_id,''),coalesce(email_message_id,'') FROM sc_flow.email_bounce_tokens WHERE tenant_id=$1", f.tenant)
	if err != nil {
		f.t.Fatal(err)
	}
	defer rows.Close()
	var out []bounceToken
	for rows.Next() {
		var x bounceToken
		if err := rows.Scan(&x.address, &x.person, &x.message); err != nil {
			f.t.Fatal(err)
		}
		out = append(out, x)
	}
	if rows.Err() != nil {
		f.t.Fatal(rows.Err())
	}
	return out
}

func TestMintTargets(t *testing.T) {
	f, base := trackingFixture(t)
	contact := f.created("Contact", `{"LastName":"Pat","Email":"Pat@example.com","AccountId":"`+f.account+`"}`)
	lead := f.created("Lead", `{"LastName":"Lee","Company":"C","Email":"lee@example.com"}`)
	to := func(a ...string) emailInput { return emailInput{To: a, Subject: "Hello", Body: "x"} }
	with := func(in emailInput, person string, log bool) emailInput {
		in.RecipientID, in.Log = person, log
		return in
	}
	bcc := with(emailInput{Bcc: []string{"pat@example.com"}, Subject: "Hello", Body: "x"}, contact, false)
	for _, tc := range []struct {
		name            string
		in              emailInput
		tracked, logged bool
		person          string
		off             bool
	}{
		{name: "logged", in: with(to("to@example.com"), "", true), tracked: true, logged: true},
		{name: "contact", in: with(to("pat@example.com"), contact, false), tracked: true, person: contact},
		{name: "contact by a short id", in: with(to("pat@example.com"), contact[:15], false), tracked: true, person: contact},
		{name: "contact in Bcc", in: bcc, tracked: true, person: contact},
		{name: "lead, logged", in: with(to("lee@example.com"), lead, true), tracked: true, logged: true, person: lead},
		{name: "person with another Email, logged", in: with(to("old@example.com"), contact, true), tracked: true, logged: true},
		{name: "person with another Email", in: with(to("old@example.com"), contact, false)},
		{name: "a user", in: with(to("to@example.com"), f.user, false)},
		{name: "nobody and unlogged", in: to("to@example.com")},
		{name: "two recipients", in: with(to("pat@example.com", "b@example.com"), contact, true)},
		{name: "no bounce address", in: with(to("pat@example.com"), contact, true), off: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f.exec1("DELETE FROM sc_flow.email_bounce_tokens WHERE tenant_id=$1", f.tenant)
			f.s.SetBounceBase(base)
			if tc.off {
				f.s.SetBounceBase(bounce.Base{})
			}
			if e := f.send(f.user, tc.in); e != nil {
				t.Fatal(e)
			}
			sent := f.sink.Messages()
			_, _, tagged := base.Parse(sent[len(sent)-1].From)
			got := f.bounceTokens()
			if tagged != tc.tracked || (len(got) == 1) != tc.tracked || len(got) > 1 {
				t.Fatalf("tagged %v, tokens %v", tagged, got)
			}
			if !tc.tracked {
				return
			}
			want := append(append(tc.in.To[:0:0], tc.in.To...), tc.in.Bcc...)[0]
			if got[0].address != want || got[0].person != tc.person || (got[0].message != "") != tc.logged {
				t.Fatalf("%v, right address %v", got[0], got[0].address == want)
			}
		})
	}
}

func (f emailFixture) exec1(sql string, args ...any) {
	f.t.Helper()
	if _, err := f.s.pool.Exec(f.t.Context(), sql, args...); err != nil {
		f.t.Fatal(sql, err)
	}
}

// A person whose Email the sender can't read isn't named in a token.
func TestMintHiddenEmail(t *testing.T) {
	f, _ := trackingFixture(t)
	rep := sharingUser(t, f.writeFixture, "mint-hidden", "Standard User")
	contact := f.created("Contact", `{"LastName":"Pat","Email":"pat@example.com","AccountId":"`+f.account+`"}`)
	f.exec1("UPDATE public.contacts SET owner_id=$2 WHERE tenant_id=$1", f.tenant, rep)
	in := emailInput{To: []string{"pat@example.com"}, Subject: "Hello", Body: "x", RecipientID: contact}
	for _, want := range []int{1, 0} {
		f.exec1("DELETE FROM sc_flow.email_bounce_tokens WHERE tenant_id=$1", f.tenant)
		if e := f.send(rep, in); e != nil {
			t.Fatal(e)
		}
		if got := f.bounceTokens(); len(got) != want {
			t.Fatalf("%v, want %d", got, want)
		}
		f.exec1("UPDATE sc_setup.field_permissions SET permissions_read=false,permissions_edit=false WHERE tenant_id=$1 AND field='Contact.Email'", f.tenant)
		f.exec1("UPDATE sc_setup.revisions SET revision=revision+1 WHERE tenant_id=$1", f.tenant)
	}
}

func TestLogEmailReturnsID(t *testing.T) {
	f, _ := trackingFixture(t)
	in := basicEmail()
	in.Log = true
	if e := f.send(f.user, in); e != nil {
		t.Fatal(e)
	}
	logged := f.row("SELECT Id FROM EmailMessage")["Id"].(string)
	if got := f.bounceTokens(); len(got) != 1 || got[0].message != logged {
		t.Fatalf("%v, logged %s", got, logged)
	}
	var id string
	err := f.s.within(t.Context(), Principal{Tenant: f.tenant, User: f.user}, func(s *Store, p Principal) error {
		msg, err := s.emailMessage(t.Context(), p, in)
		if err != nil {
			return err
		}
		id, err = s.logEmail(t.Context(), p, in, msg, nil, time.Now())
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	f.row("SELECT Id FROM EmailMessage WHERE Id = '" + id + "'")
}

// A failed send leaves neither a token nor a log behind.
func TestMintRollsBackWithTheSend(t *testing.T) {
	f := newEmailFixture(t, mailtest.RejectAll(550))
	b, err := bounce.ParseBase("bounces@example.com")
	if err != nil {
		t.Fatal(err)
	}
	f.s.SetBounceBase(b)
	in := basicEmail()
	in.Log = true
	wantAction(t, f.send(f.user, in), errEmailNotSent.StatusCode, errEmailNotSent.Message)
	if got := f.bounceTokens(); len(got) != 0 {
		t.Fatalf("%v", got)
	}
	f.wantNothing(t)
}
