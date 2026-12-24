package outbox

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"salescompel/internal/mail"
	"salescompel/internal/mail/gate"
)

// level sets the tenant's email access level.
func (f *fixture) level(tenant, level string) {
	f.t.Helper()
	_, err := f.admin.Exec(f.t.Context(), `INSERT INTO sc_flow.email_settings(tenant_id,access_level,bounce_key)
 VALUES($1,$2,left(replace(gen_random_uuid()::text,'-',''),12)) ON CONFLICT(tenant_id) DO UPDATE SET access_level=excluded.access_level`, tenant, level)
	must(f.t, err)
}

// handed is the row's handover mark, nil when it has none.
func (f *fixture) handed(tenant, id string) *time.Time {
	f.t.Helper()
	var at *time.Time
	must(f.t, f.admin.QueryRow(f.t.Context(), "SELECT handed_at FROM sc_flow.email_outbox WHERE tenant_id=$1 AND id=$2", tenant, id).Scan(&at))
	return at
}

const blockedLog = "email-delivery|UNKNOWN_EXCEPTION|The email could not be sent: blocked by the email access level|"

// Mail queued at a level that allowed it is refused for good at delivery, and
// raising the level again releases nothing.
func TestQueuedMailBlockedAtDelivery(t *testing.T) {
	f := newFixture(t)
	tenant := f.tenant("a")
	action := f.insert(tenant, row{messageID: "<action@x>"})
	f.level(tenant, "system")
	w := f.worker("w")
	if n := f.drain(w); n != 1 || len(f.sender.ids()) != 0 {
		t.Fatalf("handled %d rows, sent %v", n, f.sender.ids())
	}
	if s := f.get(tenant, action); s.State != "failed" || s.LastError != "blocked by the email access level" || s.HasMessage {
		t.Fatalf("row %+v", s)
	}
	if at := f.handed(tenant, action); at != nil {
		t.Fatalf("a refused row is marked as handed over at %v", at)
	}
	if logs := f.logs(tenant); len(logs) != 1 || !strings.HasPrefix(logs[0], blockedLog) {
		t.Fatalf("run log %q", logs)
	}
	f.level(tenant, "all")
	f.now = f.now.Add(24 * time.Hour)
	if f.drain(w); len(f.sender.ids()) != 0 {
		t.Fatalf("sent %v after the level was raised", f.sender.ids())
	}
}

// Error mail is system mail: it leaves at "system" and not at "none".
func TestQueuedErrorMailLevels(t *testing.T) {
	f := newFixture(t)
	tenant := f.tenant("a")
	f.level(tenant, "system")
	sent := f.insert(tenant, row{kind: "error", messageID: "<system@x>"})
	w := f.worker("w")
	f.drain(w)
	f.level(tenant, "none")
	blocked := f.insert(tenant, row{kind: "error", messageID: "<none@x>"})
	f.drain(w)
	if got := f.sender.ids(); len(got) != 1 || got[0] != "<system@x>" {
		t.Fatalf("sent %v", got)
	}
	if a, b := f.get(tenant, sent), f.get(tenant, blocked); a.State != "sent" || b.State != "failed" || b.LastError != "blocked by the email access level" {
		t.Fatalf("rows %+v %+v", a, b)
	}
}

// failHandover makes the first update that sets the tenant's handover mark fail.
func (f *fixture) failHandover(tenant string) {
	ctx := context.Background()
	name := fmt.Sprintf("fail_handover_%d", time.Now().UnixNano())
	// Leftovers would fail the runtime's privilege check in other packages.
	undo := func(q string) {
		f.t.Cleanup(func() {
			if _, err := f.admin.Exec(ctx, q); err != nil {
				f.t.Errorf("%s: %v", q, err)
			}
		})
	}
	must(f.t, f.exec("CREATE SEQUENCE public."+name+"_seq"))
	undo("DROP SEQUENCE public." + name + "_seq")
	must(f.t, f.exec(fmt.Sprintf(`CREATE FUNCTION public.%s() RETURNS trigger LANGUAGE plpgsql SECURITY DEFINER AS $$ BEGIN IF nextval('public.%s_seq')=1 THEN RAISE EXCEPTION 'injected failure'; END IF; RETURN NEW; END $$`, name, name)))
	undo("DROP FUNCTION public." + name)
	must(f.t, f.exec(fmt.Sprintf(`CREATE TRIGGER %s BEFORE UPDATE ON sc_flow.email_outbox FOR EACH ROW WHEN (OLD.tenant_id='%s' AND OLD.handed_at IS NULL AND NEW.handed_at IS NOT NULL) EXECUTE FUNCTION public.%s()`, name, tenant, name)))
	undo("DROP TRIGGER " + name + " ON sc_flow.email_outbox")
}

