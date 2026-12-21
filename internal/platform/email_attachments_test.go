package platform

import (
	"bytes"
	"context"
	"encoding/base64"
	"io"
	"mime"
	"mime/multipart"
	netmail "net/mail"
	"slices"
	"strings"
	"testing"
	"time"

	"salescompel/internal/records"
)

// Plan 79 Task 11: emailSimple attachments (D79-11, D79-12, D79-13).

// sentFile is one attachment of a sent message, decoded.
type sentFile struct {
	name string
	data []byte
}

// sentFiles decodes the attachment parts of one sent message, in order.
func sentFiles(t *testing.T, raw []byte) []sentFile {
	t.Helper()
	msg, err := netmail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	media, params, err := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	if err != nil {
		t.Fatal(err)
	}
	if media != "multipart/mixed" {
		return nil
	}
	var out []sentFile
	mr := multipart.NewReader(msg.Body, params["boundary"])
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			return out
		}
		if err != nil {
			t.Fatal(err)
		}
		if part.FileName() == "" {
			continue
		}
		data, err := io.ReadAll(base64.NewDecoder(base64.StdEncoding, part))
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, sentFile{part.FileName(), data})
	}
}

// onlyFiles is the attachments of the one message the sink got.
func (f emailFixture) onlyFiles(t *testing.T) []sentFile {
	t.Helper()
	got := f.sink.Messages()
	if len(got) != 1 {
		t.Fatalf("sink got %d messages, want 1", len(got))
	}
	return sentFiles(t, got[0].Data)
}

func fileFields(title, pathOnClient string, data []byte) map[string]any {
	return map[string]any{"Title": title, "PathOnClient": pathOnClient, "VersionData": data}
}

// fileVersion creates a ContentVersion as user and returns it and its
// document.
func fileVersion(t *testing.T, f writeFixture, user string, fields map[string]any) (version, doc string) {
	t.Helper()
	version = mustCreate(t, f, user, "ContentVersion", fields)
	rows := queryAs(t, f, user, "SELECT ContentDocumentId FROM ContentVersion WHERE Id = '"+version+"'").Records
	if len(rows) != 1 {
		t.Fatalf("version %s: %v", version, rows)
	}
	doc, _ = rows[0]["ContentDocumentId"].(string)
	return version, doc
}

// docLinks counts all of doc's links, whoever may read them.
func (f emailFixture) docLinks(doc string) (n int) {
	f.t.Helper()
	f.sqlScan(&n, "SELECT count(*)::int FROM public.content_document_links WHERE tenant_id=$1 AND content_document_id=$2", f.tenant, doc)
	return n
}

// entityLinks counts the links whose LinkedEntityId is entity.
func (f emailFixture) entityLinks(entity string) (n int) {
	f.t.Helper()
	f.sqlScan(&n, "SELECT count(*)::int FROM public.content_document_links WHERE tenant_id=$1 AND linked_entity_id=$2", f.tenant, entity)
	return n
}

func TestEmailAttachmentsSent(t *testing.T) {
	f := newEmailFixture(t)
	setTestBlobStore(t, f.s)
	plan, _ := fileVersion(t, f.writeFixture, f.user, fileFields("Plan", "plan.txt", []byte("plan bytes")))
	logo, _ := fileVersion(t, f.writeFixture, f.user, fileFields("Logo.png", "logo.png", []byte{1, 2, 3}))
	in, refused := parseEmailInput(rawInput(t, `{"emailAddresses":"to@example.com","emailSubject":"Files","emailBody":"See attached",
		"attachmentIdCollection":["`+plan+`","`+logo+`"],"attachmentId":"`+plan+`"}`))
	if refused != nil {
		t.Fatal(refused)
	}
	if e := f.send(f.user, in); e != nil {
		t.Fatal(e)
	}
	files := f.onlyFiles(t)
	if len(files) != 2 || files[0].name != "Plan.txt" || string(files[0].data) != "plan bytes" ||
		files[1].name != "Logo.png" || !bytes.Equal(files[1].data, []byte{1, 2, 3}) {
		t.Fatalf("sent files %+v", files)
	}
}

