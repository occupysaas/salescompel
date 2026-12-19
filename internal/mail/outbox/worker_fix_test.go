package outbox

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"salescompel/internal/mail"
	"salescompel/internal/mail/mailtest"
)

// failUpdates makes updates of the tenant's outbox rows fail: the first n
// ones when n > 0, every one when n is 0.
func (f *fixture) failUpdates(tenant string, n int) {
	ctx := context.Background()
	name := fmt.Sprintf("fail_%d", time.Now().UnixNano())
	cond := "true"
	if n > 0 {
		must(f.t, f.exec("CREATE SEQUENCE public."+name+"_seq"))
		cond = fmt.Sprintf("nextval('public.%s_seq')<=%d", name, n)
	}
	must(f.t, f.exec(fmt.Sprintf(`CREATE FUNCTION public.%s() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER AS $$ BEGIN IF %s THEN RAISE EXCEPTION 'injected failure'; END IF; RETURN NEW; END $$`, name, cond)))
	must(f.t, f.exec(fmt.Sprintf(`CREATE TRIGGER %s BEFORE UPDATE ON sc_flow.email_outbox FOR EACH ROW WHEN (OLD.tenant_id='%s') EXECUTE FUNCTION public.%s()`, name, tenant, name)))
	// Leftovers would fail the runtime's privilege check in other packages.
	f.t.Cleanup(func() {
		for _, q := range []string{"DROP TRIGGER " + name + " ON sc_flow.email_outbox", "DROP FUNCTION public." + name, "DROP SEQUENCE IF EXISTS public." + name + "_seq"} {
			if _, err := f.admin.Exec(ctx, q); err != nil {
				f.t.Errorf("%s: %v", q, err)
			}
		}
	})
}

func (f *fixture) exec(sql string) error {
	_, err := f.admin.Exec(context.Background(), sql)
	return err
}

func TestOutboxMarkRetriedAfterSend(t *testing.T) {
	old := markPause
	markPause = time.Millisecond
	t.Cleanup(func() { markPause = old })
	f := newFixture(t)
	tenant := f.tenant("a")
	id := f.insert(tenant, row{messageID: "<mark@x>"})
	w := f.worker("w")
	// The claim is the first update; the next two (the marks) fail.
	f.sender.hook = func(context.Context, mail.Message) { f.failUpdates(tenant, 2) }
	if n := f.drain(w); n != 1 {
		t.Fatalf("handled %d rows", n)
	}
	if got := f.sender.ids(); len(got) != 1 {
		t.Fatalf("sent %v", got)
	}
	if s := f.get(tenant, id); s.State != "sent" {
		t.Fatalf("row %+v", s)
	}
}

func TestOutboxMarkGivesUpAtLeaseEnd(t *testing.T) {
	old := markPause
	markPause = time.Millisecond
	t.Cleanup(func() { markPause = old })
	f := newFixture(t)
	tenant := f.tenant("a")
	id := f.insert(tenant, row{messageID: "<gone@x>"})
	w := f.worker("w")
	f.sender.hook = func(context.Context, mail.Message) {
		f.failUpdates(tenant, 0)
		f.now = f.now.Add(w.leaseDuration()) // the lease ran out
	}
	if _, err := w.RunOnce(t.Context()); err == nil {
		t.Fatal("a mark that never worked reported no error")
	}
	if s := f.get(tenant, id); s.State != "sending" {
		t.Fatalf("row %+v", s)
	}
}

func TestOutboxSendDeadlineIsHalfTheLease(t *testing.T) {
	f := newFixture(t)
	tenant := f.tenant("a")
	f.insert(tenant, row{messageID: "<d@x>"})
	w := f.worker("w")
	w.Lease = 40 * time.Hour // so a slow machine can't reach the bounds
	var remaining time.Duration
	var ok bool
	f.sender.hook = func(ctx context.Context, _ mail.Message) {
		var d time.Time
		if d, ok = ctx.Deadline(); ok {
			remaining = time.Until(d)
		}
	}
	f.drain(w)
	if !ok || remaining <= 10*time.Hour || remaining > 20*time.Hour {
		t.Fatalf("deadline %v (set %v), want within (10h, 20h]", remaining, ok)
	}
}

