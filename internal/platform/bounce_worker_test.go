package platform

import (
	"bytes"
	"context"
	"errors"
	"log"
	"os"
	"strings"
	"testing"
	"time"

	"salescompel/internal/mail/bounce"
	"salescompel/internal/mail/pop3"
	"salescompel/internal/mail/pop3/pop3test"
)

// delivery is a report for the last message the sink got.
func (f bounceFixture) delivery(status string) string {
	f.t.Helper()
	sent := f.sink.Messages()
	last := sent[len(sent)-1]
	return "From: mailer-daemon@relay.example.com\nTo: <" + last.From + ">\nMIME-Version: 1.0\n" +
		"Content-Type: multipart/report; report-type=delivery-status; boundary=b\n\n--b\nContent-Type: message/delivery-status\n\n" +
		"Reporting-MTA: dns; relay.example.com\n\nFinal-Recipient: rfc822; " + last.To[0] + "\nAction: failed\nStatus: " + status +
		"\nDiagnostic-Code: smtp; 550 " + status + " no such user\n\n--b--\n"
}

func (f bounceFixture) poller(box *pop3test.Server) (*bounce.Poller, *Store) {
	f.t.Helper()
	s, err := OpenBounceWorker(f.t.Context(), os.Getenv("TEST_RECORDS_URL"))
	if err != nil {
		f.t.Fatal(err)
	}
	f.t.Cleanup(s.Close)
	mailbox, err := pop3.Parse(box.URL(), pop3test.Password)
	if err != nil {
		f.t.Fatal(err)
	}
	p := s.bouncePoller(f.base, mailbox)
	p.Now = func() time.Time { return f.at }
	return p, s
}

func TestPollAppliesAndDeletes(t *testing.T) {
	f, box := newBounceFixture(t), (&pop3test.Server{}).Start(t)
	contact := f.contact("pat@example.com")
	f.mailed(bounce.Hard, contact, "pat@example.com")
	box.Add(f.delivery("5.1.1"))
	box.Add("To: someone@example.com\n\nx\n")
	p, _ := f.poller(box)
	for range 2 {
		if err := p.Round(t.Context()); err != nil {
			t.Fatal(err)
		}
		f.person("Contact", contact, "550 5.1.1 no such user")
		f.bounced(1)
		if n := len(box.UIDs()); n != 1 {
			t.Fatalf("%d messages left", n)
		}
	}
}

// The log of a round with a report, foreign mail, a panic and a failure holds
// no address, token, password or text of a message.
func TestBounceLogsHoldNoSecrets(t *testing.T) {
	f, box := newBounceFixture(t), (&pop3test.Server{}).Start(t)
	contact := f.contact("pat@example.com")
	r := f.mailed(bounce.Hard, contact, "pat@example.com")
	box.Add(f.delivery("5.1.1"))
	box.Add("To: someone@example.com\nSubject: an offer\n\nx\n")
	var out bytes.Buffer
	log.SetOutput(&out)
	defer log.SetOutput(os.Stderr)
	p, s := f.poller(box)
	// Another report makes the code panic with its text.
	f.mailed(bounce.Hard, contact, "pat@example.com")
	box.Add(f.delivery("5.1.2"))
	begin := p.Begin
	p.Begin = func(ctx context.Context, now time.Time) (bounce.Apply, func(), bool, error) {
		apply, end, ok, err := begin(ctx, now)
		return func(ctx context.Context, r bounce.Report, now time.Time) (bool, error) {
			if strings.Contains(r.Reason, "5.1.2") {
				panic(r)
			}
			return apply(ctx, r, now)
		}, end, ok, err
	}
	// The report can't be stored in the first round.
	f.exec1("ALTER TABLE sc_flow.email_bounce_tokens ADD CONSTRAINT bounce_test CHECK (bounced_at IS NULL OR tenant_id<>'" + f.tenant + "')")
	drop := func() { f.exec1("ALTER TABLE sc_flow.email_bounce_tokens DROP CONSTRAINT IF EXISTS bounce_test") }
	defer drop()
	if err := p.Round(t.Context()); err != nil {
		t.Fatal(err)
	}
	f.person("Contact", contact, "")
	drop()
	if err := p.Round(t.Context()); err != nil {
		t.Fatal(err)
	}
	f.person("Contact", contact, "550 5.1.1 no such user")
	s.Close()
	p.Sleep = func(context.Context, time.Duration) error { return context.Canceled }
	if err := p.Run(t.Context()); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	text := out.String()
	for _, line := range []string{"database error 23514", "not to a return address", "panic of type bounce.Report", "bounce mailbox: error of type"} {
		if !strings.Contains(text, line) {
			t.Fatalf("the log misses %q", line)
		}
	}
	for _, secret := range []string{r.Token, r.OrgKey, "example.com", "no such user", "an offer", pop3test.Password, f.tenant} {
		if strings.Contains(text, secret) {
			t.Fatal("the log holds a value it must not")
		}
	}
}

