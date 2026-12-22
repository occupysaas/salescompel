package platform

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/mail/bounce"
	"salescompel/internal/metadata"
	"salescompel/internal/records"
	"salescompel/internal/validation"
)

// bounceFixture applies reports with the server's records login, so that
// row-level security is in force.
type bounceFixture struct {
	emailFixture
	base   bounce.Base
	reader *Store
	at     time.Time
}

func newBounceFixture(t *testing.T) bounceFixture {
	t.Helper()
	f, base := trackingFixture(t)
	s, err := OpenMailWorker(t.Context(), os.Getenv("TEST_RECORDS_URL"), 1, f.mailer)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return bounceFixture{f, base, s, time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)}
}

// mailed sends person a logged email and returns a report for it.
func (f bounceFixture) mailed(kind bounce.Kind, person, address string) bounce.Report {
	f.t.Helper()
	if e := f.send(f.user, emailInput{To: []string{address}, Subject: "Hello", Body: "x", RecipientID: person, Log: true}); e != nil {
		f.t.Fatal(e)
	}
	sent := f.sink.Messages()
	key, token, ok := f.base.Parse(sent[len(sent)-1].From)
	if !ok {
		f.t.Fatal("the message isn't tracked")
	}
	return bounce.Report{OrgKey: key, Token: token, Kind: kind, Recipient: address, Reason: "550 5.1.1 no such user"}
}

func (f bounceFixture) apply(r bounce.Report, want BounceResult) {
	f.t.Helper()
	if got, err := f.reader.ApplyBounce(f.t.Context(), f.reader.BounceKeys(), r, f.at); err != nil || got != want {
		f.t.Fatalf("result %d, %v, want %d", got, err, want)
	}
}

func (f bounceFixture) contact(email string) string {
	f.t.Helper()
	return f.saved("Contact", `{"LastName":"Pat","Email":"`+email+`","AccountId":"`+f.account+`"}`, allowSave)
}

// person checks the bounce fields, both null without a reason.
func (f bounceFixture) person(object, id, reason string) {
	f.t.Helper()
	row := f.row("SELECT EmailBouncedDate, EmailBouncedReason FROM " + object + " WHERE Id = '" + id + "'")
	want := map[string]any{"EmailBouncedDate": nil, "EmailBouncedReason": nil}
	if reason != "" {
		want = map[string]any{"EmailBouncedDate": "2026-12-21T10:00:00.000+0000", "EmailBouncedReason": reason}
	}
	wantValues(f.t, object, row, want)
}

// bounced checks how many logged messages have IsBounced.
func (f bounceFixture) bounced(want int) {
	f.t.Helper()
	var n int
	f.sqlScan(&n, "SELECT count(*)::int FROM public.email_messages WHERE tenant_id=$1 AND is_bounced", f.tenant)
	if n != want {
		f.t.Errorf("%d messages bounced, want %d", n, want)
	}
}

func TestBounceMarks(t *testing.T) {
	f := newBounceFixture(t)
	contact := f.contact("pat@example.com")
	lead := f.created("Lead", `{"LastName":"Lee","Company":"C","Email":"lee@example.com"}`)
	sender := sharingUser(t, f.writeFixture, "bounce-editor", "System Administrator")
	f.exec1("UPDATE public.contacts SET last_modified_by_id=$2 WHERE tenant_id=$1", f.tenant, sender)

	f.apply(f.mailed(bounce.Soft, contact, "pat@example.com"), BounceApplied)
	f.person("Contact", contact, "")
	f.bounced(1)
	f.apply(f.mailed(bounce.None, contact, "pat@example.com"), BounceNothing)
	f.bounced(1)
	f.apply(f.mailed(bounce.Hard, contact, "PAT@example.com"), BounceApplied)
	f.person("Contact", contact, "550 5.1.1 no such user")
	f.bounced(2)
	f.apply(f.mailed(bounce.Hard, lead, "lee@example.com"), BounceApplied)
	f.person("Lead", lead, "550 5.1.1 no such user")
	f.bounced(3)
	// The writes are the default owner's: the first active administrator.
	var owner string
	f.sqlScan(&owner, `SELECT u.id FROM sc_setup.users u JOIN sc_setup.profiles p ON p.tenant_id=u.tenant_id AND p.id=u.profile_id
 WHERE u.tenant_id=$1 AND u.is_active AND p.name='System Administrator' ORDER BY u.id LIMIT 1`, f.tenant)
	for _, q := range []string{"Contact WHERE Id = '" + contact + "'", "Lead WHERE Id = '" + lead + "'"} {
		wantValues(t, q, f.row("SELECT LastModifiedById FROM "+q), map[string]any{"LastModifiedById": owner})
	}
}

