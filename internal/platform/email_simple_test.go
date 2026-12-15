package platform

import (
	"context"
	"regexp"
	"strings"
	"testing"
	"time"

	"salescompel/internal/mail"
	"salescompel/internal/mail/mailtest"
)

// emailFixture is a write fixture whose handler sends to an SMTP sink.
type emailFixture struct {
	writeFixture
	sink   *mailtest.Sink
	mailer mail.Sender
}

func withSink(t *testing.T, f writeFixture, opts ...mailtest.Option) emailFixture {
	t.Helper()
	sink := mailtest.Start(t, opts...)
	m, err := mail.NewSMTP(sink.URL(), "", "")
	if err != nil {
		t.Fatal(err)
	}
	f.h = NewHandlerWithOptions(f.s, "", Options{Mailer: m})
	return emailFixture{f, sink, m}
}

func newEmailFixture(t *testing.T, opts ...mailtest.Option) emailFixture {
	t.Helper()
	return withSink(t, newWriteFixture(t), opts...)
}

func (f emailFixture) send(user string, in emailInput) *actionError {
	return f.s.SendEmail(context.Background(), Principal{Tenant: f.tenant, User: user}, f.mailer, in, time.Now())
}

// counts is the tenant's stored EmailMessage, relation and Task rows.
func (f emailFixture) counts() (messages, relations, tasks int) {
	f.t.Helper()
	f.sqlScan(&messages, "SELECT count(*)::int FROM public.email_messages WHERE tenant_id=$1", f.tenant)
	f.sqlScan(&relations, "SELECT count(*)::int FROM public.email_message_relations WHERE tenant_id=$1", f.tenant)
	f.sqlScan(&tasks, "SELECT count(*)::int FROM public.tasks WHERE tenant_id=$1", f.tenant)
	return
}

// wantNothing checks a refused input sent nothing, logged nothing and left
// the allowance unused.
func (f emailFixture) wantNothing(t *testing.T) {
	t.Helper()
	if m, r, k := f.counts(); m+r+k != 0 {
		t.Errorf("stored %d messages, %d relations, %d tasks", m, r, k)
	}
	if n := len(f.sink.Messages()); n != 0 {
		t.Errorf("sink got %d messages", n)
	}
	if u := f.emailUsed(time.Now()); u != 0 {
		t.Errorf("allowance used %d", u)
	}
}

func wantAction(t *testing.T, got *actionError, code, message string) {
	t.Helper()
	if got == nil || got.StatusCode != code || got.Message != message {
		t.Fatalf("got %+v, want %s %q", got, code, message)
	}
}

func basicEmail() emailInput {
	return emailInput{To: []string{"to@example.com"}, Subject: "Hello", Body: "Body text"}
}

// one returns the single row q finds as the fixture's admin.
func (f emailFixture) row(q string) map[string]any {
	f.t.Helper()
	res := queryAs(f.t, f.writeFixture, f.user, q)
	if len(res.Records) != 1 {
		f.t.Fatalf("%s: %d rows", q, len(res.Records))
	}
	return res.Records[0]
}

func wantValues(t *testing.T, what string, row map[string]any, want map[string]any) {
	t.Helper()
	for k, v := range want {
		if row[k] != v {
			t.Errorf("%s.%s = %#v, want %#v", what, k, row[k], v)
		}
	}
}

