package outbox

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"salescompel/internal/mail"
	"salescompel/internal/mail/mailtest"
	"salescompel/internal/recordid"
)

// list stores a list email of the tenant to Contacts, charged to today.
func (f *fixture) list(tenant string) string {
	f.t.Helper()
	id, err := recordid.New("0XB")
	must(f.t, err)
	hash := sha256.Sum256([]byte(id))
	_, err = f.admin.Exec(f.t.Context(), `INSERT INTO sc_flow.list_emails(tenant_id,id,created_by,request_id,request_hash,object,template_id,charged_day,created_at)
 VALUES($1,$2,'005000000000071AAA',$3,$4,'Contact','00X000000000071AAA',$5::date,$6)`, tenant, id, "req-"+id, hash[:], f.now.Format(time.DateOnly), f.now)
	must(f.t, err)
	return id
}

// listMail queues one message of list to address as a preparation does: a
// Contact, its queued person row and the outbox row. It returns the row's and
// the person's IDs.
func (f *fixture) listMail(tenant, list, address string, due time.Time) (id, person string) {
	f.t.Helper()
	ctx := f.t.Context()
	person, err := recordid.New("003")
	must(f.t, err)
	id, err = recordid.New("0EO")
	must(f.t, err)
	_, err = f.admin.Exec(ctx, "INSERT INTO public.contacts(tenant_id,id,last_name,email) VALUES($1,$2,'Person',$3)", tenant, person, address)
	must(f.t, err)
	_, err = f.admin.Exec(ctx, `INSERT INTO sc_flow.list_email_recipients(tenant_id,list_email_id,person_id,status,due_at,updated_at)
 VALUES($1,$2,$3,'queued',$4,$4)`, tenant, list, person, due)
	must(f.t, err)
	b, err := json.Marshal(mail.Message{FromName: "Sender", FromAddress: "sender@example.invalid", To: []string{address}, Subject: "Hi", Text: "Body", MessageID: "<" + person + "@x>"})
	must(f.t, err)
	_, err = f.admin.Exec(ctx, `INSERT INTO sc_flow.email_outbox(tenant_id,id,kind,message,recipients,person_id,list_email_id,due_at,created_at,updated_at)
 VALUES($1,$2,'list',$3::jsonb,1,$4,$5,$6,$6,$6)`, tenant, id, string(b), person, list, due)
	must(f.t, err)
	return id, person
}

// queued stores one due message of kind "list" or "action" to address. The
// person is "" for an action.
func (f *fixture) queued(tenant, kind, address string) (id, person string) {
	f.t.Helper()
	if kind == "list" {
		return f.listMail(tenant, f.list(tenant), address, f.now)
	}
	return f.insert(tenant, row{messageID: "<" + address + ">", rcp: address}), ""
}

// recipient is a person's "status/reason".
func (f *fixture) recipient(tenant, person string) string {
	f.t.Helper()
	var s string
	must(f.t, f.admin.QueryRow(f.t.Context(), "SELECT status||'/'||coalesce(reason,'') FROM sc_flow.list_email_recipients WHERE tenant_id=$1 AND person_id=$2",
		tenant, person).Scan(&s))
	return s
}

func smtpTo(t *testing.T, sink *mailtest.Sink) mail.Sender {
	t.Helper()
	s, err := mail.NewSMTP(sink.URL(), "", "")
	must(t, err)
	return s
}

// relay sends through route's choice, else inner, and runs before and after
// around the send.
type relay struct {
	inner         mail.Sender
	route         func(mail.Message) mail.Sender
	before, after func()
}

func (r *relay) Enabled() bool { return true }
func (r *relay) Send(ctx context.Context, m mail.Message) error {
	if r.before != nil {
		r.before()
	}
	s := r.inner
	if r.route != nil {
		s = r.route(m)
	}
	err := s.Send(ctx, m)
	if r.after != nil {
		r.after()
	}
	return err
}

