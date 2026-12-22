package platform

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"salescompel/internal/mail/bounce"
	"salescompel/internal/mail/outbox"
)

// listWorkers opens n mail workers on the server's records login, as serve
// does. They track mail with base and read the time from *clock.
func (f listFixture) listWorkers(n int, base bounce.Base, clock *time.Time) []*outbox.Worker {
	f.t.Helper()
	ws, err := OpenMailWorker(f.t.Context(), os.Getenv("TEST_RECORDS_URL"), n, f.mailer)
	if err != nil {
		f.t.Fatal(err)
	}
	f.t.Cleanup(ws.Close)
	ws.SetBounceBase(base)
	out := make([]*outbox.Worker, n)
	for i := range out {
		out[i] = ws.mailWorker(i)
		out[i].TenantScope, out[i].Now = f.tenant, func() time.Time { return *clock }
	}
	return out
}

// drainList runs w until it finds nothing to do.
func drainList(ctx context.Context, w *outbox.Worker) error {
	for range 1000 {
		did, err := w.RunOnce(ctx)
		if err != nil || !did {
			return err
		}
	}
	return errors.New("the worker never ran out of work")
}

func (f listFixture) drain(w *outbox.Worker) {
	f.t.Helper()
	if err := drainList(f.t.Context(), w); err != nil {
		f.t.Fatal(err)
	}
}

// person is a person's "status/reason".
func (f listFixture) person(id string) string {
	f.t.Helper()
	var s string
	f.sqlScan(&s, "SELECT status||'/'||coalesce(reason,'') FROM sc_flow.list_email_recipients WHERE tenant_id=$1 AND person_id=$2", f.tenant, id)
	return s
}

// contacts creates one Contact per first name, with the address pN@example.com.
func (f listFixture) contacts(names ...string) []string {
	f.t.Helper()
	ids := make([]string, len(names))
	for i, n := range names {
		ids[i] = f.created("Contact", fmt.Sprintf(`{"FirstName":%q,"LastName":"P%d","Email":"p%d@example.com"}`, n, i, i))
	}
	return ids
}

// failPreparation makes the preparation fail after the log insert for each
// person and time fail picks.
func failPreparation(t *testing.T, fail func(person string, now time.Time) bool) {
	t.Cleanup(func() { testHookListPrepared = nil })
	testHookListPrepared = func(person string, now time.Time) error {
		if fail(person, now) {
			return errors.New("injected failure")
		}
		return nil
	}
}