func TestEmailSimpleLoggedContactAccount(t *testing.T) {
	f := newEmailFixture(t)
	// +14:00: the send date in the user's zone differs from UTC's.
	if code, body := f.do("PATCH", "sobjects/User/"+f.user, `{"TimeZoneSidKey":"Pacific/Kiritimati"}`, false); code != 204 {
		t.Fatal(code, body)
	}
	contact := f.created("Contact", `{"LastName":"Pat","Email":"pat@example.com","AccountId":"`+f.account+`"}`)
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	in := emailInput{To: []string{"other@example.com", "pat@example.com"}, Cc: []string{"cc@example.com"}, Bcc: []string{"bcc@example.com"},
		Subject: "Quarterly plan", Body: "Hello Pat,\nsee you.", Log: true, RecipientID: contact, RelatedID: f.account}
	if e := f.s.SendEmail(context.Background(), Principal{Tenant: f.tenant, User: f.user}, f.mailer, in, now); e != nil {
		t.Fatal(e)
	}
	user := f.row("SELECT Name, Email FROM User WHERE Id = '" + f.user + "'")
	name, address := user["Name"].(string), user["Email"].(string)
	got := f.sink.Messages()
	if len(got) != 1 || got[0].From != address || strings.Join(got[0].To, ",") != "other@example.com,pat@example.com,cc@example.com,bcc@example.com" ||
		!strings.Contains(string(got[0].Data), "Subject: Quarterly plan") {
		t.Fatalf("sink: %+v", got)
	}
	email := f.row(`SELECT Id, Status, Incoming, Subject, Name, TextBody, HtmlBody, FromName, FromAddress, ValidatedFromAddress, ToAddress,
		CcAddress, BccAddress, MessageDate, RelatedToId, ActivityId, MessageIdentifier, ThreadIdentifier, IsTracked, IsBounced,
		IsExternallyVisible, HasAttachment FROM EmailMessage`)
	wantValues(t, "EmailMessage", email, map[string]any{"Status": "3", "Incoming": false, "Subject": "Quarterly plan", "Name": "Quarterly plan",
		"TextBody": "Hello Pat,\nsee you.", "HtmlBody": nil, "FromName": name, "FromAddress": address, "ValidatedFromAddress": address,
		"ToAddress": "other@example.com; pat@example.com", "CcAddress": "cc@example.com", "BccAddress": "bcc@example.com",
		"MessageDate": "2026-12-14T12:00:00.000+0000", "RelatedToId": f.account, "IsTracked": false, "IsBounced": false,
		"IsExternallyVisible": false, "HasAttachment": false})
	if id, _ := email["MessageIdentifier"].(string); !regexp.MustCompile(`^<[0-9a-f]{32}@salescompel>$`).MatchString(id) || email["ThreadIdentifier"] != id {
		t.Errorf("identifiers %v %v", email["MessageIdentifier"], email["ThreadIdentifier"])
	}
	task := f.row("SELECT Id, Subject, Status, TaskSubtype, Priority, WhoId, WhatId, AccountId, ActivityDate, CompletedDateTime, OwnerId, Description FROM Task")
	wantValues(t, "Task", task, map[string]any{"Id": email["ActivityId"], "Subject": "Email: Quarterly plan", "Status": "Completed", "TaskSubtype": "Email",
		"Priority": "Normal", "WhoId": contact, "WhatId": f.account, "AccountId": f.account, "ActivityDate": "2026-12-15", "OwnerId": f.user,
		"Description": "To: other@example.com; pat@example.com\nCC: cc@example.com\nBCC: bcc@example.com\nAttachment: --none--\n\nSubject: Quarterly plan\nBody:\nHello Pat,\nsee you."})
	if task["CompletedDateTime"] == nil {
		t.Error("CompletedDateTime not set")
	}
	res := queryAs(t, f.writeFixture, f.user, "SELECT RelationType, RelationAddress, RelationId, RelationObjectType FROM EmailMessageRelation WHERE EmailMessageId = '"+email["Id"].(string)+"'")
	var rows []string
	for _, r := range res.Records {
		rows = append(rows, strings.Join([]string{str(r["RelationType"]), str(r["RelationAddress"]), str(r["RelationId"]), str(r["RelationObjectType"])}, "|"))
	}
	want := []string{"FromAddress|" + address + "||", "ToAddress|other@example.com||", "ToAddress|pat@example.com|" + contact + "|Contact",
		"CcAddress|cc@example.com||", "BccAddress|bcc@example.com||"}
	if !sameSet(rows, want) {
		t.Errorf("relations %q, want %q", rows, want)
	}
	if u := f.emailUsed(now); u != 4 {
		t.Errorf("allowance used %d, want 4", u)
	}
}

func str(v any) string { s, _ := v.(string); return s }

func sameSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	seen := map[string]int{}
	for _, s := range a {
		seen[s]++
	}
	for _, s := range b {
		if seen[s]--; seen[s] < 0 {
			return false
		}
	}
	return true
}

func TestEmailSimpleNotLoggedLeavesNothing(t *testing.T) {
	f := newEmailFixture(t)
	contact := f.created("Contact", `{"LastName":"Pat","Email":"pat@example.com"}`)
	in := basicEmail()
	in.RecipientID, in.RelatedID = contact, f.account
	if e := f.send(f.user, in); e != nil {
		t.Fatal(e)
	}
	if m, r, k := f.counts(); m+r+k != 0 {
		t.Fatalf("stored %d %d %d", m, r, k)
	}
	if len(f.sink.Messages()) != 1 {
		t.Fatal("not delivered")
	}
}

