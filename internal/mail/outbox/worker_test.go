package outbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/mail"
	"salescompel/internal/migration"
	"salescompel/internal/recordid"
)

const defID = "300000000000071AAA"

// fakeSender records messages and fails the ones a test picks.
type fakeSender struct {
	mu    sync.Mutex
	sent  []mail.Message
	fail  func(mail.Message) error
	panic bool
	hook  func(context.Context, mail.Message) // runs first in Send
}

func (s *fakeSender) Enabled() bool { return true }
func (s *fakeSender) Send(ctx context.Context, m mail.Message) error {
	if s.hook != nil {
		s.hook(ctx, m)
	}
	if s.panic {
		panic("sender bug")
	}
	if s.fail != nil {
		if err := s.fail(m); err != nil {
			return err
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sent = append(s.sent, m)
	return nil
}
func (s *fakeSender) ids() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for _, m := range s.sent {
		out = append(out, m.MessageID)
	}
	return out
}

type fixture struct {
	t       *testing.T
	admin   *pgxpool.Pool
	runtime *pgxpool.Pool
	now     time.Time
	prefix  string
	sender  *fakeSender
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func newFixture(t *testing.T) *fixture {
	ctx := t.Context()
	admin, err := pgxpool.New(ctx, os.Getenv("TEST_DATABASE_URL"))
	must(t, err)
	t.Cleanup(admin.Close)
	must(t, migration.Up(ctx, admin))
	runtime, err := pgxpool.New(ctx, os.Getenv("TEST_RECORDS_URL"))
	must(t, err)
	t.Cleanup(runtime.Close)
	return &fixture{t: t, admin: admin, runtime: runtime, now: time.Date(2040, 1, 1, 0, 0, 0, 0, time.UTC),
		prefix: fmt.Sprintf("outbox-%d-", time.Now().UnixNano()), sender: &fakeSender{}}
}

func (f *fixture) tenant(name string) string {
	id := f.prefix + name
	_, err := f.admin.Exec(f.t.Context(), "INSERT INTO tenants(id) VALUES($1)", id)
	must(f.t, err)
	f.level(id, "all")
	_, err = f.admin.Exec(f.t.Context(), "INSERT INTO sc_catalog.flow_definitions(tenant_id,id,api_name) VALUES($1,$2,'Mailer')", id, defID)
	must(f.t, err)
	f.t.Cleanup(func() {
		_, e := f.admin.Exec(context.Background(), "DELETE FROM tenants WHERE id=$1", id)
		must(f.t, e)
	})
	return id
}

func (f *fixture) worker(name string) *Worker {
	return &Worker{Pool: f.runtime, Sender: f.sender, Name: name, Now: func() time.Time { return f.now }, TenantScope: f.prefix}
}

type row struct {
	kind, state    string
	attempts       int
	due            time.Time
	leaseUntil     *time.Time
	updated        time.Time
	messageID, rcp string
	message        *string
}

func (f *fixture) insert(tenant string, r row) string {
	id, err := recordid.New("0EO")
	must(f.t, err)
	if r.kind == "" {
		r.kind = "action"
	}
	if r.state == "" {
		r.state = "pending"
	}
	if r.due.IsZero() {
		r.due = f.now
	}
	if r.updated.IsZero() {
		r.updated = f.now
	}
	var msg any
	if r.message != nil {
		msg = *r.message
	} else if r.messageID != "" {
		rcp := r.rcp
		if rcp == "" {
			rcp = "someone@example.invalid"
		}
		b, err := json.Marshal(mail.Message{FromName: "Flow", FromAddress: "flow@example.invalid", To: []string{rcp}, Subject: "Hi", Text: "Body", MessageID: r.messageID})
		must(f.t, err)
		msg = string(b)
	}
	_, err = f.admin.Exec(f.t.Context(), `INSERT INTO sc_flow.email_outbox(tenant_id,id,kind,message,recipients,definition_id,version_id,version_number,flow_name,element,element_kind,record_id,run_as,interview_guid,state,attempts,due_at,lease_owner,lease_until,created_at,updated_at)
 VALUES($1,$2,$3,$4::jsonb,1,$5,'301000000000071AAA',3,'Mailer','Send','actionCalls','001000000000071AAA','005000000000071AAA','guid-1',$6,$7,$8,CASE WHEN $9::timestamptz IS NULL THEN NULL ELSE 'dead:1' END,$9,$10,$10)`,
		tenant, id, r.kind, msg, defID, r.state, r.attempts, r.due, r.leaseUntil, r.updated)
	must(f.t, err)
	return id
}

type state struct {
	State, LastError string
	Attempts         int
	Due              time.Time
	HasMessage       bool
}

func (f *fixture) get(tenant, id string) state {
	var s state
	err := f.admin.QueryRow(f.t.Context(), "SELECT state,coalesce(last_error,''),attempts,due_at,message IS NOT NULL FROM sc_flow.email_outbox WHERE tenant_id=$1 AND id=$2", tenant, id).
		Scan(&s.State, &s.LastError, &s.Attempts, &s.Due, &s.HasMessage)
	if errors.Is(err, pgx.ErrNoRows) {
		return state{State: "gone"}
	}
	must(f.t, err)
	return s
}

func (f *fixture) logs(tenant string) []string {
	rows, err := f.admin.Query(f.t.Context(), "SELECT source||'|'||code||'|'||message||'|'||flow_name||'|'||element||'|'||interview_guid||'|'||version_number||'|'||coalesce(record_id,'')||'|'||run_as FROM sc_flow.interview_failures WHERE tenant_id=$1 ORDER BY id", tenant)
	must(f.t, err)
	out, err := pgx.CollectRows(rows, pgx.RowTo[string])
	must(f.t, err)
	return out
}

func (f *fixture) drain(w *Worker) int {
	n := 0
	for {
		did, err := w.RunOnce(f.t.Context())
		must(f.t, err)
		if !did {
			return n
		}
		n++
	}
}

func TestOutboxSends(t *testing.T) {
	f := newFixture(t)
	tenant := f.tenant("a")
	id := f.insert(tenant, row{messageID: "<one@x>"})
	if n := f.drain(f.worker("w")); n != 1 {
		t.Fatalf("handled %d rows", n)
	}
	if got := f.sender.ids(); len(got) != 1 || got[0] != "<one@x>" {
		t.Fatalf("sent %v", got)
	}
	s := f.get(tenant, id)
	if s.State != "sent" || s.HasMessage || s.Attempts != 1 {
		t.Fatalf("row %+v", s)
	}
	f.insert(tenant, row{messageID: "<later@x>", due: f.now.Add(time.Hour)})
	if f.drain(f.worker("w")) != 0 {
		t.Fatal("a row that is not due was sent")
	}
}

func TestOutboxIgnoresUncommitted(t *testing.T) {
	f := newFixture(t)
	tenant := f.tenant("a")
	ctx := t.Context()
	tx, err := f.admin.Begin(ctx)
	must(t, err)
	defer tx.Rollback(context.Background())
	_, err = tx.Exec(ctx, `INSERT INTO sc_flow.email_outbox(tenant_id,id,kind,message,recipients,due_at) VALUES($1,'0EO000000000071AAA','action',$2::jsonb,1,$3)`,
		tenant, `{"FromAddress":"flow@example.invalid","To":["a@example.invalid"],"MessageID":"<u@x>"}`, f.now)
	must(t, err)
	w := f.worker("w")
	if f.drain(w) != 0 || len(f.sender.ids()) != 0 {
		t.Fatal("an uncommitted row was sent")
	}
	must(t, tx.Commit(ctx))
	if f.drain(w) != 1 || len(f.sender.ids()) != 1 {
		t.Fatalf("committed row not sent: %v", f.sender.ids())
	}
}

func TestOutboxTwoWorkersSendOnce(t *testing.T) {
	f := newFixture(t)
	tenant := f.tenant("a")
	want := map[string]bool{}
	for i := range 12 {
		id := fmt.Sprintf("<m%d@x>", i)
		want[id] = true
		f.insert(tenant, row{messageID: id})
	}
	var wg sync.WaitGroup
	for _, name := range []string{"w1", "w2"} {
		w := f.worker(name)
		wg.Go(func() {
			for {
				did, err := w.RunOnce(context.Background())
				if err != nil {
					t.Error(err)
					return
				}
				if !did {
					return
				}
			}
		})
	}
	wg.Wait()
	got := f.sender.ids()
	if len(got) != len(want) {
		t.Fatalf("sent %d messages, want %d: %v", len(got), len(want), got)
	}
	seen := map[string]bool{}
	for _, id := range got {
		if seen[id] || !want[id] {
			t.Fatalf("message %s sent twice or unknown", id)
		}
		seen[id] = true
	}
}

func TestOutboxRetriesThenFails(t *testing.T) {
	f := newFixture(t)
	tenant := f.tenant("a")
	f.sender.fail = func(m mail.Message) error { return errors.New("dial smtp.secret.example: refused for " + m.To[0]) }
	id := f.insert(tenant, row{messageID: "<r@x>", rcp: "victim@example.invalid"})
	w := f.worker("w")
	delays := []time.Duration{time.Minute, 5 * time.Minute, 15 * time.Minute, 40 * time.Minute}
	for i, d := range delays {
		if f.drain(w) != 1 {
			t.Fatalf("attempt %d did not run", i+1)
		}
		s := f.get(tenant, id)
		if s.State != "pending" || s.Attempts != i+1 || !s.Due.Equal(f.now.Add(d)) {
			t.Fatalf("after attempt %d: %+v, now %v", i+1, s, f.now)
		}
		if len(f.logs(tenant)) != 0 {
			t.Fatal("run log written before the last attempt")
		}
		f.now = f.now.Add(d - time.Second)
		if f.drain(w) != 0 {
			t.Fatalf("row retried before its due time after attempt %d", i+1)
		}
		f.now = f.now.Add(time.Second)
	}
	if f.drain(w) != 1 {
		t.Fatal("fifth attempt did not run")
	}
	s := f.get(tenant, id)
	if s.State != "failed" || s.Attempts != 5 || s.LastError != "unknown failure" {
		t.Fatalf("final row %+v", s)
	}
	f.now = f.now.Add(24 * time.Hour)
	if f.drain(w) != 0 {
		t.Fatal("a failed row was tried again")
	}
	logs := f.logs(tenant)
	want := "email-delivery|UNKNOWN_EXCEPTION|The email could not be sent: unknown failure|Mailer|Send|guid-1|3|001000000000071AAA|005000000000071AAA"
	if len(logs) != 1 || logs[0] != want {
		t.Fatalf("run log %q", logs)
	}
	for _, text := range append(logs, s.LastError) {
		if strings.Contains(text, "victim") || strings.Contains(text, "secret") {
			t.Fatalf("leaked detail: %s", text)
		}
	}
	// An error mail that fails is not logged in the run log.
	e := f.insert(tenant, row{kind: "error", messageID: "<e@x>", attempts: 4})
	f.drain(w)
	if s := f.get(tenant, e); s.State != "failed" || len(f.logs(tenant)) != 1 {
		t.Fatalf("error row %+v, logs %q", s, f.logs(tenant))
	}
}

func TestOutboxBadMessageFailsAtOnce(t *testing.T) {
	f := newFixture(t)
	tenant := f.tenant("a")
	garbage, invalid := "[1,2]", `{"FromAddress":"flow@example.invalid","MessageID":"<i@x>"}`
	a := f.insert(tenant, row{message: &garbage})
	b := f.insert(tenant, row{message: &invalid})
	f.drain(f.worker("w"))
	for _, id := range []string{a, b} {
		if s := f.get(tenant, id); s.State != "failed" || s.LastError != "invalid message" {
			t.Fatalf("row %+v", s)
		}
	}
	if len(f.sender.ids()) != 0 || len(f.logs(tenant)) != 2 {
		t.Fatalf("sent %v, logs %q", f.sender.ids(), f.logs(tenant))
	}
}

func TestOutboxSenderPanicFailsAttempt(t *testing.T) {
	f := newFixture(t)
	tenant := f.tenant("a")
	f.sender.panic = true
	id := f.insert(tenant, row{messageID: "<p@x>"})
	f.drain(f.worker("w"))
	if s := f.get(tenant, id); s.State != "pending" || s.Attempts != 1 || s.LastError != "unknown failure" {
		t.Fatalf("row %+v", s)
	}
}

func TestOutboxReclaimKeepsMessageID(t *testing.T) {
	f := newFixture(t)
	tenant := f.tenant("a")
	expired := f.now.Add(-time.Second)
	live := f.now.Add(time.Minute)
	a := f.insert(tenant, row{state: "sending", leaseUntil: &expired, messageID: "<keep@x>"})
	held := f.insert(tenant, row{state: "sending", leaseUntil: &live, messageID: "<held@x>"})
	last := f.insert(tenant, row{state: "sending", attempts: 4, leaseUntil: &expired, messageID: "<last@x>"})
	f.drain(f.worker("w"))
	if got := f.sender.ids(); len(got) != 1 || got[0] != "<keep@x>" {
		t.Fatalf("sent %v", got)
	}
	if s := f.get(tenant, a); s.State != "sent" || s.Attempts != 2 {
		t.Fatalf("reclaimed row %+v", s)
	}
	if s := f.get(tenant, held); s.State != "sending" || s.Attempts != 0 {
		t.Fatalf("held row %+v", s)
	}
	if s := f.get(tenant, last); s.State != "failed" || s.Attempts != 5 {
		t.Fatalf("fifth-attempt row %+v", s)
	}
	if len(f.logs(tenant)) != 1 {
		t.Fatalf("run log %q", f.logs(tenant))
	}
}

func TestOutboxLostLeaseIsNotMarked(t *testing.T) {
	f := newFixture(t)
	tenant := f.tenant("a")
	id := f.insert(tenant, row{messageID: "<l@x>"})
	f.sender.fail = func(mail.Message) error {
		// Another worker took the row over while this send ran.
		_, err := f.admin.Exec(context.Background(), "UPDATE sc_flow.email_outbox SET lease_owner='other:1',attempts=3 WHERE tenant_id=$1 AND id=$2", tenant, id)
		must(t, err)
		return errors.New("boom")
	}
	f.drain(f.worker("w"))
	if s := f.get(tenant, id); s.State != "sending" || s.Attempts != 3 {
		t.Fatalf("row %+v", s)
	}
}

func TestOutboxPrune(t *testing.T) {
	f := newFixture(t)
	tenant := f.tenant("a")
	old := f.insert(tenant, row{state: "sent", updated: f.now.Add(-25 * time.Hour)})
	fresh := f.insert(tenant, row{state: "sent", updated: f.now.Add(-23 * time.Hour)})
	dead := f.insert(tenant, row{state: "failed", updated: f.now.Add(-31 * 24 * time.Hour)})
	recent := f.insert(tenant, row{state: "failed", updated: f.now.Add(-29 * 24 * time.Hour)})
	w := f.worker("w")
	f.drain(w)
	for id, want := range map[string]string{old: "gone", fresh: "sent", dead: "gone", recent: "failed"} {
		if got := f.get(tenant, id).State; got != want {
			t.Fatalf("row %s is %s, want %s", id, got, want)
		}
	}
	// Pruning runs at most once an hour per tenant.
	f.now = f.now.Add(30 * time.Minute)
	again := f.insert(tenant, row{state: "sent", updated: f.now.Add(-48 * time.Hour)})
	f.drain(w)
	if f.get(tenant, again).State != "sent" {
		t.Fatal("pruned twice within an hour")
	}
	f.now = f.now.Add(31 * time.Minute)
	f.drain(w)
	if f.get(tenant, again).State != "gone" || f.get(tenant, fresh).State != "gone" {
		t.Fatal("rows past 24 hours were kept")
	}
}

func TestOutboxTenantRotation(t *testing.T) {
	f := newFixture(t)
	a, b := f.tenant("a"), f.tenant("b")
	f.sender.fail = func(m mail.Message) error {
		if strings.HasPrefix(m.MessageID, "<bad") {
			return errors.New("refused")
		}
		return nil
	}
	f.insert(a, row{messageID: "<bad1@x>"})
	f.insert(a, row{messageID: "<bad2@x>", due: f.now.Add(time.Second)})
	f.now = f.now.Add(time.Second)
	good := f.insert(b, row{messageID: "<good@x>"})
	w := f.worker("w")
	for range 2 {
		if did, err := w.RunOnce(t.Context()); err != nil || !did {
			t.Fatalf("did=%v err=%v", did, err)
		}
	}
	if s := f.get(b, good); s.State != "sent" {
		t.Fatalf("second tenant starved: %+v", s)
	}
}

func TestOutboxRunStopsOnCancel(t *testing.T) {
	f := newFixture(t)
	tenant := f.tenant("a")
	id := f.insert(tenant, row{messageID: "<c@x>"})
	ctx, cancel := context.WithCancel(t.Context())
	started := make(chan struct{})
	blocked := &blockingSender{started: started}
	w := f.worker("w")
	w.Sender = blocked
	w.Poll = 10 * time.Millisecond
	done := make(chan error, 1)
	go func() { done <- w.Run(ctx) }()
	<-started
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("Run returned %v", err)
	}
	// The interrupted send keeps its lease: the row is reclaimed later.
	if s := f.get(tenant, id); s.State != "sending" || s.Attempts != 0 {
		t.Fatalf("row %+v", s)
	}
}

type blockingSender struct{ started chan struct{} }

func (s *blockingSender) Enabled() bool { return true }
func (s *blockingSender) Send(ctx context.Context, _ mail.Message) error {
	close(s.started)
	<-ctx.Done()
	return ctx.Err()
}