// restart moves the clock a day on and drains with a new worker that sends to
// sink, as after a restart of the server.
func (f *fixture) restart(sink *mailtest.Sink) {
	f.t.Helper()
	f.now = f.now.Add(24 * time.Hour)
	w := f.worker("after-restart")
	w.Sender = smtpTo(f.t, sink)
	f.drain(w)
}

// handOver claims the tenant's due row and authorizes it, and with send hands
// it to the transport, as a worker that then stops without recording a result.
func (f *fixture) handOver(w *Worker, tenant string, send bool) {
	f.t.Helper()
	ctx := f.t.Context()
	c, did, err := w.claim(ctx, tenant, "stopped:1")
	must(f.t, err)
	if !did || c == nil {
		f.t.Fatal("nothing claimed")
	}
	permit, err := w.authorize(ctx, tenant, "stopped:1", c)
	must(f.t, err)
	if send {
		var m mail.Message
		must(f.t, json.Unmarshal(c.message, &m))
		must(f.t, permit.Deliver(ctx, m))
	}
}

// No reply after the final dot: a list message ends as unknown and is never
// sent again; an action's message is sent again, as before Plan 80.
func TestListUncertainIsUnknown(t *testing.T) {
	for kind, want := range map[string]int{"list": 1, "action": 2} {
		t.Run(kind, func(t *testing.T) {
			f := newFixture(t)
			tenant := f.tenant("a")
			id, person := f.queued(tenant, kind, "p@example.invalid")
			drop, w := f.smtp(mailtest.DropAfterMessage())
			f.drain(w)
			good := mailtest.Start(t)
			f.restart(good)
			if n := len(drop.Messages()) + len(good.Messages()); n != want {
				t.Fatalf("%d complete messages, want %d", n, want)
			}
			if kind != "list" {
				return
			}
			if s := f.get(tenant, id); s.State != "failed" || s.LastError != "outcome unknown" || s.HasMessage {
				t.Fatalf("row %+v", s)
			}
			if got := f.recipient(tenant, person); got != "unknown/" {
				t.Fatalf("person is %s", got)
			}
		})
	}
}

// A lease that ran out after the handover leaves the person unknown, whether
// or not the server got the message. An action's message is sent again.
func TestListLeaseExpiredIsUnknown(t *testing.T) {
	for _, tc := range []struct {
		name, kind string
		accepted   bool
		want       int
	}{
		{"list stopped after the handover, before connecting", "list", false, 0},
		{"list stopped after the server accepted, before the result was stored", "list", true, 1},
		{"action stopped after the server accepted, before the result was stored", "action", true, 2},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			tenant := f.tenant("a")
			id, person := f.queued(tenant, tc.kind, "p@example.invalid")
			sink, w := f.smtp()
			f.handOver(w, tenant, tc.accepted)
			if f.handed(tenant, id) == nil {
				t.Fatal("no handover mark")
			}
			f.restart(sink)
			if n := len(sink.Messages()); n != tc.want {
				t.Fatalf("%d complete messages, want %d", n, tc.want)
			}
			if tc.kind == "list" {
				if got, s := f.recipient(tenant, person), f.get(tenant, id); got != "unknown/" || s.State != "failed" || s.LastError != "outcome unknown" {
					t.Fatalf("person is %s, row %+v", got, s)
				}
			}
			if len(f.logs(tenant)) != 0 {
				t.Fatalf("run log %q", f.logs(tenant))
			}
		})
	}
}