func TestEmailAttachmentsLogged(t *testing.T) {
	f := newEmailFixture(t)
	setTestBlobStore(t, f.s)
	contact := f.created("Contact", `{"LastName":"Lee","Email":"pat@example.com"}`)
	plan, planDoc := fileVersion(t, f.writeFixture, f.user, fileFields("Plan", "plan.txt", []byte("plan bytes")))
	logo, logoDoc := fileVersion(t, f.writeFixture, f.user, fileFields("Logo.png", "logo.png", []byte{1, 2, 3}))
	in := basicEmail()
	in.Log, in.RecipientID, in.Attachments = true, contact, []string{plan, logo}
	if e := f.send(f.user, in); e != nil {
		t.Fatal(e)
	}
	email := f.row("SELECT Id, HasAttachment FROM EmailMessage")
	first, _ := email["Id"].(string)
	if email["HasAttachment"] != true {
		t.Errorf("HasAttachment %v", email["HasAttachment"])
	}
	for _, doc := range []string{planDoc, logoDoc} {
		var n int
		f.sqlScan(&n, "SELECT count(*)::int FROM public.content_document_links WHERE tenant_id=$1 AND content_document_id=$2 AND linked_entity_id=$3 AND share_type='V' AND visibility='AllUsers'", f.tenant, doc, first)
		if n != 1 {
			t.Errorf("document %s: %d links to the email, want 1", doc, n)
		}
	}
	if n := f.entityLinks(first); n != 2 {
		t.Errorf("email has %d links, want 2", n)
	}
	if desc, _ := f.row("SELECT Description FROM Task")["Description"].(string); !strings.Contains(desc, "\nAttachment: Plan, Logo.png\n") {
		t.Errorf("task description %q", desc)
	}
	// Two versions of one document: both sent, one link.
	second, _ := fileVersion(t, f.writeFixture, f.user, map[string]any{"Title": "Plan", "PathOnClient": "plan.txt", "VersionData": []byte("plan v2"), "ContentDocumentId": planDoc})
	in.Attachments = []string{plan, second}
	if e := f.send(f.user, in); e != nil {
		t.Fatal(e)
	}
	again, _ := f.row("SELECT Id FROM EmailMessage WHERE Id != '" + first + "'")["Id"].(string)
	if n := f.entityLinks(again); n != 1 {
		t.Errorf("two versions of one document: %d links, want 1", n)
	}
	if files := sentFiles(t, f.sink.Messages()[1].Data); len(files) != 2 || string(files[0].data) != "plan bytes" || string(files[1].data) != "plan v2" {
		t.Errorf("sent files %+v", files)
	}
}

// TestEmailAttachmentNotOwnedNotLinked (Review Focus 3, G79-11): B reads C's
// file through an Account; B's logged send carries and names it, and links
// nothing to the email.
func TestEmailAttachmentNotOwnedNotLinked(t *testing.T) {
	f := newEmailFixture(t)
	setTestBlobStore(t, f.s)
	setOWD(t, f.writeFixture, "Account", "Read")
	b := sharingUser(t, f.writeFixture, "attach-reader", "Standard User")
	c := sharingUser(t, f.writeFixture, "attach-owner", "Standard User")
	account := mustCreate(t, f.writeFixture, f.user, "Account", map[string]any{"Name": "Shared files"})
	fields := fileFields("Price list", "prices.csv", []byte("a,b"))
	fields["FirstPublishLocationId"] = account
	version, doc := fileVersion(t, f.writeFixture, c, fields)
	contact := mustCreate(t, f.writeFixture, b, "Contact", map[string]any{"LastName": "Lee", "Email": "pat@example.com"})
	before := f.docLinks(doc)
	in := basicEmail()
	in.Log, in.RecipientID, in.Attachments = true, contact, []string{version}
	if e := f.send(b, in); e != nil {
		t.Fatal(e)
	}
	if files := f.onlyFiles(t); len(files) != 1 || files[0].name != "Price list.csv" || string(files[0].data) != "a,b" {
		t.Fatalf("sent files %+v", files)
	}
	email := f.row("SELECT Id, HasAttachment FROM EmailMessage")
	if email["HasAttachment"] != true {
		t.Errorf("HasAttachment %v", email["HasAttachment"])
	}
	if desc, _ := f.row("SELECT Description FROM Task")["Description"].(string); !strings.Contains(desc, "\nAttachment: Price list\n") {
		t.Errorf("task description %q", desc)
	}
	if after := f.docLinks(doc); after != before {
		t.Errorf("document links %d, were %d", after, before)
	}
	if n := f.entityLinks(email["Id"].(string)); n != 0 {
		t.Errorf("email has %d links, want 0", n)
	}
}