// A database error while authorizing is not a refusal: nothing is sent, and
// the row is tried again once its lease ran out.
func TestLevelReadErrorKeepsMail(t *testing.T) {
	f := newFixture(t)
	tenant := f.tenant("a")
	id := f.insert(tenant, row{messageID: "<keep@x>"})
	f.failHandover(tenant)
	w := f.worker("w")
	if did, err := w.RunOnce(t.Context()); !did || err == nil {
		t.Fatalf("did=%v err=%v", did, err)
	}
	if s := f.get(tenant, id); s.State != "sending" || !s.HasMessage || len(f.sender.ids()) != 0 || f.handed(tenant, id) != nil {
		t.Fatalf("row %+v, sent %v, handed %v", s, f.sender.ids(), f.handed(tenant, id))
	}
	f.now = f.now.Add(w.leaseDuration())
	if n := f.drain(w); n != 1 || len(f.sender.ids()) != 1 {
		t.Fatalf("handled %d rows, sent %v", n, f.sender.ids())
	}
	if s := f.get(tenant, id); s.State != "sent" {
		t.Fatalf("row %+v", s)
	}
}

// The handover mark is committed before the transport gets the message, and a
// row taken again starts without the old one.
func TestHandedAt(t *testing.T) {
	f := newFixture(t)
	tenant := f.tenant("a")
	id := f.insert(tenant, row{messageID: "<h@x>"})
	var seen *time.Time
	f.sender.hook = func(context.Context, mail.Message) { seen = f.handed(tenant, id) }
	f.sender.fail = func(mail.Message) error { return errors.New("no") }
	w := f.worker("w")
	f.drain(w)
	if seen == nil || !seen.Equal(f.now) {
		t.Fatalf("handed_at during the send is %v, want %v", seen, f.now)
	}
	f.now = f.now.Add(time.Hour)
	c, did, err := w.claim(t.Context(), tenant, "w:2")
	must(t, err)
	if !did || c == nil || f.handed(tenant, id) != nil {
		t.Fatalf("did=%v claimed=%v handed=%v", did, c, f.handed(tenant, id))
	}
}

// A worker whose lease was taken over, or ran out, sends nothing.
func TestHandedAtLostLease(t *testing.T) {
	for _, tc := range []struct {
		name string
		lose func(f *fixture, w *Worker, tenant string)
	}{
		{"taken over", func(f *fixture, _ *Worker, tenant string) {
			_, err := f.admin.Exec(f.t.Context(), "UPDATE sc_flow.email_outbox SET lease_owner='other:1' WHERE tenant_id=$1", tenant)
			must(f.t, err)
		}},
		{"ran out", func(f *fixture, w *Worker, _ string) { f.now = f.now.Add(w.leaseDuration()) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			tenant := f.tenant("a")
			id := f.insert(tenant, row{messageID: "<lost@x>"})
			w := f.worker("w")
			c, did, err := w.claim(t.Context(), tenant, "w:1")
			must(t, err)
			if !did || c == nil {
				t.Fatal("nothing claimed")
			}
			tc.lose(f, w, tenant)
			must(t, w.deliver(t.Context(), tenant, "w:1", c))
			if s := f.get(tenant, id); len(f.sender.ids()) != 0 || s.State != "sending" || f.handed(tenant, id) != nil {
				t.Fatalf("sent %v, row %+v, handed %v", f.sender.ids(), s, f.handed(tenant, id))
			}
		})
	}
}

// A kind without a class is refused at every level.
func TestUnknownKindIsBlocked(t *testing.T) {
	f := newFixture(t)
	tenant := f.tenant("a")
	if _, err := f.worker("w").authorize(t.Context(), tenant, "w:1", &claimed{id: "x", kind: "digest"}); !errors.Is(err, gate.ErrBlocked) {
		t.Fatal(err)
	}
}