// TestListEmailOneRecipientEach: each person gets an own message with one
// envelope recipient, one To and no Cc or Bcc, merged for them, logged and
// with its own return address (Security analysis 14).
func TestListEmailOneRecipientEach(t *testing.T) {
	f := newListFixture(t)
	base, err := bounce.ParseBase("bounces@example.com")
	if err != nil {
		t.Fatal(err)
	}
	names := []string{"Ann", "Bob", "Cyd"}
	people := f.contacts(names...)
	id := f.post(f.readFixture, listBody("each-00001", "Contact", f.tpl, people...), 201).(map[string]any)["id"].(string)
	clock := listDay
	f.drain(f.listWorkers(1, base, &clock)[0])
	got := f.sink.Messages()
	if len(got) != 3 {
		t.Fatalf("sink got %d messages", len(got))
	}
	nameOf := map[string]string{}
	for i, n := range names {
		nameOf[fmt.Sprintf("p%d@example.com", i)] = n
	}
	returns := map[string]bool{}
	for n, m := range got {
		header, _, _ := strings.Cut("\n"+strings.ReplaceAll(string(m.Data), "\r\n", "\n"), "\n\n")
		if len(m.To) != 1 || strings.Count(header, "\nTo: ") != 1 || !strings.Contains(header, "\nTo: <"+m.To[0]+">\n") ||
			strings.Contains(header, "\nCc:") || strings.Contains(header, "\nBcc:") {
			t.Fatalf("message %d: %d envelope recipients, or other header recipients", n, len(m.To))
		}
		if name := nameOf[m.To[0]]; name == "" || !strings.Contains(header, "\nSubject: Hi "+name+"\n") {
			t.Fatalf("message %d is not merged for its person", n)
		}
		delete(nameOf, m.To[0])
		if _, _, ok := base.Parse(m.From); !ok || returns[m.From] {
			t.Fatalf("message %d has no return address of its own", n)
		}
		returns[m.From] = true
	}
	if messages, _, tasks := f.counts(); messages != 3 || tasks != 3 {
		t.Fatalf("logged %d messages, %d tasks", messages, tasks)
	}
	var logged int
	f.sqlScan(&logged, "SELECT count(DISTINCT email_message_id)::int FROM sc_flow.list_email_recipients WHERE tenant_id=$1 AND status='sent'", f.tenant)
	if logged != 3 {
		t.Fatalf("%d people have their own logged message", logged)
	}
	tokens := map[string]bool{}
	for _, tok := range f.bounceTokens() {
		if tok.person == "" || tok.message == "" {
			t.Fatalf("token %v names no person or message", tok)
		}
		tokens[tok.person] = true
	}
	if len(tokens) != 3 {
		t.Fatalf("tokens %v", f.bounceTokens())
	}
	view := lvRequest(t, f.readFixture, "GET", listEmailsPath+"/"+id, nil, 200).(map[string]any)
	noAddress(t, view)
	if view["status"] != "Sent" || view["sent"] != float64(3) {
		t.Fatalf("list %v", view)
	}
	if u := f.massUsed(listDay); u != 3 {
		t.Fatalf("mass_used %d", u)
	}
}