// TestEmailAttachmentHiddenRefused (Review Focus 3): a file B can't read, a
// missing one, another tenant's and any ID that isn't a ContentVersion's
// fail alike; nothing is sent and the allowance is refunded.
func TestEmailAttachmentHiddenRefused(t *testing.T) {
	f := newEmailFixture(t)
	setTestBlobStore(t, f.s)
	b := sharingUser(t, f.writeFixture, "attach-hidden", "Standard User")
	mine, doc := fileVersion(t, f.writeFixture, f.user, fileFields("Private", "private.txt", []byte("private")))
	other := newWriteFixture(t)
	foreign, _ := fileVersion(t, other, other.user, fileFields("Foreign", "foreign.txt", []byte("foreign")))
	for name, id := range map[string]string{"hidden": mine, "missing": testID("068"), "other tenant": foreign} {
		in := basicEmail()
		in.Log, in.Attachments = true, []string{id}
		if got := f.send(b, in); got == nil || got.StatusCode != "INVALID_CROSS_REFERENCE_KEY" || got.Message != "invalid cross reference id" {
			t.Errorf("%s: %+v", name, got)
		}
		f.wantNothing(t)
	}
	for name, id := range map[string]string{"ContentDocument": doc, "Attachment": testID("00P"), "Document": testID("015")} {
		_, refused := parseEmailInput(rawInput(t, `{"emailAddresses":"to@example.com","emailSubject":"Hi","emailBody":"Body","attachmentId":"`+id+`"}`))
		if refused == nil || refused.StatusCode != "INVALID_CROSS_REFERENCE_KEY" || refused.Message != "invalid cross reference id" {
			t.Errorf("%s: %+v", name, refused)
		}
	}
	f.wantNothing(t)
	// The sender's own access decides: A, who reads the file, sends it.
	in := basicEmail()
	in.Attachments = []string{mine}
	if e := f.send(f.user, in); e != nil {
		t.Fatal(e)
	}
	if files := f.onlyFiles(t); len(files) != 1 || string(files[0].data) != "private" {
		t.Fatalf("sent files %+v", files)
	}
}

func TestEmailAttachmentLimits(t *testing.T) {
	ids := make([]string, 11)
	for i := range ids {
		ids[i] = `"` + testID("068") + `"`
	}
	input := func(list []string) string {
		return `{"emailAddresses":"to@example.com","emailSubject":"Hi","emailBody":"Body","attachmentIdCollection":[` + strings.Join(list, ",") + `]}`
	}
	_, refused := parseEmailInput(rawInput(t, input(ids)))
	wantAction(t, refused, "INVALID_INPUT", "You can attach at most 10 files.")
	in, refused := parseEmailInput(rawInput(t, input(append(slices.Clone(ids[:10]), ids[0]))))
	if refused != nil || len(in.Attachments) != 10 {
		t.Fatalf("ten distinct files: %+v, %d attached", refused, len(in.Attachments))
	}

	if emailAttachmentMaxBytes != 25*1024*1024 {
		t.Fatalf("limit %d", emailAttachmentMaxBytes)
	}
	f := newEmailFixture(t)
	setTestBlobStore(t, f.s)
	small, _ := fileVersion(t, f.writeFixture, f.user, fileFields("Small", "small.txt", []byte{1}))
	big, _ := fileVersion(t, f.writeFixture, f.user, fileFields("Big", "big.bin", make([]byte, emailAttachmentMaxBytes)))
	send := basicEmail()
	send.Log, send.Attachments = true, []string{small, big}
	wantAction(t, f.send(f.user, send), "INVALID_INPUT", "Email attachments can total at most 25 MB.")
	f.wantNothing(t)
}

func TestEmailAttachmentUnlogged(t *testing.T) {
	f := newEmailFixture(t)
	setTestBlobStore(t, f.s)
	plan, doc := fileVersion(t, f.writeFixture, f.user, fileFields("Plan", "plan.txt", []byte("plan bytes")))
	before := f.docLinks(doc)
	in := basicEmail()
	in.Attachments = []string{plan}
	if e := f.send(f.user, in); e != nil {
		t.Fatal(e)
	}
	if files := f.onlyFiles(t); len(files) != 1 || files[0].name != "Plan.txt" || string(files[0].data) != "plan bytes" {
		t.Fatalf("sent files %+v", files)
	}
	if m, _, _ := f.counts(); m != 0 {
		t.Errorf("logged %d messages", m)
	}
	if after := f.docLinks(doc); after != before {
		t.Errorf("document links %d, were %d", after, before)
	}
	var toEmails int
	f.sqlScan(&toEmails, "SELECT count(*)::int FROM public.content_document_links WHERE tenant_id=$1 AND linked_entity_id LIKE '02s%'", f.tenant)
	if toEmails != 0 {
		t.Errorf("%d links to emails", toEmails)
	}
	if u := f.emailUsed(time.Now()); u != 1 {
		t.Errorf("allowance used %d, want 1", u)
	}
}