func TestOutboxSentDuringShutdownIsMarked(t *testing.T) {
	f := newFixture(t)
	tenant := f.tenant("a")
	id := f.insert(tenant, row{messageID: "<s@x>"})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	f.sender.hook = func(context.Context, mail.Message) { cancel() }
	if _, err := f.worker("w").RunOnce(ctx); err != nil {
		t.Fatal(err)
	}
	if s := f.get(tenant, id); s.State != "sent" {
		t.Fatalf("row %+v", s)
	}
}

func TestOutboxRotatesPastFailingClaim(t *testing.T) {
	f := newFixture(t)
	a, b := f.tenant("a"), f.tenant("b")
	f.insert(a, row{messageID: "<a@x>"})
	good := f.insert(b, row{messageID: "<b@x>"})
	f.failUpdates(a, 0)
	w := f.worker("w")
	did, err := w.RunOnce(t.Context())
	if !did || err == nil {
		t.Fatalf("did=%v err=%v: want the second tenant served and the first one's error reported", did, err)
	}
	if s := f.get(b, good); s.State != "sent" {
		t.Fatalf("row %+v", s)
	}
}

func TestOutboxFinalFailureClearsMessage(t *testing.T) {
	f := newFixture(t)
	tenant := f.tenant("a")
	expired := f.now.Add(-time.Second)
	garbage := "[1]"
	a := f.insert(tenant, row{state: "sending", attempts: 4, leaseUntil: &expired, messageID: "<a@x>"})
	b := f.insert(tenant, row{message: &garbage})
	f.sender.fail = func(mail.Message) error { return fmt.Errorf("no") }
	c := f.insert(tenant, row{attempts: 4, messageID: "<c@x>"})
	f.drain(f.worker("w"))
	for _, id := range []string{a, b, c} {
		if s := f.get(tenant, id); s.State != "failed" || s.HasMessage {
			t.Fatalf("row %s: %+v", id, s)
		}
	}
}

func (f *fixture) smtp(opts ...mailtest.Option) (*mailtest.Sink, *Worker) {
	sink := mailtest.Start(f.t, opts...)
	s, err := mail.NewSMTP(sink.URL(), "", "")
	must(f.t, err)
	w := f.worker("w")
	w.Sender = s
	return sink, w
}

func TestOutboxSMTPSendsAndKeepsMessageID(t *testing.T) {
	f := newFixture(t)
	tenant := f.tenant("a")
	expired := f.now.Add(-time.Second)
	a := f.insert(tenant, row{messageID: "<plain@x>"})
	b := f.insert(tenant, row{state: "sending", leaseUntil: &expired, messageID: "<kept-after-reclaim@x>"})
	sink, w := f.smtp()
	f.drain(w)
	msgs := sink.Messages()
	if len(msgs) != 2 {
		t.Fatalf("sink got %d messages", len(msgs))
	}
	var wire []string
	for _, m := range msgs {
		wire = append(wire, string(m.Data))
	}
	all := strings.Join(wire, "\n")
	for _, id := range []string{"Message-ID: <plain@x>", "Message-ID: <kept-after-reclaim@x>"} {
		if !strings.Contains(all, id) {
			t.Fatalf("%q not on the wire:\n%s", id, all)
		}
	}
	for _, id := range []string{a, b} {
		if s := f.get(tenant, id); s.State != "sent" {
			t.Fatalf("row %+v", s)
		}
	}
}

func TestOutboxSMTPRefusalReachesLogAsCategory(t *testing.T) {
	f := newFixture(t)
	tenant := f.tenant("a")
	id := f.insert(tenant, row{attempts: 4, messageID: "<rej@x>", rcp: "victim@example.invalid"})
	sink, w := f.smtp(mailtest.RejectAll(550))
	f.drain(w)
	s := f.get(tenant, id)
	if s.State != "failed" || s.LastError != "recipient refused (550)" {
		t.Fatalf("row %+v", s)
	}
	logs := f.logs(tenant)
	if len(logs) != 1 || !strings.Contains(logs[0], "|The email could not be sent: recipient refused (550)|") {
		t.Fatalf("run log %q", logs)
	}
	host := strings.TrimPrefix(strings.SplitN(sink.URL(), "?", 2)[0], "smtp://")
	for _, text := range append(logs, s.LastError) {
		if strings.Contains(text, "victim") || strings.Contains(text, host) || strings.Contains(strings.ToLower(text), "rejected") {
			t.Fatalf("leaked detail: %s", text)
		}
	}
}