// TestListEmailTwoWorkers: two workers at once send each person one message.
func TestListEmailTwoWorkers(t *testing.T) {
	f := newListFixture(t)
	names := make([]string, 20)
	for i := range names {
		names[i] = fmt.Sprintf("N%d", i)
	}
	people := f.contacts(names...)
	f.post(f.readFixture, listBody("two-000001", "Contact", f.tpl, people...), 201)
	clock := listDay
	var wg sync.WaitGroup
	for _, w := range f.listWorkers(2, bounce.Base{}, &clock) {
		wg.Go(func() {
			if err := drainList(t.Context(), w); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	got := f.sink.Messages()
	to := map[string]bool{}
	for _, m := range got {
		if len(m.To) == 1 {
			to[m.To[0]] = true
		}
	}
	if len(got) != 20 || len(to) != 20 {
		t.Fatalf("%d messages to %d addresses", len(got), len(to))
	}
	if n := f.setupCount("SELECT count(*)::int FROM sc_flow.list_email_recipients WHERE tenant_id=$1 AND status='sent'"); n != 20 {
		t.Fatalf("%d people sent", n)
	}
}

// TestListEmailPrepareRollback: a failure after the log insert leaves nothing
// behind; the fifth fails the person and refunds the charged day.
func TestListEmailPrepareRollback(t *testing.T) {
	f := newListFixture(t)
	person := f.contacts("Ann")[0]
	f.post(f.readFixture, listBody("rollback-1", "Contact", f.tpl, person), 201)
	failPreparation(t, func(string, time.Time) bool { return true })
	clock := listDay
	w := f.listWorkers(1, bounce.Base{}, &clock)[0]
	f.drain(w)
	messages, relations, tasks := f.counts()
	outboxRows := f.setupCount("SELECT count(*)::int FROM sc_flow.email_outbox WHERE tenant_id=$1")
	if messages+relations+tasks+outboxRows != 0 || f.person(person) != "pending/" || f.massUsed(listDay) != 1 {
		t.Fatalf("%d messages, %d relations, %d tasks, %d outbox rows; person %s", messages, relations, tasks, outboxRows, f.person(person))
	}
	for i, d := range []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, 40 * time.Minute} {
		var due time.Time
		f.sqlScan(&due, "SELECT due_at FROM sc_flow.list_email_recipients WHERE tenant_id=$1 AND person_id=$2", f.tenant, person)
		if !due.Equal(clock.Add(d)) || f.person(person) != "pending/" {
			t.Fatalf("after failure %d: due %v, person %s", i+1, due, f.person(person))
		}
		clock = clock.Add(d)
		f.drain(w)
	}
	if got := f.person(person); got != "failed/error" {
		t.Fatalf("person is %s", got)
	}
	if u := f.massUsed(listDay); u != 0 || len(f.sink.Messages()) != 0 {
		t.Fatalf("mass_used %d, sink got %d", u, len(f.sink.Messages()))
	}
}

// TestListEmailShortOutage: a person whose preparation fails at minutes 0
// and 1 is not taken before it is due and is sent at minute 6, once; another
// person of the list isn't delayed.
func TestListEmailShortOutage(t *testing.T) {
	f := newListFixture(t)
	people := f.contacts("Ann", "Bob")
	late, other := people[0], people[1]
	f.post(f.readFixture, listBody("outage-001", "Contact", f.tpl, people...), 201)
	failPreparation(t, func(person string, now time.Time) bool {
		return person == late && now.Before(listDay.Add(2*time.Minute))
	})
	clock := listDay
	w := f.listWorkers(1, bounce.Base{}, &clock)[0]
	f.drain(w)
	if f.person(other) != "sent/" || f.person(late) != "pending/" || len(f.sink.Messages()) != 1 {
		t.Fatalf("at minute 0: %s, %s", f.person(other), f.person(late))
	}
	for minute := 1; minute < 6; minute++ {
		clock = listDay.Add(time.Duration(minute) * time.Minute)
		f.drain(w)
		if f.person(late) != "pending/" || len(f.sink.Messages()) != 1 {
			t.Fatalf("at minute %d: %s", minute, f.person(late))
		}
	}
	clock = listDay.Add(6 * time.Minute)
	f.drain(w)
	if f.person(late) != "sent/" || len(f.sink.Messages()) != 2 || f.massUsed(listDay) != 2 {
		t.Fatalf("at minute 6: %s, %d messages, mass_used %d", f.person(late), len(f.sink.Messages()), f.massUsed(listDay))
	}
}

// Opted out after the list was stored: skipped and refunded. Opted out after
// the person was queued: skipped, no message, still charged.
func TestListEmailOptedOutLater(t *testing.T) {
	f := newListFixture(t)
	people := f.contacts("Ann", "Bob")
	queued, early := people[0], people[1]
	clock := listDay
	w := f.listWorkers(1, bounce.Base{}, &clock)[0]
	f.post(f.readFixture, listBody("optout-001", "Contact", f.tpl, queued), 201)
	if did, err := w.Prepare.PrepareListEmail(t.Context(), f.tenant, clock); err != nil || !did || f.person(queued) != "queued/" {
		t.Fatalf("did=%v err=%v person %s", did, err, f.person(queued))
	}
	f.post(f.readFixture, listBody("optout-002", "Contact", f.tpl, early), 201)
	for _, id := range people {
		if code, body := f.do("PATCH", "sobjects/Contact/"+id, `{"HasOptedOutOfEmail":true}`, false); code != 204 {
			t.Fatal(code, body)
		}
	}
	f.drain(w)
	if a, b := f.person(queued), f.person(early); a != "skipped/opted-out" || b != "skipped/opted-out" {
		t.Fatalf("people %s, %s", a, b)
	}
	if u := f.massUsed(listDay); u != 1 || len(f.sink.Messages()) != 0 {
		t.Fatalf("mass_used %d, sink got %d", u, len(f.sink.Messages()))
	}
}

// A level lowered between the people of a list fails the next one, before or
// after queuing, and raising it again sends nothing more.
func TestListEmailLevelLowered(t *testing.T) {
	f := newListFixture(t)
	people := f.contacts("Ann", "Bob", "Cyd")
	clock := listDay
	w := f.listWorkers(1, bounce.Base{}, &clock)[0]
	f.post(f.readFixture, listBody("level-0001", "Contact", f.tpl, people[:2]...), 201)
	if did, err := w.RunOnce(t.Context()); err != nil || !did || len(f.sink.Messages()) != 1 {
		t.Fatalf("did=%v err=%v, sink got %d", did, err, len(f.sink.Messages()))
	}
	f.level("system")
	f.drain(w)
	got := []string{f.person(people[0]), f.person(people[1])}
	if !(got[0] == "sent/" && got[1] == "failed/access-level" || got[1] == "sent/" && got[0] == "failed/access-level") {
		t.Fatalf("people %v", got)
	}
	f.level("all")
	f.post(f.readFixture, listBody("level-0002", "Contact", f.tpl, people[2]), 201)
	if did, err := w.Prepare.PrepareListEmail(t.Context(), f.tenant, clock); err != nil || !did || f.person(people[2]) != "queued/" {
		t.Fatalf("did=%v err=%v person %s", did, err, f.person(people[2]))
	}
	f.level("system")
	f.drain(w)
	f.level("all")
	clock = clock.Add(24 * time.Hour)
	f.drain(w)
	if got := f.person(people[2]); got != "failed/access-level" || len(f.sink.Messages()) != 1 {
		t.Fatalf("person %s, sink got %d", got, len(f.sink.Messages()))
	}
	// The first list's refused person is refunded; the queued one stays charged.
	if u := f.massUsed(listDay); u != 2 {
		t.Fatalf("mass_used %d", u)
	}
}

// An inactive sender skips the rest of the list and refunds it to the day it
// was charged to, also after midnight UTC.
func TestListEmailSenderGone(t *testing.T) {
	f := newListFixture(t)
	people := f.contacts("Ann", "Bob")
	f.post(f.readFixture, listBody("sender-001", "Contact", f.tpl, people...), 201)
	f.sqlAs("UPDATE sc_setup.users SET is_active=false WHERE tenant_id=$1 AND id=$2", f.tenant, f.user)
	clock := listDay.Add(24 * time.Hour)
	if !f.reserveMass(1, clock) {
		t.Fatal("refused")
	}
	f.drain(f.listWorkers(1, bounce.Base{}, &clock)[0])
	for _, id := range people {
		if got := f.person(id); got != "skipped/sender" {
			t.Fatalf("person is %s", got)
		}
	}
	if u, next := f.massUsed(listDay), f.massUsed(clock); u != 0 || next != 1 || len(f.sink.Messages()) != 0 {
		t.Fatalf("mass_used %d, next day %d, sink got %d", u, next, len(f.sink.Messages()))
	}
}

// A sender whose Send Email was removed after the list was stored: the rest
// of the list is skipped and refunded, and nothing is sent.
func TestListEmailSendEmailRemoved(t *testing.T) {
	f := newListFixture(t)
	u := f.newUser("list-sender", "Standard User")
	people := []string{
		u.created("Contact", `{"FirstName":"Ann","LastName":"P0","Email":"p0@example.com"}`),
		u.created("Contact", `{"FirstName":"Bob","LastName":"P1","Email":"p1@example.com"}`),
	}
	f.post(u, listBody("removed-01", "Contact", f.tpl, people...), 201)
	if a, b := f.person(people[0]), f.person(people[1]); a != "pending/" || b != "pending/" || f.massUsed(listDay) != 2 {
		t.Fatalf("people %s, %s, mass_used %d", a, b, f.massUsed(listDay))
	}
	f.sqlAs(`UPDATE sc_setup.permission_sets SET permissions_email_single=false WHERE tenant_id=$1 AND profile_id=(SELECT profile_id FROM sc_setup.users WHERE tenant_id=$1 AND id=$2)`, f.tenant, u.user)
	f.sqlAs("UPDATE sc_setup.revisions SET revision=revision+1 WHERE tenant_id=$1", f.tenant)
	clock := listDay
	f.drain(f.listWorkers(1, bounce.Base{}, &clock)[0])
	for _, id := range people {
		if got := f.person(id); got != "skipped/sender" {
			t.Fatalf("person is %s", got)
		}
	}
	if used := f.massUsed(listDay); used != 0 || len(f.sink.Messages()) != 0 {
		t.Fatalf("mass_used %d, sink got %d", used, len(f.sink.Messages()))
	}
}

// The fifth failed preparation, days after the list was stored, refunds the
// day the list was charged to and leaves the day of the failure alone.
func TestListEmailRefundAfterMidnight(t *testing.T) {
	f := newListFixture(t)
	person := f.contacts("Ann")[0]
	f.post(f.readFixture, listBody("midnight-1", "Contact", f.tpl, person), 201)
	failPreparation(t, func(string, time.Time) bool { return true })
	clock := listDay
	last := listDay.Add(4 * 24 * time.Hour)
	if !f.reserveMass(1, last) {
		t.Fatal("refused")
	}
	w := f.listWorkers(1, bounce.Base{}, &clock)[0]
	for range 5 {
		f.drain(w)
		clock = clock.Add(24 * time.Hour)
	}
	if got := f.person(person); got != "failed/error" {
		t.Fatalf("person is %s", got)
	}
	if u, l := f.massUsed(listDay), f.massUsed(last); u != 0 || l != 1 {
		t.Fatalf("mass_used %d on the charged day, %d on the day of the failure", u, l)
	}
}

// A panic while preparing counts as a failed preparation: the attempts count
// up to the fifth, which fails the person and refunds them.
func TestListEmailPreparePanicIsCounted(t *testing.T) {
	f := newListFixture(t)
	person := f.contacts("Ann")[0]
	f.post(f.readFixture, listBody("panic-0001", "Contact", f.tpl, person), 201)
	t.Cleanup(func() { testHookListPrepared = nil })
	testHookListPrepared = func(string, time.Time) error { panic("preparation bug") }
	clock := listDay
	w := f.listWorkers(1, bounce.Base{}, &clock)[0]
	for i, d := range []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, 40 * time.Minute} {
		f.drain(w)
		var attempts int
		f.sqlScan(&attempts, "SELECT attempts FROM sc_flow.list_email_recipients WHERE tenant_id=$1 AND person_id=$2", f.tenant, person)
		if attempts != i+1 || f.person(person) != "pending/" {
			t.Fatalf("after panic %d: %d attempts, person %s", i+1, attempts, f.person(person))
		}
		clock = clock.Add(d)
	}
	f.drain(w)
	if messages, _, tasks := f.counts(); f.person(person) != "failed/error" || f.massUsed(listDay) != 0 || messages+tasks != 0 {
		t.Fatalf("person %s, mass_used %d, %d messages, %d tasks", f.person(person), f.massUsed(listDay), messages, tasks)
	}
}

// Two counts of one failed turn, as two workers may make, count it once.
func TestListEmailFailureCountedOnce(t *testing.T) {
	f := newListFixture(t)
	person := f.contacts("Ann")[0]
	f.post(f.readFixture, listBody("count-0001", "Contact", f.tpl, person), 201)
	turn, found, err := f.s.nextListTurn(t.Context(), f.tenant, listDay)
	if err != nil || !found {
		t.Fatalf("found=%v err=%v", found, err)
	}
	for range 2 {
		if err := f.s.countListFailure(t.Context(), f.tenant, turn, listDay, errors.New("injected failure")); err != nil {
			t.Fatal(err)
		}
	}
	var attempts int
	var due time.Time
	f.sqlScan(&attempts, "SELECT attempts FROM sc_flow.list_email_recipients WHERE tenant_id=$1 AND person_id=$2", f.tenant, person)
	f.sqlScan(&due, "SELECT due_at FROM sc_flow.list_email_recipients WHERE tenant_id=$1 AND person_id=$2", f.tenant, person)
	if attempts != 1 || !due.Equal(listDay.Add(time.Minute)) {
		t.Fatalf("%d attempts, due %v", attempts, due)
	}
}