func TestBounceMarksOnlyItsPerson(t *testing.T) {
	f := newBounceFixture(t)
	one, two := f.contact("pat@example.com"), f.contact("pat@example.com")
	f.mailed(bounce.Hard, two, "pat@example.com")
	f.apply(f.mailed(bounce.Hard, one, "pat@example.com"), BounceApplied)
	f.person("Contact", one, "550 5.1.1 no such user")
	f.person("Contact", two, "")
	f.bounced(1)
}

func TestBounceTokenOtherTenant(t *testing.T) {
	f, other := newBounceFixture(t), newBounceFixture(t)
	contact, stranger := f.contact("pat@example.com"), other.contact("pat@example.com")
	mine, theirs := f.mailed(bounce.Hard, contact, "pat@example.com"), other.mailed(bounce.Hard, stranger, "pat@example.com")
	if mine.OrgKey == theirs.OrgKey {
		t.Fatal("two tenants have one key")
	}
	theirs.OrgKey, mine.OrgKey = mine.OrgKey, theirs.OrgKey
	for _, r := range []bounce.Report{mine, theirs} {
		f.apply(r, BounceUnknown)
	}
	for _, x := range []struct {
		f  bounceFixture
		id string
	}{{f, contact}, {other, stranger}} {
		x.f.person("Contact", x.id, "")
		x.f.bounced(0)
	}
}

func TestBounceUnknownToken(t *testing.T) {
	f := newBounceFixture(t)
	contact := f.contact("pat@example.com")
	r := f.mailed(bounce.Hard, contact, "pat@example.com")
	token, key := r, r
	token.Token, key.OrgKey = strings.Repeat("a", 26), "ffffffffffff"
	f.apply(token, BounceUnknown)
	f.apply(key, BounceUnknown)
	f.apply(bounce.Report{Kind: bounce.Hard}, BounceNothing)
	f.person("Contact", contact, "")
	f.bounced(0)
	f.apply(r, BounceApplied)
}

func TestBounceKeyMapRebuiltOnce(t *testing.T) {
	f := newBounceFixture(t)
	r := f.mailed(bounce.Hard, f.contact("pat@example.com"), "pat@example.com")
	keys := f.reader.BounceKeys()
	apply := func(r bounce.Report, want BounceResult) {
		t.Helper()
		if got, err := f.reader.ApplyBounce(t.Context(), keys, r, f.at); err != nil || got != want {
			t.Fatalf("result %d, %v, want %d", got, err, want)
		}
	}
	apply(r, BounceApplied)
	if keys.loads != 1 {
		t.Fatalf("%d loads for a known key", keys.loads)
	}
	// A tenant created after the map was built.
	later := newBounceFixture(t)
	apply(later.mailed(bounce.Hard, later.contact("pat@example.com"), "pat@example.com"), BounceApplied)
	for i := range 50 {
		apply(bounce.Report{OrgKey: fmt.Sprintf("fffffffff%03d", i), Token: r.Token, Kind: bounce.Hard}, BounceUnknown)
	}
	if keys.loads != 2 {
		t.Fatalf("%d loads", keys.loads)
	}
}

func TestBounceAddressChanged(t *testing.T) {
	f := newBounceFixture(t)
	contact := f.contact("pat@example.com")
	changed, blanked := f.mailed(bounce.Hard, contact, "pat@example.com"), f.mailed(bounce.Hard, contact, "pat@example.com")
	for i, x := range []struct {
		email string
		r     bounce.Report
	}{{`"new@example.com"`, changed}, {"null", blanked}} {
		if code, body := f.do("PATCH", "sobjects/Contact/"+contact, `{"Email":`+x.email+`}`, false); code != 204 {
			t.Fatal(code, body)
		}
		f.apply(x.r, BounceApplied)
		f.person("Contact", contact, "")
		f.bounced(i + 1)
	}
}

// The person's server forwarded the mail to an address that is dead, or the
// report names nobody: either is soft, the message is marked and the person
// is not (D80-10).
func TestBounceForwarded(t *testing.T) {
	f := newBounceFixture(t)
	contact := f.contact("pat@example.com")
	r := f.mailed(bounce.Hard, contact, "pat@example.com")
	r.Recipient = "old@example.org"
	f.apply(r, BounceApplied)
	f.person("Contact", contact, "")
	f.bounced(1)
	r = f.mailed(bounce.Hard, contact, "pat@example.com")
	r.Recipient = ""
	f.apply(r, BounceApplied)
	f.person("Contact", contact, "")
	f.bounced(2)
}

