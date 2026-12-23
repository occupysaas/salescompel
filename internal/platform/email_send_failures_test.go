package platform

import (
	"bytes"
	"context"
	"errors"
	"log"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"salescompel/internal/mail"
	"salescompel/internal/mail/mailtest"
)

// afterSend runs then after each successful send through inner.
type afterSend struct {
	inner mail.Sender
	then  func()
}

func (a afterSend) Enabled() bool { return true }
func (a afterSend) Send(ctx context.Context, m mail.Message) error {
	err := a.inner.Send(ctx, m)
	if err == nil {
		a.then()
	}
	return err
}

// A commit that fails after the relay accepted the mail is reported as
// sent but not logged, and the allowance stays charged.
func TestEmailSimpleSentButNotLogged(t *testing.T) {
	f := newEmailFixture(t)
	testHookEmailSent = func() error { return errors.New("commit failed") }
	t.Cleanup(func() { testHookEmailSent = nil })
	in := basicEmail()
	in.To, in.Log, in.RelatedID = []string{"a@example.com", "b@example.com"}, true, f.account
	wantAction(t, f.send(f.user, in), "UNKNOWN_EXCEPTION", "The email was sent, but it could not be logged.")
	if n := len(f.sink.Messages()); n != 1 {
		t.Fatalf("sink got %d", n)
	}
	if m, r, k := f.counts(); m+r+k != 0 {
		t.Errorf("stored %d messages, %d relations, %d tasks", m, r, k)
	}
	if u := f.emailUsed(time.Now()); u != 2 {
		t.Errorf("allowance used %d, want 2", u)
	}
}

// The request ending after the send doesn't stop the log's commit.
func TestEmailSimpleCommitOutlivesRequest(t *testing.T) {
	f := newEmailFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	in := basicEmail()
	in.Log, in.RelatedID = true, f.account
	if e := f.s.SendEmail(ctx, Principal{Tenant: f.tenant, User: f.user}, afterSend{f.mailer, cancel}, in, time.Now()); e != nil {
		t.Fatalf("got %+v", e)
	}
	if m, _, k := f.counts(); m != 1 || k != 1 {
		t.Fatalf("stored %d messages, %d tasks", m, k)
	}
	if n := len(f.sink.Messages()); n != 1 {
		t.Fatalf("sink got %d", n)
	}
}

// A relay slower than the commit bound still gets its mail logged: the
// bound starts once the send returns. The bound is too short for any commit
// until the relay has the mail, and generous from then on, so only a clock
// that starts early fails here, not a slow machine.
func TestEmailSimpleSlowRelayStillLogs(t *testing.T) {
	f := newEmailFixture(t)
	old := emailCommitBound
	emailCommitBound = time.Nanosecond
	t.Cleanup(func() { emailCommitBound = old })
	in := basicEmail()
	in.Log, in.RelatedID = true, f.account
	slow := slowSender{f.mailer, func() { time.Sleep(50 * time.Millisecond); emailCommitBound = time.Minute }}
	if e := f.s.SendEmail(context.Background(), Principal{Tenant: f.tenant, User: f.user}, slow, in, time.Now()); e != nil {
		t.Fatalf("got %+v", e)
	}
	if m, _, k := f.counts(); m != 1 || k != 1 {
		t.Fatalf("stored %d messages, %d tasks", m, k)
	}
}

// slowSender runs wait before sending through inner.
type slowSender struct {
	inner mail.Sender
	wait  func()
}

func (s slowSender) Enabled() bool { return true }
func (s slowSender) Send(ctx context.Context, m mail.Message) error {
	s.wait()
	return s.inner.Send(ctx, m)
}

// A transport failure logs a line with its category and nothing that
// names the relay, its credentials or the mail.
func TestEmailSimpleTransportFailureLogged(t *testing.T) {
	sink := mailtest.Start(t, mailtest.RejectAll(550), mailtest.WithAuth("relay-user", "pw-secret-1"))
	m, err := mail.NewSMTP(strings.Replace(sink.URL(), "smtp://", "smtp://relay-user@", 1), "pw-secret-1", "")
	if err != nil {
		t.Fatal(err)
	}
	f := newEmailFixture(t)
	f.mailer = m
	var out bytes.Buffer
	log.SetOutput(&out)
	t.Cleanup(func() { log.SetOutput(os.Stderr) })
	in := basicEmail()
	in.To, in.Subject, in.Body = []string{"secret-rcpt@example.com"}, "Secret subject", "Secret body"
	wantAction(t, f.send(f.user, in), "UNKNOWN_EXCEPTION", "The email could not be sent.")
	got := out.String()
	if !strings.Contains(got, "email: send failed: recipient refused (550)") {
		t.Fatalf("log %q", got)
	}
	for _, leak := range []string{"secret-rcpt", "@example.com", "pw-secret-1", "relay-user", "127.0.0.1", "rejected", "Secret"} {
		if strings.Contains(got, leak) {
			t.Errorf("log leaks %q: %q", leak, got)
		}
	}
}

// spentContext reports Canceled from Err once spent is set, while its Done
// channel stays open, so only an explicit ctx.Err check can see the end.
type spentContext struct {
	context.Context
	spent *atomic.Bool
}

func (c spentContext) Err() error {
	if c.spent.Load() {
		return context.Canceled
	}
	return c.Context.Err()
}

// Once the request's context has ended, the rest of a batch fails without
// reserving or sending.
func TestEmailSimpleBatchAfterContextEnds(t *testing.T) {
	f := newEmailFixture(t)
	var spent atomic.Bool
	old := boundRequest
	boundRequest = func(ctx context.Context) (context.Context, context.CancelFunc) {
		return spentContext{ctx, &spent}, func() {}
	}
	t.Cleanup(func() { boundRequest = old })
	f.h = NewHandlerWithOptions(f.s, "", Options{Mailer: afterSend{f.mailer, func() { spent.Store(true) }}})
	code, out := postEmail(t, f, `{"inputs":[{"emailAddresses":"to@example.com","emailSubject":"First","emailBody":"x","logEmailOnSend":true},
		{"emailAddresses":"to@example.com","emailSubject":"Second","emailBody":"x"}]}`)
	if code != 400 || len(out) != 2 || out[0]["isSuccess"] != true || out[1]["isSuccess"] != false {
		t.Fatalf("%d %v", code, out)
	}
	if msg := out[1]["errors"].([]any)[0].(map[string]any)["message"]; msg != "The email could not be sent." {
		t.Fatalf("second: %v", msg)
	}
	if n := len(f.sink.Messages()); n != 1 {
		t.Fatalf("sink got %d", n)
	}
	if u := f.emailUsed(time.Now()); u != 1 {
		t.Errorf("allowance used %d, want 1", u)
	}
	if m, _, _ := f.counts(); m != 1 {
		t.Errorf("logged %d messages, want 1", m)
	}
}

type uncertainRelay struct{}

func (uncertainRelay) Enabled() bool { return true }
func (uncertainRelay) Send(context.Context, mail.Message) error {
	return errors.New("lost final reply")
}
func TestEmailSimpleUncertainKeepsLogAndCharge(t *testing.T) {
	f := newEmailFixture(t)
	in := basicEmail()
	in.Log, in.RelatedID = true, f.account
	now := time.Now()
	if e := f.s.SendEmail(t.Context(), Principal{Tenant: f.tenant, User: f.user}, uncertainRelay{}, in, now); e != nil {
		t.Fatal(e)
	}
	if m, _, k := f.counts(); m != 1 || k != 1 || f.emailUsed(now) != int64(len(in.To)) {
		t.Fatal("uncertain delivery lost its log or charge")
	}
}
