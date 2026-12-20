package platform

import (
	"bytes"
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	netmail "net/mail"
	"strings"
	"testing"
	"unicode/utf8"
)

// sentParts decodes one sent message: its Subject, text part and HTML part.
func sentParts(t *testing.T, data []byte) (subject, text, htmlPart string) {
	t.Helper()
	msg, err := netmail.ReadMessage(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	if subject, err = new(mime.WordDecoder).DecodeHeader(msg.Header.Get("Subject")); err != nil {
		t.Fatal(err)
	}
	read := func(kind, encoding string, r io.Reader) {
		if strings.EqualFold(encoding, "quoted-printable") {
			r = quotedprintable.NewReader(r)
		}
		b, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		media, _, _ := mime.ParseMediaType(kind)
		switch media {
		case "text/plain":
			text = string(b)
		case "text/html":
			htmlPart = string(b)
		}
	}
	media, params, err := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(media, "multipart/") {
		read(media, msg.Header.Get("Content-Transfer-Encoding"), msg.Body)
		// SMTP ends the data with a line break; it isn't the body's.
		text = strings.TrimSuffix(text, "\n")
		return
	}
	mr := multipart.NewReader(msg.Body, params["boundary"])
	for {
		part, err := mr.NextPart()
		if err == io.EOF {
			return
		}
		if err != nil {
			t.Fatal(err)
		}
		read(part.Header.Get("Content-Type"), part.Header.Get("Content-Transfer-Encoding"), part)
	}
}

// onlySent is the one message the sink got.
func (f emailFixture) onlySent(t *testing.T) (to []string, subject, text, htmlPart string, raw []byte) {
	t.Helper()
	return f.sentNumber(t, 1)
}

// sentNumber checks that the sink got n messages and decodes the last.
func (f emailFixture) sentNumber(t *testing.T, n int) (to []string, subject, text, htmlPart string, raw []byte) {
	t.Helper()
	got := f.sink.Messages()
	if len(got) != n {
		t.Fatalf("sink got %d messages, want %d", len(got), n)
	}
	last := got[n-1]
	subject, text, htmlPart = sentParts(t, last.Data)
	return last.To, subject, text, htmlPart, last.Data
}

func templateInput(template, recipient string) emailInput {
	return emailInput{TemplateID: template, RecipientID: recipient}
}

func TestTemplateSendText(t *testing.T) {
	f := newEmailFixture(t)
	contact := f.created("Contact", `{"FirstName":"Pat","LastName":"Lee","Email":"pat@example.com"}`)
	tpl := insertTemplate(t, f.writeFixture, "text", "", true, "Hi {!Contact.FirstName}", "Dear {!Contact.FirstName} {!Contact.LastName}", "")
	in := templateInput(tpl, contact)
	in.Log = true
	if e := f.send(f.user, in); e != nil {
		t.Fatal(e)
	}
	to, subject, text, htmlPart, _ := f.onlySent(t)
	if strings.Join(to, ",") != "pat@example.com" || subject != "Hi Pat" || text != "Dear Pat Lee" || htmlPart != "" {
		t.Fatalf("sent to %v: %q %q %q", to, subject, text, htmlPart)
	}
	email := f.row("SELECT Subject, TextBody, HtmlBody, ToAddress FROM EmailMessage")
	wantValues(t, "EmailMessage", email, map[string]any{"Subject": "Hi Pat", "TextBody": "Dear Pat Lee", "HtmlBody": nil, "ToAddress": "pat@example.com"})
	task := f.row("SELECT Subject, Description FROM Task")
	if task["Subject"] != "Email: Hi Pat" || !strings.HasSuffix(task["Description"].(string), "\nSubject: Hi Pat\nBody:\nDear Pat Lee") {
		t.Fatalf("task %v", task)
	}
}

func TestTemplateSendHTML(t *testing.T) {
	f := newEmailFixture(t)
	contact := f.created("Contact", `{"FirstName":"Pat","LastName":"Lee","Email":"pat@example.com"}`)
	tpl := insertTemplate(t, f.writeFixture, "html", "", true, "Hi {!Contact.FirstName}", "", "<p>Dear {!Contact.FirstName}</p>")
	in := templateInput(tpl, contact)
	in.Log = true
	if e := f.send(f.user, in); e != nil {
		t.Fatal(e)
	}
	_, subject, text, htmlPart, _ := f.onlySent(t)
	if subject != "Hi Pat" || text != "Dear Pat" || htmlPart != "<p>Dear Pat</p>" {
		t.Fatalf("sent %q %q %q", subject, text, htmlPart)
	}
	email := f.row("SELECT Subject, TextBody, HtmlBody FROM EmailMessage")
	wantValues(t, "EmailMessage", email, map[string]any{"Subject": "Hi Pat", "TextBody": "Dear Pat", "HtmlBody": "<p>Dear Pat</p>"})
}

func TestTemplateTextPartUnescaped(t *testing.T) {
	f := newEmailFixture(t)
	contact := f.created("Contact", `{"LastName":"Tom & <Jerry>","Email":"pat@example.com"}`)
	for i, body := range []string{"", "Text {!Contact.LastName}"} {
		tpl := insertTemplate(t, f.writeFixture, "custom", "", true, "Hello", body, "<p>{!Contact.LastName}</p>")
		if e := f.send(f.user, templateInput(tpl, contact)); e != nil {
			t.Fatal(i, e)
		}
		_, _, text, htmlPart, _ := f.sentNumber(t, i+1)
		wantText := "Tom & <Jerry>"
		if body != "" {
			wantText = "Text Tom & <Jerry>"
		}
		if htmlPart != "<p>Tom &amp; &lt;Jerry&gt;</p>" || text != wantText {
			t.Errorf("body %q: text %q html %q", body, text, htmlPart)
		}
	}
}

func TestTemplateIgnoresSubjectBody(t *testing.T) {
	f := newEmailFixture(t)
	contact := f.created("Contact", `{"FirstName":"Pat","LastName":"Lee","Email":"pat@example.com"}`)
	tpl := insertTemplate(t, f.writeFixture, "text", "", true, "From the template", "Template body", "")
	in, refused := parseEmailInput(rawInput(t, `{"emailTemplateId":"`+tpl+`","recipientId":"`+contact+`","emailSubject":"Ignored","emailBody":"<b>Ignored</b>","sendRichBody":true}`))
	if refused != nil {
		t.Fatal(refused)
	}
	if e := f.send(f.user, in); e != nil {
		t.Fatal(e)
	}
	_, subject, text, htmlPart, _ := f.onlySent(t)
	if subject != "From the template" || text != "Template body" || htmlPart != "" {
		t.Fatalf("sent %q %q %q", subject, text, htmlPart)
	}
}

func TestTemplateNeedsRecipient(t *testing.T) {
	_, refused := parseEmailInput(rawInput(t, `{"emailTemplateId":"00X000000000001","emailAddresses":"a@example.com"}`))
	wantAction(t, refused, "REQUIRED_FIELD_MISSING", "Because you specified an Email Template ID, the Recipient ID parameter is required.")
}

func TestTemplateRecipientAddressed(t *testing.T) {
	f := newEmailFixture(t)
	b := sharingUser(t, f.writeFixture, "template-b", "Standard User")
	hideStandardField(t, f.writeFixture, "Contact.Email")
	pat := f.created("Contact", `{"LastName":"Lee","Email":"pat@example.com","OwnerId":"`+b+`"}`)
	blank := f.created("Contact", `{"LastName":"Blank"}`)
	tpl := insertTemplate(t, f.writeFixture, "text", "", true, "Hello", "Body", "")
	for _, c := range []struct{ user, recipient string }{{b, pat}, {f.user, blank}} {
		wantAction(t, f.send(c.user, templateInput(tpl, c.recipient)), "EMAIL_NOT_PROCESSED_DUE_TO_PRIOR_ERROR", "0 recipients")
		f.wantNothing(t)
	}
	in := templateInput(tpl, pat)
	in.To = []string{"PAT@example.com"}
	if e := f.send(f.user, in); e != nil {
		t.Fatal(e)
	}
	if to, _, _, _, _ := f.sentNumber(t, 1); strings.Join(to, ",") != "PAT@example.com" {
		t.Fatalf("listed again: %v", to)
	}
	if e := f.send(f.user, templateInput(tpl, pat)); e != nil {
		t.Fatal(e)
	}
	if to, _, _, _, _ := f.sentNumber(t, 2); strings.Join(to, ",") != "pat@example.com" {
		t.Fatalf("recipient only: %v", to)
	}
}

func TestTemplateSubjectCut(t *testing.T) {
	f := newEmailFixture(t)
	contact := f.created("Contact", `{"LastName":"`+strings.Repeat("x", 75)+`","Email":"pat@example.com"}`)
	tpl := insertTemplate(t, f.writeFixture, "text", "", true, strings.Repeat("{!Contact.LastName}", 4), "Body", "")
	in := templateInput(tpl, contact)
	in.Log = true
	if e := f.send(f.user, in); e != nil {
		t.Fatal(e)
	}
	if _, subject, _, _, _ := f.onlySent(t); subject != strings.Repeat("x", mergedSubjectMax) {
		t.Fatalf("sent subject of %d characters", len(subject))
	}
	if got := f.row("SELECT Subject FROM EmailMessage")["Subject"]; got != strings.Repeat("x", mergedSubjectMax) {
		t.Fatalf("logged subject %v", got)
	}
}

func TestTemplateNotFoundRefused(t *testing.T) {
	f := newEmailFixture(t)
	contact := f.created("Contact", `{"LastName":"Lee","Email":"pat@example.com"}`)
	missing := testID("00X")
	in := templateInput(missing, contact)
	in.Log = true
	wantAction(t, f.send(f.user, in), "INVALID_INPUT", "email template id not found: "+missing)
	f.wantNothing(t)
}

// TestTemplateCheckOrder pins D79-06's order: with no address input, the
// recipient's address and D52-03's count come before the template and the
// recipient are checked, so a missing recipient or a missing template with
// a blank-email recipient both fail as "0 recipients".
func TestTemplateCheckOrder(t *testing.T) {
	f := newEmailFixture(t)
	blank := f.created("Contact", `{"LastName":"Blank"}`)
	tpl := insertTemplate(t, f.writeFixture, "text", "", true, "Hello", "Body", "")
	for _, in := range []emailInput{templateInput(tpl, testID("003")), templateInput(testID("00X"), blank)} {
		in.Log = true
		wantAction(t, f.send(f.user, in), "EMAIL_NOT_PROCESSED_DUE_TO_PRIOR_ERROR", "0 recipients")
		f.wantNothing(t)
	}
}

func TestTemplateVisualforceRefused(t *testing.T) {
	f := newEmailFixture(t)
	contact := f.created("Contact", `{"LastName":"Lee","Email":"pat@example.com"}`)
	tpl := insertTemplate(t, f.writeFixture, "visualforce", "", true, "Hello", "", "<p>Hi</p>")
	wantAction(t, f.send(f.user, templateInput(tpl, contact)), "INVALID_INPUT", "Visualforce email templates aren't supported.")
	f.wantNothing(t)
}

func TestTemplateLightningRefused(t *testing.T) {
	f := newEmailFixture(t)
	contact := f.created("Contact", `{"LastName":"Lee","Email":"pat@example.com"}`)
	for _, ui := range []string{"SFX", "SFX_Sample"} {
		tpl := insertTemplate(t, f.writeFixture, "custom", ui, true, "Hello", "", "<p>Hi</p>")
		wantAction(t, f.send(f.user, templateInput(tpl, contact)), "INVALID_INPUT", "Lightning email templates aren't supported yet.")
		f.wantNothing(t)
	}
}

func TestTemplateSubjectNoHeaderInjection(t *testing.T) {
	f := newEmailFixture(t)
	contact := f.created("Contact", `{"LastName":"Lee","Email":"pat@example.com","Description":"x\r\nBcc: evil@example.com\nX-Evil: 1"}`)
	tpl := insertTemplate(t, f.writeFixture, "text", "", true, "Re {!Contact.Description}", "Body", "")
	if e := f.send(f.user, templateInput(tpl, contact)); e != nil {
		t.Fatal(e)
	}
	to, subject, _, _, raw := f.onlySent(t)
	msg, err := netmail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(to, ",") != "pat@example.com" || msg.Header.Get("Bcc") != "" || msg.Header.Get("X-Evil") != "" || subject != "Re x Bcc: evil@example.com X-Evil: 1" {
		t.Fatalf("to %v, subject %q, headers %v", to, subject, msg.Header)
	}
}

func TestTemplateSendRespectsSenderAccess(t *testing.T) {
	f := newEmailFixture(t)
	b := sharingUser(t, f.writeFixture, "template-sender", "Standard User")
	setOWD(t, f.writeFixture, "Contact", "None")
	hideStandardField(t, f.writeFixture, "Contact.Phone")
	own := f.created("Contact", `{"LastName":"Own","Phone":"555-0100","Email":"own@example.com","OwnerId":"`+b+`"}`)
	hidden := f.created("Contact", `{"LastName":"Hidden","Phone":"555-0199","Email":"hidden@example.com"}`)
	tpl := insertTemplate(t, f.writeFixture, "text", "", true, "Hello", "{!Contact.LastName} {!Contact.Phone, none}", "")
	in := templateInput(tpl, hidden)
	in.To = []string{"to@example.com"}
	wantAction(t, f.send(b, in), "INVALID_CROSS_REFERENCE_KEY", "invalid cross reference id")
	f.wantNothing(t)
	if e := f.send(b, templateInput(tpl, own)); e != nil {
		t.Fatal(e)
	}
	if _, _, text, _, _ := f.onlySent(t); text != "Own none" {
		t.Fatalf("text %q", text)
	}
}

func TestTemplateLogCutToFieldLengths(t *testing.T) {
	f := newEmailFixture(t)
	contact := f.created("Contact", `{"LastName":"Lee","Email":"pat@example.com"}`)
	long := strings.Repeat("é", 140000)
	tpl := insertTemplate(t, f.writeFixture, "html", "", true, "Long", "", "<p>"+long+"</p>")
	in := templateInput(tpl, contact)
	in.Log = true
	if e := f.send(f.user, in); e != nil {
		t.Fatal(e)
	}
	_, _, text, htmlPart, _ := f.onlySent(t)
	if text != long || htmlPart != "<p>"+long+"</p>" {
		t.Fatalf("sent message cut: text %d, html %d characters", utf8.RuneCountInString(text), utf8.RuneCountInString(htmlPart))
	}
	email := f.row("SELECT TextBody, HtmlBody FROM EmailMessage")
	for field, want := range map[string]string{"TextBody": long[:2*131072], "HtmlBody": ("<p>" + long)[:3+2*131069]} {
		if got, _ := email[field].(string); got != want {
			t.Errorf("EmailMessage.%s has %d characters, want %d", field, utf8.RuneCountInString(got), utf8.RuneCountInString(want))
		}
	}
	task := f.row("SELECT Description FROM Task")
	if got, _ := task["Description"].(string); utf8.RuneCountInString(got) != 32000 || !strings.HasPrefix(got, "To: pat@example.com\n") {
		t.Errorf("Task.Description has %d characters, want 32000 starting with the To line", utf8.RuneCountInString(got))
	}
}