func TestBounceReplayAfterClear(t *testing.T) {
	f := newBounceFixture(t)
	contact := f.contact("pat@example.com")
	r := f.mailed(bounce.Hard, contact, "pat@example.com")
	f.apply(r, BounceApplied)
	if code, body := f.do("PATCH", "sobjects/Contact/"+contact, `{"EmailBouncedDate":null,"EmailBouncedReason":null}`, false); code != 204 {
		t.Fatal(code, body)
	}
	f.apply(r, BounceNothing)
	f.person("Contact", contact, "")
}

func TestBounceDeletedRecords(t *testing.T) {
	f := newBounceFixture(t)
	for _, tc := range []struct {
		name            string
		person, message bool // deleted
		want            BounceResult
	}{{"person", true, false, BounceApplied}, {"message", false, true, BounceApplied}, {"both", true, true, BounceNothing}} {
		t.Run(tc.name, func(t *testing.T) {
			f.exec1("DELETE FROM public.email_messages WHERE tenant_id=$1", f.tenant)
			contact := f.contact("pat@example.com")
			r := f.mailed(bounce.Hard, contact, "pat@example.com")
			remove := map[string]string{}
			if tc.person {
				remove["Contact"] = contact
			}
			if tc.message {
				remove["EmailMessage"] = f.row("SELECT Id FROM EmailMessage")["Id"].(string)
			}
			for object, id := range remove {
				if code, body := f.do("DELETE", "sobjects/"+object+"/"+id, "", false); code != 204 {
					t.Fatal(code, body)
				}
			}
			f.apply(r, tc.want)
			if !tc.person {
				f.person("Contact", contact, "550 5.1.1 no such user")
			}
			if !tc.message {
				f.bounced(1)
			}
			f.apply(r, BounceNothing)
		})
	}
}