// Shutdown before the final dot is a certain failure: the message goes out
// once after the restart. Shutdown after it, before the reply, is unknown.
func TestListShutdownIsNotResent(t *testing.T) {
	for _, tc := range []struct {
		name   string
		before bool // shutdown begins before the send, else after the message
		want   int
		status string
	}{
		{"before the final dot", true, 1, "sent/"},
		{"after the final dot, before the reply", false, 1, "unknown/"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			tenant := f.tenant("a")
			id, person := f.queued(tenant, "list", "p@example.invalid")
			first := mailtest.Start(t, mailtest.DropAfterMessage())
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			w := f.worker("w")
			r := &relay{inner: smtpTo(t, first), after: cancel}
			if tc.before {
				r.before, r.after = cancel, nil
			}
			w.Sender = r
			if done := runUntilDone(t, ctx, w, func() {}); done != nil {
				t.Fatal(done)
			}
			if tc.before {
				if s := f.get(tenant, id); s.State != "pending" || s.Attempts != 1 || f.handed(tenant, id) != nil {
					t.Fatalf("row %+v, handed %v", s, f.handed(tenant, id))
				}
			}
			good := mailtest.Start(t)
			f.restart(good)
			if n := len(first.Messages()) + len(good.Messages()); n != tc.want {
				t.Fatalf("%d complete messages, want %d", n, tc.want)
			}
			if got := f.recipient(tenant, person); got != tc.status {
				t.Fatalf("person is %s, want %s", got, tc.status)
			}
		})
	}
}

// Nothing was handed over: the message is sent once after the lease ran out,
// and the person is never unknown.
func TestListLeaseExpiredBeforeHandover(t *testing.T) {
	for _, tc := range []struct {
		name string
		stop func(f *fixture, w *Worker, tenant, id string)
	}{
		{"stopped after the claim", func(f *fixture, w *Worker, tenant, _ string) {
			if _, did, err := w.claim(f.t.Context(), tenant, "stopped:1"); err != nil || !did {
				f.t.Fatalf("did=%v err=%v", did, err)
			}
		}},
		{"the handover transaction failed", func(f *fixture, w *Worker, tenant, _ string) {
			f.failHandover(tenant)
			if did, err := w.RunOnce(f.t.Context()); !did || err == nil {
				f.t.Fatalf("did=%v err=%v", did, err)
			}
		}},
		{"stopped before the handover after a certain failure", func(f *fixture, w *Worker, tenant, id string) {
			w.Sender = smtpTo(f.t, mailtest.Start(f.t, mailtest.ReplyToMessage(451)))
			f.drain(w)
			if s := f.get(tenant, id); s.State != "pending" || s.Attempts != 1 {
				f.t.Fatalf("row %+v", s)
			}
			if at := f.handed(tenant, id); at != nil {
				f.t.Fatalf("the old mark %v is kept", at)
			}
			f.now = f.now.Add(time.Minute)
			if _, did, err := w.claim(f.t.Context(), tenant, "stopped:2"); err != nil || !did {
				f.t.Fatalf("did=%v err=%v", did, err)
			}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			tenant := f.tenant("a")
			id, person := f.queued(tenant, "list", "p@example.invalid")
			tc.stop(f, f.worker("w"), tenant, id)
			good := mailtest.Start(t)
			f.restart(good)
			if n := len(good.Messages()); n != 1 {
				t.Fatalf("%d complete messages, want 1", n)
			}
			if got, s := f.recipient(tenant, person), f.get(tenant, id); got != "sent/" || s.State != "sent" {
				t.Fatalf("person is %s, row %+v", got, s)
			}
		})
	}
}

