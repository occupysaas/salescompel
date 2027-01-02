package outbound

import (
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"salescompel/internal/records"
)

// begin opens a claim transaction of a tenant, on the records login.
func (f *fixture) begin(tenant string) pgx.Tx {
	f.t.Helper()
	tx, err := f.runtime.Begin(f.t.Context())
	must(f.t, err)
	f.t.Cleanup(func() { _ = tx.Rollback(f.t.Context()) })
	_, err = tx.Exec(f.t.Context(), "SELECT set_config('salescompel.tenant_id',$1,true)", tenant)
	must(f.t, err)
	return tx
}

func (f *fixture) claim(tx pgx.Tx, tenant, token string) *batch {
	f.t.Helper()
	b, err := claim(f.t.Context(), tx, tenant, token, f.now, defaultLease)
	must(f.t, err)
	return b
}

// Two workers send one delivery once.
func TestClaimOnce(t *testing.T) {
	f := newFixture(t)
	id := f.queue(f.tenant, f.message(f.tenant, "Sent", f.url), newID(t, "001"), 0, 0)
	var wg sync.WaitGroup
	for _, name := range []string{"one", "two"} {
		wg.Go(func() {
			if _, err := f.worker(name).RunOnce(t.Context()); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if n := len(f.got()); n != 1 {
		t.Errorf("%d requests", n)
	}
	f.want("sent", id, row{})
}

// While one call of a message is under way no other starts, also when both
// claims are open at once or the second one got its lock with an older snapshot.
func TestOneCallPerMessage(t *testing.T) {
	f := newFixture(t)
	message := f.message(f.tenant, "Sent", f.url)
	f.queue(f.tenant, message, newID(t, "001"), 0, 0)
	first, second := f.begin(f.tenant), f.begin(f.tenant)
	if b := f.claim(first, f.tenant, "one"); b == nil || len(b.deliveries) != 1 {
		t.Fatalf("%+v", b)
	}
	f.queue(f.tenant, message, newID(t, "001"), 0, 0)
	if b := f.claim(second, f.tenant, "two"); b != nil {
		t.Fatalf("a claim beside an open one: %+v", b)
	}
	must(t, first.Commit(t.Context()))
	if b := f.claim(second, f.tenant, "two"); b != nil {
		t.Fatalf("a claim beside a live lease: %+v", b)
	}
	// The statement after the lock checks by itself.
	b := &batch{message: message, leaseEnd: f.now.Add(defaultLease)}
	must(t, leaseRows(t.Context(), second, f.tenant, "two", b, f.now))
	if len(b.deliveries) != 0 {
		t.Fatalf("leased %+v", b.deliveries)
	}
}

// A save that queued the message and is still open neither hides the message
// from a claim nor waits for one.
func TestOpenSaveHidesNoMessage(t *testing.T) {
	f := newFixture(t)
	message := f.message(f.tenant, "Sent", f.url)
	id := f.queue(f.tenant, message, newID(t, "001"), 0, 0)
	insert := func(tx pgx.Tx) {
		t.Helper()
		_, err := tx.Exec(t.Context(), "INSERT INTO sc_flow.outbound_deliveries(tenant_id,id,message_id,record_id,due_at,expires_at) VALUES($1,$2,$3,$4,$5,$6)",
			f.tenant, newID(t, "04l"), message, newID(t, "001"), f.now, f.now.Add(records.OutboundLifetime))
		must(t, err)
	}
	save := f.begin(f.tenant)
	insert(save)
	tx := f.begin(f.tenant)
	if b := f.claim(tx, f.tenant, "one"); b == nil || len(b.deliveries) != 1 || b.deliveries[0].id != id {
		t.Fatalf("%+v", b)
	}
	other := f.begin(f.tenant)
	_, err := other.Exec(t.Context(), "SET LOCAL lock_timeout='20s'") // Only a wait for the claim would reach it.
	must(t, err)
	insert(other)
	must(t, save.Commit(t.Context()))
	must(t, other.Commit(t.Context()))
	must(t, tx.Commit(t.Context()))
}

// A message that is off keeps its deliveries and holds up no other message.
func TestOffMessageBlocksNone(t *testing.T) {
	f := newFixture(t)
	off := f.message(f.tenant, "Off", f.url+"/off")
	f.exec("UPDATE sc_flow.outbound_messages SET sending=false WHERE tenant_id=$1 AND id=$2", off)
	kept := f.queue(f.tenant, off, newID(t, "001"), time.Hour, 0)
	sent := f.queue(f.tenant, f.message(f.tenant, "On", f.url+"/on"), newID(t, "001"), 0, 0)
	f.run(true)
	f.run(false)
	if r := f.oneRequest(); r.path != "/on" {
		t.Errorf("called %s", r.path)
	}
	f.want("on", sent, row{})
	f.want("off", kept, row{State: "pending", Due: -time.Hour})
	f.now = f.now.Add(records.OutboundLifetime)
	f.run(false)
	f.want("off, expired", kept, row{State: "failed", Due: -time.Hour - records.OutboundLifetime})
}

// A message whose endpoint doesn't answer rests, and its backlog then comes
// after what other messages have had due meanwhile.
func TestSilentEndpointLetsOthersGo(t *testing.T) {
	f := newFixture(t)
	silent := f.message(f.tenant, "Silent", f.url+"/silent")
	f.queue(f.tenant, silent, newID(t, "001"), 2*time.Hour, 1)
	waiting := f.queue(f.tenant, silent, newID(t, "001"), time.Hour, 0) // Another batch.
	f.respond(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/silent" {
			panic(http.ErrAbortHandler) // Ends the connection without an answer.
		}
		_, _ = w.Write([]byte(acked))
	})
	f.run(true)
	f.run(false) // The second batch is due, but the message rests.
	f.want("the backlog", waiting, row{State: "pending", Due: -time.Hour})
	f.got()
	healthy := f.message(f.tenant, "Healthy", f.url+"/healthy")
	sent := f.queue(f.tenant, healthy, newID(t, "001"), 0, 0)
	f.now = f.now.Add(messageRest)
	f.run(true)
	f.want("healthy", sent, row{})
	if r := f.oneRequest(); r.path != "/healthy" {
		t.Errorf("called %s first", r.path)
	}
	f.respond(nil)
	f.run(true)
	f.want("the backlog after the rest", waiting, row{})
	var rests bool
	must(t, f.admin.QueryRow(t.Context(), "SELECT rest_until IS NOT NULL FROM sc_flow.outbound_messages WHERE id=$1", silent).Scan(&rests))
	if rests {
		t.Error("the message still rests after an acknowledgment")
	}
}

// claimed leases the tenant's next batch for token.
func (f *fixture) claimed(token string) *batch {
	f.t.Helper()
	tx := f.begin(f.tenant)
	b := f.claim(tx, f.tenant, token)
	if b == nil {
		f.t.Fatal("nothing to claim")
	}
	must(f.t, tx.Commit(f.t.Context()))
	return b
}

// The renewal reads the clock once it holds the message. A deploy that held the
// message until the lease was over leaves nothing to renew.
func TestRenewReadsClockAfterLock(t *testing.T) {
	f := newFixture(t)
	f.queue(f.tenant, f.message(f.tenant, "Sent", f.url), newID(t, "001"), 0, 0)
	b := f.claimed("one")
	deploy, err := f.admin.Begin(t.Context())
	must(t, err)
	defer deploy.Rollback(t.Context())
	_, err = deploy.Exec(t.Context(), "SELECT FROM sc_flow.outbound_messages WHERE tenant_id=$1 AND id=$2 FOR UPDATE", f.tenant, b.message)
	must(t, err)
	var waited atomic.Bool
	clock := func() time.Time {
		if !waited.Load() {
			t.Error("the clock was read before the lock")
		}
		return f.now.Add(defaultLease)
	}
	tx, done := f.begin(f.tenant), make(chan error, 1)
	var pid int
	must(t, tx.QueryRow(t.Context(), "SELECT pg_backend_pid()").Scan(&pid))
	var until time.Time
	var revision int64
	must(t, f.admin.QueryRow(t.Context(), "SELECT revision FROM sc_catalog.revisions WHERE tenant_id=$1", f.tenant).Scan(&revision))
	go func() {
		var err error
		until, err = renew(t.Context(), tx, f.tenant, "one", b.message, revision, ids(b.deliveries), clock, defaultLease)
		done <- err
	}()
	for blocked := false; !blocked; {
		select {
		case err := <-done:
			t.Fatal("the renewal didn't wait for the message: ", err)
		case <-time.After(10 * time.Millisecond):
		}
		must(t, f.admin.QueryRow(t.Context(), "SELECT cardinality(pg_blocking_pids($1))>0", pid).Scan(&blocked))
	}
	waited.Store(true)
	must(t, deploy.Rollback(t.Context()))
	must(t, <-done)
	if !until.IsZero() {
		t.Errorf("renewed a lease that was over, until %s", until)
	}
}

// A worker that lost its lease changes nothing, before the send or after it.
func TestLeaseLost(t *testing.T) {
	f := newFixture(t)
	message := f.message(f.tenant, "Sent", f.url)
	take := "UPDATE sc_flow.outbound_deliveries SET lease_owner='another' WHERE tenant_id=$1"
	id := f.queue(f.tenant, message, newID(t, "001"), 0, 0)
	f.before = func() { f.exec(take) }
	f.run(true)
	f.want("before the send", id, row{State: "sending", Leased: true})
	if n := len(f.got()); n != 0 {
		t.Errorf("%d requests without a lease", n)
	}
	f.before = nil
	f.exec("DELETE FROM sc_flow.outbound_deliveries WHERE tenant_id=$1")
	for what, status := range map[string]int{"acknowledged": 200, "failed": 500} {
		id = f.queue(f.tenant, message, newID(t, "001"), 0, 0)
		f.respond(func(w http.ResponseWriter, _ *http.Request) {
			if _, err := f.admin.Exec(t.Context(), take, f.tenant); err != nil {
				t.Error(err)
			}
			w.WriteHeader(status)
			_, _ = w.Write([]byte(acked))
		})
		f.run(true)
		f.want(what, id, row{State: "sending", Leased: true})
		f.exec("DELETE FROM sc_flow.outbound_deliveries WHERE tenant_id=$1")
	}
}

// A claim sees its own tenant only, also when it asks for another one.
func TestClaimStaysInTenant(t *testing.T) {
	f := newFixture(t)
	other := f.tenant + "-b"
	f.addTenant(other)
	foreign := f.queue(other, f.message(other, "Sent", f.url), newID(t, "001"), time.Hour, 0)
	own := f.queue(f.tenant, f.message(f.tenant, "Sent", f.url), newID(t, "001"), 0, 0)
	tx := f.begin(f.tenant)
	if b := f.claim(tx, other, "one"); b != nil {
		t.Fatalf("claimed %+v of another tenant", b)
	}
	must(t, expire(t.Context(), tx, other, f.now.Add(records.OutboundLifetime)))
	must(t, prune(t.Context(), tx, other, f.now.Add(failedKeep)))
	if b := f.claim(tx, f.tenant, "one"); b == nil || len(b.deliveries) != 1 || b.deliveries[0].id != own {
		t.Fatalf("%+v", b)
	}
	must(t, tx.Commit(t.Context()))
	f.want("the other tenant's", foreign, row{State: "pending", Due: -time.Hour})
}

// The database computes the same wait after a lost lease as Backoff.
func TestLostLeaseBacksOff(t *testing.T) {
	f := newFixture(t)
	message := f.message(f.tenant, "Sent", f.url)
	rows := make([]string, 11)
	for attempts := range rows {
		rows[attempts] = f.queue(f.tenant, message, newID(t, "001"), 0, attempts)
	}
	f.exec("UPDATE sc_flow.outbound_deliveries SET state='sending',lease_owner='gone',lease_until=$2 WHERE tenant_id=$1", f.now)
	f.run(false)
	for attempts, id := range rows {
		f.want("a lost lease", id, row{State: "pending", Attempts: attempts + 1, Error: ErrorInterrupted, Due: Backoff(attempts + 1)})
	}
}