func TestEmailSimpleLogNoTargets(t *testing.T) {
	f := newEmailFixture(t)
	in := basicEmail()
	in.Log = true
	if e := f.send(f.user, in); e != nil {
		t.Fatal(e)
	}
	email := f.row("SELECT ActivityId, RelatedToId, Status FROM EmailMessage")
	wantValues(t, "EmailMessage", email, map[string]any{"ActivityId": nil, "RelatedToId": nil, "Status": "3"})
	if _, r, k := f.counts(); k != 0 || r != 2 {
		t.Fatalf("tasks %d relations %d", k, r)
	}
}

func TestEmailSimpleLeadWithRelatedRefused(t *testing.T) {
	f := newEmailFixture(t)
	lead := f.created("Lead", `{"LastName":"Lee","Company":"Acme","Email":"lee@example.com"}`)
	in := basicEmail()
	in.Log, in.RecipientID, in.RelatedID = true, lead, f.account
	wantAction(t, f.send(f.user, in), "UNKNOWN_EXCEPTION", "WhatId is not available with saveAsActivity for sending emails to Leads.")
	f.wantNothing(t)
}

func TestEmailSimpleContactAsRelatedRefused(t *testing.T) {
	f := newEmailFixture(t)
	contact := f.created("Contact", `{"LastName":"Pat"}`)
	in := basicEmail()
	in.Log, in.RelatedID = true, contact
	wantAction(t, f.send(f.user, in), "UNKNOWN_EXCEPTION", "SaveAsActivity is not allowed with whatId that is not supported as a task whatId.")
	f.wantNothing(t)
}

func TestEmailSimpleMissingRelated(t *testing.T) {
	f := newEmailFixture(t)
	for _, id := range []string{testID("001"), "not-an-id", testID("zzz")} {
		in := basicEmail()
		in.Log, in.RelatedID = true, id
		wantAction(t, f.send(f.user, in), "INVALID_CROSS_REFERENCE_KEY", "invalid cross reference id")
	}
	f.wantNothing(t)
}

func TestEmailSimpleRichBody(t *testing.T) {
	f := newEmailFixture(t)
	in := basicEmail()
	in.Body, in.Rich, in.Log, in.RelatedID = "<p>Hi &amp; <b>bye</b></p>", true, true, f.account
	if e := f.send(f.user, in); e != nil {
		t.Fatal(e)
	}
	email := f.row("SELECT HtmlBody, TextBody FROM EmailMessage")
	wantValues(t, "EmailMessage", email, map[string]any{"HtmlBody": "<html><p>Hi &amp; <b>bye</b></p></html>", "TextBody": "Hi & bye"})
	task := f.row("SELECT Description FROM Task")
	if d, _ := task["Description"].(string); !strings.HasSuffix(d, "\nBody:\nHi & bye") {
		t.Errorf("description %q", d)
	}
	if got := f.sink.Messages(); len(got) != 1 || !strings.Contains(string(got[0].Data), "multipart/alternative") {
		t.Fatalf("sink: %+v", got)
	}
}

func TestEmailSimpleCcBccRelations(t *testing.T) {
	f := newEmailFixture(t)
	in := emailInput{To: []string{"to@example.com"}, Cc: []string{"c1@example.com", "c2@example.com"}, Bcc: []string{"b1@example.com", "b2@example.com"},
		Subject: "Copies", Body: "x", Log: true}
	if e := f.send(f.user, in); e != nil {
		t.Fatal(e)
	}
	res := queryAs(t, f.writeFixture, f.user, "SELECT RelationType, RelationAddress, RelationId FROM EmailMessageRelation")
	var rows []string
	for _, r := range res.Records {
		if r["RelationId"] != nil {
			t.Errorf("relation id %v", r["RelationId"])
		}
		if r["RelationType"] != "FromAddress" {
			rows = append(rows, str(r["RelationType"])+"|"+str(r["RelationAddress"]))
		}
	}
	if !sameSet(rows, []string{"ToAddress|to@example.com", "CcAddress|c1@example.com", "CcAddress|c2@example.com", "BccAddress|b1@example.com", "BccAddress|b2@example.com"}) || len(res.Records) != 6 {
		t.Fatalf("relations %q (%d rows)", rows, len(res.Records))
	}
	got := f.sink.Messages()
	if len(got) != 1 || len(got[0].To) != 5 || strings.Contains(string(got[0].Data), "b1@example.com") {
		t.Fatalf("sink: %+v", got)
	}
}