// neverRule adds an active validation rule that refuses every save.
func neverRule(t *testing.T, f writeFixture, object string) {
	t.Helper()
	err := metadata.OwnerTx(t.Context(), f.s.pool, f.tenant, func(tx pgx.Tx) error {
		catalog, err := metadata.Load(t.Context(), tx, f.tenant)
		if err != nil {
			return err
		}
		problems, err := validation.Save(t.Context(), tx, &catalog, f.tenant, f.user, validation.Rule{Object: object, Name: "Never", Formula: "TRUE", Message: "Never", Active: true})
		if len(problems) > 0 {
			t.Error(problems)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

// Neither a validation rule nor a flow sees the mark, and both work for a user.
func TestBounceRunsNoAutomation(t *testing.T) {
	f := newBounceFixture(t)
	contact := f.contact("pat@example.com")
	r := f.mailed(bounce.Hard, contact, "pat@example.com")
	installAfterSaveFlow(t, f.readFixture, "Contact", `<recordCreates><name>Step</name><object>Task</object><inputAssignments><field>Subject</field><value><stringValue>From the flow</stringValue></value></inputAssignments></recordCreates>`)
	flowTasks := func() (n int) {
		f.sqlScan(&n, "SELECT count(*)::int FROM public.tasks WHERE tenant_id=$1 AND subject='From the flow'", f.tenant)
		return n
	}
	if code, body := f.do("PATCH", "sobjects/Contact/"+contact, `{"Title":"A"}`, false); code != 204 || flowTasks() != 1 {
		t.Fatal(code, body, flowTasks())
	}
	for _, object := range []string{"Contact", "EmailMessage"} {
		neverRule(t, f.writeFixture, object)
	}
	if code, body := f.do("PATCH", "sobjects/Contact/"+contact, `{"Title":"B"}`, false); code != 400 || !strings.Contains(fmt.Sprint(body), "Never") {
		t.Fatal(code, body)
	}
	f.apply(r, BounceApplied)
	f.person("Contact", contact, "550 5.1.1 no such user")
	f.bounced(1)
	if n := flowTasks(); n != 1 {
		t.Fatalf("the flow ran %d times", n)
	}
}

func TestSentEmailStaysReadOnly(t *testing.T) {
	f := newBounceFixture(t)
	f.apply(f.mailed(bounce.Hard, f.contact("pat@example.com"), "pat@example.com"), BounceApplied)
	id := f.row("SELECT Id FROM EmailMessage")["Id"].(string)
	code, body := f.do("PATCH", "sobjects/EmailMessage/"+id, `{"IsBounced":false}`, false)
	if code != 400 || !strings.Contains(fmt.Sprint(body), "INSUFFICIENT_ACCESS_OR_READONLY") {
		t.Fatal(code, body)
	}
	f.bounced(1)
}

func TestConvertKeepsOptOut(t *testing.T) {
	f := newWriteFixture(t)
	rep := sharingUser(t, f, "optout-rep", "Standard User")
	optedOut := func(object, id string) bool {
		return conversionRow(t, f, object, id)["HasOptedOutOfEmail"].(bool)
	}
	lead := func(out bool) string {
		id := conversionLead(t, f, rep)
		if err := updateAs(t, f, f.user, "Lead", id, map[string]any{"HasOptedOutOfEmail": out}); err != nil {
			t.Fatal(err)
		}
		return id
	}
	req := records.ConvertRequest{ConvertedStatus: "Qualified", DoNotCreateOpportunity: true}
	for _, out := range []bool{true, false} {
		req.LeadID = lead(out)
		got, err := convertAs(t, f, rep, req)
		if err != nil {
			t.Fatal(err)
		}
		if optedOut("Contact", got.ContactID) != out {
			t.Errorf("a lead with opt-out %v gave a contact with %v", out, !out)
		}
		// An existing contact keeps its own value.
		existing := mustCreate(t, f, rep, "Contact", map[string]any{"LastName": "Existing", "AccountId": got.AccountID, "HasOptedOutOfEmail": !out})
		into := req
		into.LeadID, into.AccountID, into.ContactID = lead(out), got.AccountID, existing
		if _, err := convertAs(t, f, rep, into); err != nil {
			t.Fatal(err)
		}
		if optedOut("Contact", existing) != !out {
			t.Errorf("a lead with opt-out %v changed an existing contact", out)
		}
	}
	// Neither a rule on Contact nor a missing right to edit Contacts loses it.
	conversionSQL(t, f, "UPDATE sc_setup.object_permissions SET permissions_edit=false,permissions_delete=false WHERE tenant_id=$1 AND sobject_type='Contact'")
	req.LeadID = lead(true)
	neverRule(t, f, "Contact")
	if _, err := createAs(t, f, f.user, "Contact", map[string]any{"LastName": "Refused"}); err == nil {
		t.Fatal("the rule refuses nothing")
	}
	got, err := convertAs(t, f, rep, req)
	if err != nil {
		t.Fatal(err)
	}
	if !optedOut("Contact", got.ContactID) {
		t.Error("lost without the right to edit contacts")
	}
}

// Deleting an Account locks it, then its emails, then records that only look
// up to it. A bounce of such an email waits for the Account before it locks
// anything of its own, so neither side is a deadlock victim.
func TestBounceWaitsForRelatedDelete(t *testing.T) {
	f := newBounceFixture(t)
	contact := f.contact("pat@example.com")
	r := f.mailed(bounce.Hard, contact, "pat@example.com")
	f.exec1("UPDATE public.email_messages SET related_to_id=$2 WHERE tenant_id=$1", f.tenant, f.account)
	tx, err := f.s.pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	if _, err = tx.Exec(t.Context(), "SELECT id FROM public.accounts WHERE tenant_id=$1 AND id=$2 FOR UPDATE", f.tenant, f.account); err != nil {
		t.Fatal(err)
	}
	var blocker int
	if err = tx.QueryRow(t.Context(), "SELECT pg_backend_pid()").Scan(&blocker); err != nil {
		t.Fatal(err)
	}
	type outcome struct {
		result BounceResult
		err    error
	}
	done := make(chan outcome, 1)
	go func() {
		result, err := f.reader.ApplyBounce(t.Context(), f.reader.BounceKeys(), r, f.at)
		done <- outcome{result, err}
	}()
	for deadline := time.Now().Add(time.Minute); ; time.Sleep(10 * time.Millisecond) {
		var waiting bool
		f.sqlScan(&waiting, "SELECT EXISTS(SELECT FROM pg_stat_activity WHERE $1::int=ANY(pg_blocking_pids(pid)))", blocker)
		if waiting {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the bounce doesn't wait for the account")
		}
	}
	for _, sql := range []string{
		"SELECT id FROM public.email_messages WHERE tenant_id=$1 FOR UPDATE NOWAIT", "SELECT id FROM public.contacts WHERE tenant_id=$1 FOR UPDATE NOWAIT",
	} {
		if _, err = tx.Exec(t.Context(), sql, f.tenant); err != nil {
			t.Fatal("the bounce holds a lock already: ", err)
		}
	}
	if err = tx.Rollback(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := <-done; got.err != nil || got.result != BounceApplied {
		t.Fatalf("result %d, %v", got.result, got.err)
	}
	f.person("Contact", contact, "550 5.1.1 no such user")
}