// A refused list message (451) is retried at 1, 5, 15 and 40 minutes and then
// fails; the other people of the list get one message each.
func TestListCertainFailureRetried(t *testing.T) {
	f := newFixture(t)
	tenant := f.tenant("a")
	list := f.list(tenant)
	bad, badPerson := f.listMail(tenant, list, "bad@example.invalid", f.now)
	_, one := f.listMail(tenant, list, "one@example.invalid", f.now)
	_, two := f.listMail(tenant, list, "two@example.invalid", f.now)
	refused, good := mailtest.Start(t, mailtest.ReplyToMessage(451)), mailtest.Start(t)
	toRefused, toGood := smtpTo(t, refused), smtpTo(t, good)
	w := f.worker("w")
	w.Sender = &relay{route: func(m mail.Message) mail.Sender {
		if m.To[0] == "bad@example.invalid" {
			return toRefused
		}
		return toGood
	}}
	for i, d := range []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, 40 * time.Minute} {
		f.drain(w)
		s := f.get(tenant, bad)
		if s.State != "pending" || s.Attempts != i+1 || !s.Due.Equal(f.now.Add(d)) || s.LastError != "message refused (451)" || f.handed(tenant, bad) != nil {
			t.Fatalf("after attempt %d: %+v", i+1, s)
		}
		if got := f.recipient(tenant, badPerson); got != "queued/" {
			t.Fatalf("after attempt %d the person is %s", i+1, got)
		}
		f.now = f.now.Add(d)
	}
	f.drain(w)
	if s := f.get(tenant, bad); s.State != "failed" || s.Attempts != 5 || s.HasMessage {
		t.Fatalf("final row %+v", s)
	}
	f.restart(good)
	want := map[string]string{badPerson: "failed/error", one: "sent/", two: "sent/"}
	for person, status := range want {
		if got := f.recipient(tenant, person); got != status {
			t.Fatalf("person %s is %s, want %s", person, got, status)
		}
	}
	got := good.Messages()
	if len(got) != 2 || len(got[0].To) != 1 || len(got[1].To) != 1 || got[0].To[0] == got[1].To[0] {
		t.Fatalf("%d messages, want 2 to two different addresses", len(got)) // no address in the output
	}
	if len(f.logs(tenant)) != 0 {
		t.Fatalf("run log %q", f.logs(tenant))
	}
}

// A lease that ran out on the last attempt, before any handover, fails the
// person without a send.
func TestListLastExpiredLeaseFails(t *testing.T) {
	f := newFixture(t)
	tenant := f.tenant("a")
	id, person := f.queued(tenant, "list", "p@example.invalid")
	_, err := f.admin.Exec(t.Context(), "UPDATE sc_flow.email_outbox SET state='sending',attempts=4,lease_owner='dead:1',lease_until=$3 WHERE tenant_id=$1 AND id=$2",
		tenant, id, f.now.Add(-time.Second))
	must(t, err)
	f.drain(f.worker("w"))
	if s := f.get(tenant, id); len(f.sender.ids()) != 0 || s.State != "failed" || s.Attempts != 5 || s.LastError != "send interrupted" {
		t.Fatalf("sent %v, row %+v", f.sender.ids(), s)
	}
	if got := f.recipient(tenant, person); got != "failed/error" || len(f.logs(tenant)) != 0 {
		t.Fatalf("person is %s, run log %q", got, f.logs(tenant))
	}
}

// Opt-out, bounce, Email and existence are read again right before the
// handover: nothing is sent, and the queued charge stays.
func TestListRecheckAtHandover(t *testing.T) {
	for _, tc := range []struct{ name, change, want string }{
		{"opted out", "UPDATE public.contacts SET has_opted_out_of_email=true WHERE tenant_id=$1 AND id=$2", "skipped/opted-out"},
		{"bounced", "UPDATE public.contacts SET email_bounced_date=now() WHERE tenant_id=$1 AND id=$2", "skipped/not-eligible"},
		{"deleted", "DELETE FROM public.contacts WHERE tenant_id=$1 AND id=$2", "skipped/not-found"},
		{"Email changed", "UPDATE public.contacts SET email='new@example.invalid' WHERE tenant_id=$1 AND id=$2", "skipped/not-eligible"},
		{"Email blanked", "UPDATE public.contacts SET email=NULL WHERE tenant_id=$1 AND id=$2", "skipped/not-eligible"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			tenant := f.tenant("a")
			id, person := f.queued(tenant, "list", "p@example.invalid")
			_, err := f.admin.Exec(t.Context(), tc.change, tenant, person)
			must(t, err)
			f.drain(f.worker("w"))
			if s := f.get(tenant, id); len(f.sender.ids()) != 0 || s.State != "failed" || s.HasMessage || f.handed(tenant, id) != nil {
				t.Fatalf("sent %v, row %+v", f.sender.ids(), s)
			}
			if got := f.recipient(tenant, person); got != tc.want {
				t.Fatalf("person is %s, want %s", got, tc.want)
			}
		})
	}
}