func TestEmailSimpleDisabled(t *testing.T) {
	f := newEmailFixture(t)
	for _, sender := range []mail.Sender{mail.Disabled{}, nil} {
		e := f.s.SendEmail(context.Background(), Principal{Tenant: f.tenant, User: f.user}, sender, basicEmail(), time.Now())
		wantAction(t, e, "UNKNOWN_EXCEPTION", "Email sending is not turned on for this SalesCompel deployment.")
	}
	f.wantNothing(t)
}

func TestEmailSimpleNeedsPermission(t *testing.T) {
	f := newEmailFixture(t)
	reader := sharingUser(t, f.writeFixture, "reader", "Read Only")
	wantAction(t, f.send(reader, basicEmail()), "INSUFFICIENT_ACCESS", "You don't have permission to send email.")
	f.wantNothing(t)
}

func TestEmailSimpleSendFailureLeavesNothing(t *testing.T) {
	f := newEmailFixture(t, mailtest.RejectAll(550))
	in := basicEmail()
	in.Log, in.RelatedID = true, f.account
	wantAction(t, f.send(f.user, in), "UNKNOWN_EXCEPTION", "The email could not be sent.")
	f.wantNothing(t)
}

func TestEmailSimpleHeaderInjectionRefused(t *testing.T) {
	f := newEmailFixture(t)
	for _, raw := range []string{
		`{"emailAddresses":"a@example.com","emailSubject":"Hi\r\nBcc: evil@example.com","emailBody":"x","logEmailOnSend":true}`,
		`{"emailAddresses":"a@example.com\nBcc: evil@example.com","emailSubject":"Hi","emailBody":"x","logEmailOnSend":true}`,
	} {
		if _, e := parseEmailInput(rawInput(t, raw)); e == nil {
			t.Fatalf("%s accepted", raw)
		}
	}
	// Past the parser, the send path still refuses before writing.
	in := basicEmail()
	in.Subject, in.Log = "Hi\r\nBcc: evil@example.com", true
	wantAction(t, f.send(f.user, in), "UNKNOWN_EXCEPTION", "The email could not be sent.")
	f.wantNothing(t)
}

// Review Focus 3: logging against a record the sender can't read is refused
// as a Task create on it is, and nothing is sent.
func TestEmailSimpleUnreadableTargetRefused(t *testing.T) {
	a := newActivityAccessFixture(t)
	f := withSink(t, a.writeFixture)
	setOWD(t, f.writeFixture, "Contact", "None")
	hidden := mustCreate(t, f.writeFixture, a.owner, "Contact", map[string]any{"LastName": "Hidden", "Email": "hidden@example.com"})
	in := basicEmail()
	in.Log, in.RelatedID = true, a.parent
	wantAction(t, f.send(a.peer, in), "INVALID_CROSS_REFERENCE_KEY", "invalid cross reference id")
	in.RelatedID, in.RecipientID = "", hidden
	wantAction(t, f.send(a.peer, in), "INVALID_CROSS_REFERENCE_KEY", "Relationship is unavailable or still referenced")
	f.wantNothing(t)
	// With read access the same input logs and sends.
	a.share(t, "Read")
	in.RelatedID, in.RecipientID = a.parent, ""
	if e := f.send(a.peer, in); e != nil {
		t.Fatal(e)
	}
	if len(f.sink.Messages()) != 1 {
		t.Fatal("not delivered after share")
	}
}

// Review Focus 4: another tenant's IDs answer as missing ones.
func TestEmailSimpleOtherTenantID(t *testing.T) {
	a := newEmailFixture(t)
	b := newEmailFixture(t)
	contact := a.created("Contact", `{"LastName":"Pat","Email":"pat@example.com"}`)
	in := basicEmail()
	in.Log, in.RelatedID = true, a.account
	wantAction(t, b.send(b.user, in), "INVALID_CROSS_REFERENCE_KEY", "invalid cross reference id")
	in.RelatedID, in.RecipientID = "", contact
	wantAction(t, b.send(b.user, in), "INVALID_CROSS_REFERENCE_KEY", "Relationship is unavailable or still referenced")
	b.wantNothing(t)
	if m, r, k := a.counts(); m+r+k != 0 {
		t.Fatalf("tenant A gained %d %d %d", m, r, k)
	}
}