// TestHasAttachmentNotWritable (D79-13): only a logged send sets
// HasAttachment; an API create or update that sends it is refused as any
// field that isn't createable or updateable.
func TestHasAttachmentNotWritable(t *testing.T) {
	f := newEmailFixture(t)
	if code, body := f.do("POST", "sobjects/EmailMessage", `{"Subject":"Draft","HasAttachment":true}`, false); code != 400 || errorCode(body) != "INVALID_FIELD_FOR_INSERT_UPDATE" {
		t.Fatalf("REST create: %d %v", code, body)
	}
	_, err := createAs(t, f.writeFixture, f.user, "EmailMessage", map[string]any{"Subject": "Draft", "HasAttachment": true})
	wantCode(t, "records create", err, "INVALID_FIELD_FOR_INSERT_UPDATE")
	if m, _, _ := f.counts(); m != 0 {
		t.Fatalf("stored %d messages", m)
	}
	draft := createEmail(t, f.writeFixture, map[string]any{"Subject": "Draft"})
	wantCode(t, "records update", updateAs(t, f.writeFixture, f.user, "EmailMessage", draft, map[string]any{"HasAttachment": true}), "INVALID_FIELD_FOR_INSERT_UPDATE")
	if got := f.row("SELECT HasAttachment FROM EmailMessage WHERE Id = '" + draft + "'")["HasAttachment"]; got != false {
		t.Errorf("HasAttachment %v", got)
	}
}

// TestSentAttachmentsMarkOnce (D79-13): the mark sets HasAttachment on the
// first EmailMessage created with it only, so one that automation creates
// inside the marked create (an after-save flow) never inherits it.
func TestSentAttachmentsMarkOnce(t *testing.T) {
	f := newEmailFixture(t)
	marked := records.WithSentAttachments(context.Background())
	var ids []string
	err := f.s.within(marked, Principal{Tenant: f.tenant, User: f.user}, func(s *Store, p Principal) error {
		for _, subject := range []string{"First", "Second"} {
			id, err := s.recordTx(p).Create(marked, "EmailMessage", map[string]any{"Subject": subject, "Status": "3"})
			if err != nil {
				return err
			}
			ids = append(ids, id)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for i, want := range []bool{true, false} {
		if got := f.row("SELECT HasAttachment FROM EmailMessage WHERE Id = '" + ids[i] + "'")["HasAttachment"]; got != want {
			t.Errorf("message %d: HasAttachment %v, want %v", i+1, got, want)
		}
	}
}

// TestEmailAttachmentChangedAfterRead: the send transaction checks the files
// again as the sender. A body swapped, or access taken away, after the bodies
// were read refuses the send like a hidden file: nothing sent or logged, the
// allowance refunded.
func TestEmailAttachmentChangedAfterRead(t *testing.T) {
	f := newEmailFixture(t)
	setTestBlobStore(t, f.s)
	setOWD(t, f.writeFixture, "Account", "Read")
	b := sharingUser(t, f.writeFixture, "attach-later", "Standard User")
	c := sharingUser(t, f.writeFixture, "attach-lender", "Standard User")
	plan, _ := fileVersion(t, f.writeFixture, f.user, fileFields("Plan", "plan.txt", []byte("plan bytes")))
	logo, _ := fileVersion(t, f.writeFixture, f.user, fileFields("Logo", "logo.png", []byte{1, 2, 3}))
	account := mustCreate(t, f.writeFixture, f.user, "Account", map[string]any{"Name": "Lent files"})
	fields := fileFields("Price list", "prices.csv", []byte("a,b"))
	fields["FirstPublishLocationId"] = account
	lent, _ := fileVersion(t, f.writeFixture, c, fields)
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := f.s.pool.Exec(context.Background(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { testHookAttachmentsRead = nil })
	for _, tc := range []struct {
		name, user, file string
		change           func()
	}{
		{"body swapped", f.user, plan, func() {
			exec("UPDATE public.content_versions SET blob_sha256=(SELECT blob_sha256 FROM public.content_versions WHERE tenant_id=$1 AND id=$3) WHERE tenant_id=$1 AND id=$2", f.tenant, plan, logo)
		}},
		{"access taken away", b, lent, func() {
			exec("DELETE FROM public.content_document_links WHERE tenant_id=$1 AND linked_entity_id=$2", f.tenant, account)
		}},
	} {
		// The first read must pass, so that the refusal comes from the
		// send transaction's check.
		ran := 0
		testHookAttachmentsRead = func() { ran++; tc.change() }
		in := basicEmail()
		in.Log, in.Attachments = true, []string{tc.file}
		if got := f.send(tc.user, in); got == nil || got.StatusCode != "INVALID_CROSS_REFERENCE_KEY" || got.Message != "invalid cross reference id" {
			t.Errorf("%s: %+v", tc.name, got)
		}
		if ran != 1 {
			t.Errorf("%s: hook ran %d times, want 1", tc.name, ran)
		}
		f.wantNothing(t)
	}
}