// An Email that differs from the address only in case or white space is the
// same address: the message goes out.
func TestListRecheckSameEmail(t *testing.T) {
	f := newFixture(t)
	tenant := f.tenant("a")
	id, person := f.queued(tenant, "list", "p@example.invalid")
	_, err := f.admin.Exec(t.Context(), "UPDATE public.contacts SET email=' P@Example.INVALID ' WHERE tenant_id=$1 AND id=$2", tenant, person)
	must(t, err)
	f.drain(f.worker("w"))
	if got, s := f.recipient(tenant, person), f.get(tenant, id); len(f.sender.ids()) != 1 || got != "sent/" || s.State != "sent" {
		t.Fatalf("sent %v, person is %s, row %+v", f.sender.ids(), got, s)
	}
}

// TestListMailWaitsForOtherMail: list mail is claimed after all other due mail.
func TestListMailWaitsForOtherMail(t *testing.T) {
	f := newFixture(t)
	tenant := f.tenant("a")
	list := f.list(tenant)
	for i := range 5 {
		f.listMail(tenant, list, fmt.Sprintf("p%d@example.invalid", i), f.now.Add(-10*time.Minute))
	}
	f.insert(tenant, row{messageID: "<flow@x>", due: f.now.Add(-time.Minute)})
	w := f.worker("w")
	if did, err := w.RunOnce(t.Context()); err != nil || !did {
		t.Fatalf("did=%v err=%v", did, err)
	}
	if got := f.sender.ids(); len(got) != 1 || got[0] != "<flow@x>" {
		t.Fatalf("sent %v first", got)
	}
	if n := f.drain(w); n != 5 || len(f.sender.ids()) != 6 {
		t.Fatalf("handled %d more rows, sent %v", n, f.sender.ids())
	}
}

// A list message that doesn't have exactly one To and no Cc or Bcc fails for
// good and is never sent; the person stays charged.
func TestListWrongShapeFails(t *testing.T) {
	for name, change := range map[string]string{
		"two To": `jsonb_set(message,'{To}','["a@example.invalid","b@example.invalid"]')`,
		"a Cc":   `jsonb_set(message,'{Cc}','["c@example.invalid"]')`,
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t)
			tenant := f.tenant("a")
			id, person := f.queued(tenant, "list", "p@example.invalid")
			_, err := f.admin.Exec(t.Context(), "UPDATE sc_flow.email_outbox SET message="+change+" WHERE tenant_id=$1 AND id=$2", tenant, id)
			must(t, err)
			f.drain(f.worker("w"))
			if s := f.get(tenant, id); len(f.sender.ids()) != 0 || s.State != "failed" || s.LastError != "invalid message" || s.HasMessage || f.handed(tenant, id) != nil {
				t.Fatalf("sent %v, row %+v", f.sender.ids(), s)
			}
			if got := f.recipient(tenant, person); got != "failed/error" {
				t.Fatalf("person is %s", got)
			}
		})
	}
}

// panicky is a preparer whose preparation panics for one tenant.
type panicky struct{ tenant string }

func (p panicky) PrepareListEmail(_ context.Context, tenant string, _ time.Time) (bool, error) {
	if tenant == p.tenant {
		panic("preparation bug")
	}
	return false, nil
}

// A preparation that panics is an error of its tenant: the other tenants'
// mail still goes out, and the next round starts after that tenant.
func TestListPreparePanicMovesOn(t *testing.T) {
	f := newFixture(t)
	a, b := f.tenant("a"), f.tenant("b")
	id := f.insert(b, row{messageID: "<b@x>"})
	w := f.worker("w")
	w.Prepare = panicky{a}
	if did, err := w.RunOnce(t.Context()); !did || err == nil {
		t.Fatalf("did=%v err=%v: want the second tenant served and the first one's error reported", did, err)
	}
	if s := f.get(b, id); s.State != "sent" {
		t.Fatalf("row %+v", s)
	}
	later := f.insert(b, row{messageID: "<later@x>"})
	if did, err := w.RunOnce(t.Context()); !did || err == nil || f.get(b, later).State != "sent" {
		t.Fatalf("did=%v err=%v, row %+v", did, err, f.get(b, later))
	}
}
