package platform

import (
	"os"
	"strings"
	"testing"
	"time"

	"salescompel/internal/mail"
	"salescompel/internal/records"
)

const levelMessage = "This organization's email access level doesn't allow this email."

// level sets the tenant's email access level.
func (f emailFixture) level(level string) {
	f.t.Helper()
	tag, err := f.s.pool.Exec(f.t.Context(), "UPDATE sc_flow.email_settings SET access_level=$2 WHERE tenant_id=$1", f.tenant, level)
	if err != nil || tag.RowsAffected() != 1 {
		f.t.Fatal(tag, err)
	}
}

func TestEmailSimpleBlocked(t *testing.T) {
	f := newEmailFixture(t)
	for _, level := range []string{"none", "system"} {
		t.Run(level, func(t *testing.T) {
			f.level(level)
			in := basicEmail()
			in.Log, in.RelatedID = true, f.account
			wantAction(t, f.send(f.user, in), "NO_MASS_MAIL_PERMISSION", levelMessage)
			f.wantNothing(t)
			code, out := postEmail(t, f, `{"inputs":[{"emailAddresses":"to@example.com","emailSubject":"Hello","emailBody":"x"},{"emailAddresses":"bad","emailSubject":"Hello","emailBody":"x"}]}`)
			if code != 400 || len(out) != 2 {
				t.Fatal(code, out)
			}
			for i, want := range []string{"NO_MASS_MAIL_PERMISSION", "EMAIL_NOT_PROCESSED_DUE_TO_PRIOR_ERROR"} {
				errs, _ := out[i]["errors"].([]any)
				if len(errs) != 1 {
					t.Fatalf("input %d: %v", i, out[i])
				}
				if got := errs[0].(map[string]any)["statusCode"]; got != want {
					t.Errorf("input %d: %v, want %s", i, got, want)
				}
			}
			f.wantNothing(t)
		})
	}
	f.level("all")
	if e := f.send(f.user, basicEmail()); e != nil || len(f.sink.Messages()) != 1 {
		t.Fatal(e, len(f.sink.Messages()))
	}
}

// The level comes before the user's permission, and email being off before both.
func TestEmailSimpleBlockedOrder(t *testing.T) {
	f := newEmailFixture(t)
	reader := sharingUser(t, f.writeFixture, "reader", "Read Only")
	f.level("none")
	wantAction(t, f.send(reader, basicEmail()), "NO_MASS_MAIL_PERMISSION", levelMessage)
	f.mailer = mail.Disabled{}
	wantAction(t, f.send(f.user, basicEmail()), errEmailOff.StatusCode, errEmailOff.Message)
}

// A level lowered after the first check stops the send, rolls the log back
// and refunds the allowance.
func TestEmailSimpleBlockedBeforeSend(t *testing.T) {
	f := newEmailFixture(t)
	file, _ := fileVersion(t, f.writeFixture, f.user, map[string]any{"Title": "Plan", "PathOnClient": "plan.txt", "VersionData": []byte("plan")})
	testHookAttachmentsRead = func() { f.level("system") }
	t.Cleanup(func() { testHookAttachmentsRead = nil })
	in := basicEmail()
	in.Log, in.RelatedID, in.Attachments = true, f.account, []string{file}
	wantAction(t, f.send(f.user, in), "NO_MASS_MAIL_PERMISSION", levelMessage)
	f.wantNothing(t)
}

func TestFlowEmailBlocked(t *testing.T) {
	f := queueFixture(t)
	installAfterSaveFlow(t, f.readFixture, "Opportunity", mailStep("a@example.com", mailParam("relatedRecordId", "stringValue", f.account)+mailParam("logEmailOnSend", "booleanValue", "true"), ""))
	for _, level := range []string{"none", "system"} {
		f.level(level)
		code, body := f.do("POST", "sobjects/Opportunity", f.oppBody("blocked "+level), false)
		if code != 400 {
			t.Fatal(level, code, body)
		}
		f.queued(0)
		f.wantNothing(t)
	}
	// The flow sees the documented code.
	err := f.s.within(t.Context(), Principal{Tenant: f.tenant, User: f.user}, func(s *Store, p Principal) error {
		ctx, a := s.recordTx(p).Automation(t.Context())
		return a.QueueEmail(ctx, records.ModeUser, records.FlowEmail{Inputs: rawInput(t, `{"emailAddresses":"a@example.com","emailSubject":"Hello","emailBody":"Body"}`)}, time.Now())
	})
	api, ok := err.(*APIError)
	if !ok || api.Code != "NO_MASS_MAIL_PERMISSION" || api.Message != levelMessage {
		t.Fatalf("%#v", err)
	}
	f.queued(0)
}

// deliverAll runs the mail worker until nothing is due.
func (f errorMailFixture) deliverAll(m mail.Sender) {
	f.t.Helper()
	ws, err := OpenMailWorker(f.t.Context(), os.Getenv("TEST_RECORDS_URL"), 1, m)
	if err != nil {
		f.t.Fatal(err)
	}
	defer ws.Close()
	w := ws.mailWorker(0)
	w.TenantScope = f.tenant
	for {
		did, err := w.RunOnce(f.t.Context())
		if err != nil {
			f.t.Fatal(err)
		}
		if !did {
			return
		}
	}
}

func TestFlowErrorEmailLevels(t *testing.T) {
	f := newErrorMailFixture(t)
	f.level("none")
	f.flush(f.failure(time.Now()))
	if s := f.statuses(); s["off"] != 1 || len(s) != 1 || len(f.errorMails()) != 0 {
		t.Fatal(s, f.errorMails())
	}
	f.level("system")
	f.flush(f.failure(time.Now()))
	if s := f.statuses(); s["queued"] != 1 || len(f.errorMails()) != 1 {
		t.Fatal(s, f.errorMails())
	}
	f.deliverAll(f.mailer)
	if got := f.sink.Messages(); len(got) != 1 || !strings.Contains(string(got[0].Data), "Error in flow X") {
		t.Fatalf("sink got %+v", got)
	}
}

// The gate must not hide the configured envelope sender from the run log.
func TestFlowErrorEmailSender(t *testing.T) {
	for envelope, want := range map[string]string{"relay@example.com": "relay@example.com", "": "admin@example.com"} {
		t.Run("envelope "+envelope, func(t *testing.T) {
			f := newErrorMailFixture(t)
			f.envelope(envelope)
			f.flush(f.failure(time.Now()))
			if got := f.errorMails(); len(got) != 1 || got[0].FromAddress != want {
				t.Fatalf("queued %+v", got)
			}
			f.deliverAll(f.s.mailer)
			got := f.sink.Messages()
			if len(got) != 1 || got[0].From != want || !strings.Contains(string(got[0].Data), "<"+want+">") {
				t.Fatalf("sink got %+v", got)
			}
		})
	}
}