// A server that dies after storing a report reads it again and marks nothing.
func TestPollCrashMarksOnce(t *testing.T) {
	f, box := newBounceFixture(t), (&pop3test.Server{DropQuit: true}).Start(t)
	contact := f.contact("pat@example.com")
	f.mailed(bounce.Hard, contact, "pat@example.com")
	box.Add(f.delivery("5.1.1"))
	p, _ := f.poller(box)
	if err := p.Round(t.Context()); err == nil {
		t.Fatal("no error")
	}
	f.person("Contact", contact, "550 5.1.1 no such user")
	if code, body := f.do("PATCH", "sobjects/Contact/"+contact, `{"EmailBouncedDate":null,"EmailBouncedReason":null}`, false); code != 204 {
		t.Fatal(code, body)
	}
	box.Do(func() { box.DropQuit = false })
	restarted, _ := f.poller(box)
	if err := restarted.Round(t.Context()); err != nil || len(box.UIDs()) != 0 {
		t.Fatal(err, box.UIDs())
	}
	f.person("Contact", contact, "")
}

// Old tokens that can't be deleted don't stop the reports.
func TestBouncePruneFails(t *testing.T) {
	f, box := newBounceFixture(t), (&pop3test.Server{}).Start(t)
	contact := f.contact("pat@example.com")
	f.mailed(bounce.Hard, contact, "pat@example.com")
	box.Add(f.delivery("5.1.1"))
	p, _ := f.poller(box)
	f.exec1("REVOKE DELETE ON sc_flow.email_bounce_tokens FROM salescompel_records")
	defer f.exec1("GRANT DELETE ON sc_flow.email_bounce_tokens TO salescompel_records")
	var out bytes.Buffer
	log.SetOutput(&out)
	defer log.SetOutput(os.Stderr)
	if err := p.Round(t.Context()); err != nil || !strings.Contains(out.String(), "old tokens stay: database error 42501") {
		t.Fatal(err, out.String())
	}
	f.person("Contact", contact, "550 5.1.1 no such user")
}

func TestBounceLockIsExclusive(t *testing.T) {
	f, box := newBounceFixture(t), (&pop3test.Server{}).Start(t)
	contact := f.contact("pat@example.com")
	f.mailed(bounce.Hard, contact, "pat@example.com")
	box.Add(f.delivery("5.1.1"))
	p, _ := f.poller(box)
	_, other := f.poller(box)
	unlock, ok, err := other.lockBounces(t.Context())
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	for i, left := range []int{1, 0} {
		if i == 1 {
			unlock()
		}
		if err := p.Round(t.Context()); err != nil {
			t.Fatal(err)
		}
		if n := len(box.UIDs()); n != left {
			t.Fatalf("%d messages left, want %d", n, left)
		}
	}
}

func TestBounceTokensExpire(t *testing.T) {
	f := newBounceFixture(t)
	contact := f.contact("pat@example.com")
	f.mailed(bounce.Hard, contact, "pat@example.com")
	f.mailed(bounce.Hard, contact, "pat@example.com")
	f.exec1("UPDATE sc_flow.email_bounce_tokens SET created_at=$2 WHERE tenant_id=$1", f.tenant, f.at.Add(-bounceTokenKeep))
	f.exec1(`UPDATE sc_flow.email_bounce_tokens SET created_at=created_at-interval '1 second' WHERE tenant_id=$1 AND
 token_hash=(SELECT min(token_hash::text)::bytea FROM sc_flow.email_bounce_tokens WHERE tenant_id=$1)`, f.tenant)
	p, _ := f.poller((&pop3test.Server{}).Start(t))
	if err := p.Round(t.Context()); err != nil {
		t.Fatal(err)
	}
	if n := len(f.bounceTokens()); n != 1 {
		t.Fatalf("%d tokens left", n)
	}
	// Once an hour.
	f.exec1("UPDATE sc_flow.email_bounce_tokens SET created_at=created_at-interval '1 day' WHERE tenant_id=$1", f.tenant)
	for _, want := range []int{1, 0} {
		if err := p.Round(t.Context()); err != nil {
			t.Fatal(err)
		}
		if n := len(f.bounceTokens()); n != want {
			t.Fatalf("%d tokens left, want %d", n, want)
		}
		f.at = f.at.Add(time.Hour)
		p.Now = func() time.Time { return f.at }
	}
}
