package interviews

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/contract"
	"salescompel/internal/flow"
	"salescompel/internal/flow/run"
	"salescompel/internal/flow/runlog"
	"salescompel/internal/metadata"
	"salescompel/internal/migration"
	"salescompel/internal/policy"
	"salescompel/internal/policy/policytest"
	"salescompel/internal/recordid"
	"salescompel/internal/records"
)

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// fixture is one tenant with the probe screen flow deployed and active.
type fixture struct {
	t         *testing.T
	ctx       context.Context
	root      *pgxpool.Pool
	pool      *pgxpool.Pool
	c         Caller
	perms     policy.Permissions
	xml       string
	failureAt time.Time
}

func setup(t *testing.T) *fixture {
	t.Helper()
	if !flow.SupportsType("Flow", "") {
		flow.RegisterType("Flow", "")
		t.Cleanup(func() { flow.UnregisterType("Flow", "") })
	}
	for _, kind := range []string{"screens", "choices", "dynamicChoiceSets"} {
		if !flow.Supports(kind) {
			flow.Register(kind)
			t.Cleanup(func() { flow.Unregister(kind) })
		}
	}
	ctx := t.Context()
	root, err := pgxpool.New(ctx, os.Getenv("TEST_DATABASE_URL"))
	check(t, err)
	t.Cleanup(root.Close)
	pool, err := pgxpool.New(ctx, os.Getenv("TEST_RECORDS_URL"))
	check(t, err)
	t.Cleanup(pool.Close)
	check(t, migration.Up(ctx, root))
	user, err := recordid.New("005")
	check(t, err)
	raw, err := os.ReadFile("../testdata/screens/v1/P72_Probe.flow-meta.xml")
	check(t, err)
	f := &fixture{t: t, ctx: ctx, root: root, pool: pool, perms: policytest.Admin(), xml: string(raw),
		c: Caller{Tenant: "interviews-" + user, User: user, Now: time.Date(2026, 12, 19, 12, 0, 0, 0, time.UTC)}}
	f.owner(func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "INSERT INTO tenants(id) VALUES($1)", f.c.Tenant); err != nil {
			return err
		}
		if _, err := metadata.SeedTenant(ctx, tx, f.c.Tenant); err != nil {
			return err
		}
		catalog, err := metadata.Load(ctx, tx, f.c.Tenant)
		f.c.Catalog = &catalog
		return err
	})
	f.addUser(user)
	t.Cleanup(func() {
		_, err := root.Exec(context.Background(), "DELETE FROM tenants WHERE id=$1", f.c.Tenant)
		check(t, err)
	})
	f.deploy(f.xml)
	return f
}

func (f *fixture) addUser(id string) {
	f.owner(func(tx pgx.Tx) error {
		_, err := tx.Exec(f.ctx, `INSERT INTO public.users(id,tenant_id,username,username_canonical,password_hash,role)
 VALUES($1,$2,$3,$3,'','restricted')`, id, f.c.Tenant, id+"@example.invalid")
		return err
	})
}

// otherUser makes the fixture act as a second user of the same tenant.
func (f *fixture) otherUser() {
	id, err := recordid.New("005")
	check(f.t, err)
	f.addUser(id)
	f.c.User = id
}

func (f *fixture) owner(fn func(pgx.Tx) error) {
	f.t.Helper()
	check(f.t, pgx.BeginFunc(f.ctx, f.root, func(tx pgx.Tx) error {
		if _, err := tx.Exec(f.ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", f.c.Tenant); err != nil {
			return err
		}
		return fn(tx)
	}))
}

// deploy adds the xml as the next version of Probe and activates it.
func (f *fixture) deploy(xml string) int {
	f.t.Helper()
	var n int
	f.owner(func(tx pgx.Tx) error {
		var err error
		n, _, err = flow.AddVersion(f.ctx, tx, "Probe", []byte(xml), f.c.User)
		if err != nil {
			return err
		}
		report, err := flow.Activate(f.ctx, tx, "Probe", n)
		if err == nil && !report.Supported {
			err = fmt.Errorf("activate: %+v", report)
		}
		return err
	})
	return n
}

// request is what one HTTP request would hold.
type request struct {
	ctx context.Context
	rtx *records.Tx
	tx  pgx.Tx
	c   Caller
}
type action func(request) (Run, error)

// request runs fn in one transaction as the fixture's user, then logs the
// failures it reported, as the HTTP layer will. An error rolls everything back.
func (f *fixture) request(fn action) (Run, error) {
	ex, err := policy.ForAPI(policy.Principal{Tenant: f.c.Tenant, User: f.c.User, Perms: f.perms}, "65.0")
	if err != nil {
		return Run{}, err
	}
	sink := &records.Outcomes{}
	ctx := records.WithOutcomes(f.ctx, sink)
	var r Run
	err = records.WithTenantTx(ctx, f.pool, ex, func(tx pgx.Tx) error {
		var err error
		r, err = fn(request{ctx, records.Bind(tx, ex, *f.c.Catalog), tx, f.c})
		if err != nil {
			return err
		}
		return runlog.Insert(ctx, tx, f.c.Tenant, sink.Failures(), nil)
	})
	return r, err
}

func (f *fixture) do(fn action) Run {
	f.t.Helper()
	r, err := f.request(fn)
	check(f.t, err)
	return r
}

var next1 = map[string]json.RawMessage{"Txt": []byte(`"Account"`), "Check": []byte("false")}

func start(key string) action {
	return func(q request) (Run, error) { return Start(q.ctx, q.rtx, q.tx, q.c, "Probe", key, nil) }
}
func get(r Run) action {
	return func(q request) (Run, error) { return Get(q.ctx, q.rtx, q.tx, q.c, r.ID) }
}
func next(r Run) action {
	return func(q request) (Run, error) { return Next(q.ctx, q.rtx, q.tx, q.c, r.ID, r.Revision, next1) }
}
func previous(r Run) action {
	return func(q request) (Run, error) { return Previous(q.ctx, q.rtx, q.tx, q.c, r.ID, r.Revision, nil) }
}
func pause(r Run) action {
	return func(q request) (Run, error) {
		return Pause(q.ctx, q.rtx, q.tx, q.c, r.ID, r.Revision, map[string]json.RawMessage{"Num": []byte("12")}, "draft")
	}
}
func resume(r Run) action {
	return func(q request) (Run, error) { return Resume(q.ctx, q.rtx, q.tx, q.c, r.ID, r.Revision) }
}
func discard(r Run) action {
	return func(q request) (Run, error) { return Run{}, Discard(q.ctx, q.tx, q.c, r.ID) }
}

func (f *fixture) count(table string, want int) {
	f.t.Helper()
	var n int
	check(f.t, f.root.QueryRow(f.ctx, "SELECT count(*) FROM "+table+" WHERE tenant_id=$1", f.c.Tenant).Scan(&n))
	if n != want {
		f.t.Fatalf("%s has %d rows, want %d", table, n, want)
	}
}
func (f *fixture) accounts(want int) { f.t.Helper(); f.count("public.accounts", want) }
func (f *fixture) failures(want int) { f.t.Helper(); f.count("sc_flow.interview_failures", want) }

// absent checks that every function finds no run.
func (f *fixture) absent(r Run) {
	f.t.Helper()
	for i, fn := range []action{get(r), next(r), previous(r), pause(r), resume(r), discard(r)} {
		if _, err := f.request(fn); !errors.Is(err, ErrNotFound) {
			f.t.Fatalf("operation %d: %v", i, err)
		}
	}
}

func (f *fixture) paused() []Run {
	f.t.Helper()
	var rows []Run
	f.do(func(q request) (Run, error) {
		var err error
		rows, err = Paused(q.ctx, q.tx, q.c)
		return Run{}, err
	})
	return rows
}

// race runs fn in two transactions that both open before either calls it.
func (f *fixture) race(fn action) ([2]Run, [2]error) {
	var rs [2]Run
	var errs [2]error
	ready, begin, done := make(chan struct{}, 2), make(chan struct{}), make(chan struct{}, 2)
	for j := range 2 {
		go func() {
			rs[j], errs[j] = f.request(func(q request) (Run, error) {
				ready <- struct{}{}
				<-begin
				return fn(q)
			})
			done <- struct{}{}
		}()
	}
	finished := 0
	for opened := 0; opened+finished < 2; {
		select {
		case <-ready:
			opened++
		case <-done:
			finished++ // a request that failed before calling fn
		}
	}
	close(begin)
	for ; finished < 2; finished++ {
		<-done
	}
	return rs, errs
}

// startAtCreate is the probe flow starting at the Account create, with a fixed name.
func (f *fixture) startAtCreate() string {
	xml := strings.Replace(f.xml, "<targetReference>S1</targetReference></connector></start>", "<targetReference>Make</targetReference></connector></start>", 1)
	return strings.Replace(xml, "<elementReference>Txt</elementReference>", "<stringValue>Account</stringValue>", 1)
}

func invalid(t *testing.T, err error) {
	t.Helper()
	var e *contract.APIError
	if !errors.As(err, &e) || e.Code != "INVALID_INPUT" {
		t.Fatalf("want INVALID_INPUT, got %v", err)
	}
}

func TestScreenStartRequestID(t *testing.T) {
	f := setup(t)
	f.deploy(f.startAtCreate())
	rs, errs := f.race(start("same"))
	for _, err := range errs {
		check(t, err)
	}
	if rs[0].ID != rs[1].ID || rs[0].Screen.Name != "S2" || rs[0].Revision != 1 {
		t.Fatal(rs)
	}
	f.accounts(1)
	again := f.do(start("same"))
	if again.ID != rs[0].ID || again.Screen.Name != "S2" {
		t.Fatal(again)
	}
	f.accounts(1)
	f.count("sc_flow.interviews", 1)

	f.otherUser()
	if r := f.do(start("same")); r.ID == rs[0].ID {
		t.Fatal("another user's equal id returned the same run")
	}
	f.accounts(2)
	f.count("sc_flow.interviews", 2)
}

func TestScreenStartWithoutScreen(t *testing.T) {
	f := setup(t)
	finishing := strings.Replace(f.startAtCreate(), "<connector><targetReference>S2</targetReference></connector>", "", 1)
	f.deploy(finishing)
	r := f.do(start("quick"))
	if r.Status != "finished" || r.Screen != nil {
		t.Fatal(r)
	}
	f.accounts(1)
	if again := f.do(start("quick")); again.ID != r.ID || again.Status != "finished" {
		t.Fatal(again)
	}
	f.accounts(1)
	f.absent(r)
	f.count("sc_flow.interviews", 1)

	failing := strings.Replace(finishing, "<stringValue>Account</stringValue>", "<stringValue></stringValue>", 1)
	f.deploy(failing)
	bad := f.do(start("broken"))
	if bad.Status != "failed" {
		t.Fatal(bad)
	}
	f.failures(1)
	if again := f.do(start("broken")); again.ID != bad.ID || again.Status != "failed" {
		t.Fatal(again)
	}
	f.failures(1) // the same request id didn't run the flow again
	f.accounts(1)
	var source string
	check(t, f.root.QueryRow(f.ctx, "SELECT source FROM sc_flow.interview_failures WHERE tenant_id=$1", f.c.Tenant).Scan(&source))
	if source != "screen" {
		t.Fatal(source)
	}

	f.c.Now = f.c.Now.Add(23 * time.Hour)
	f.do(func(q request) (Run, error) { return Run{}, Prune(q.ctx, q.tx, q.c.Tenant, q.c.Now) })
	f.count("sc_flow.interviews", 2)
	f.c.Now = f.c.Now.Add(2 * time.Hour)
	f.do(func(q request) (Run, error) { return Run{}, Prune(q.ctx, q.tx, q.c.Tenant, q.c.Now) })
	f.count("sc_flow.interviews", 0)
}

func TestScreenStartRefused(t *testing.T) {
	f := setup(t)
	_, err := f.request(func(q request) (Run, error) {
		return Start(q.ctx, q.rtx, q.tx, q.c, "Probe", "bad", map[string]json.RawMessage{"nope": []byte(`"x"`)})
	})
	invalid(t, err)
	f.count("sc_flow.interviews", 0)
	if _, err := f.request(func(q request) (Run, error) { return Start(q.ctx, q.rtx, q.tx, q.c, "Missing", "k", nil) }); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	_, err = f.request(func(q request) (Run, error) { return Start(q.ctx, q.rtx, q.tx, q.c, "Probe", "", nil) })
	invalid(t, err)
	r := f.do(func(q request) (Run, error) {
		return Start(q.ctx, q.rtx, q.tx, q.c, "Probe", "ok", map[string]json.RawMessage{"recordId": []byte(`"001000000000001AAA"`)})
	})
	if r.RecordID != "001000000000001AAA" || r.FlowName != "Probe" || r.FlowLabel != "P72 Probe" || r.Changed {
		t.Fatal(r)
	}
}

func TestScreenRunOwner(t *testing.T) {
	f := setup(t)
	r := f.do(pause(f.do(start("one"))))
	f.otherUser()
	for _, p := range []policy.Permissions{policytest.StandardUser(f.c.Catalog.Objects), policytest.Admin()} {
		f.perms = p
		f.absent(r)
		if len(f.paused()) != 0 {
			t.Fatal("listed another owner's run")
		}
	}
	f.count("sc_flow.interviews", 1)
}

func TestInterviewsPrune(t *testing.T) {
	f := setup(t)
	running := f.do(start("running"))
	paused := f.do(pause(f.do(start("paused"))))
	resumed := f.do(resume(f.do(pause(f.do(start("resumed"))))))
	base := f.c.Now
	prune := func(d time.Duration) {
		f.c.Now = base.Add(d)
		f.do(func(q request) (Run, error) { return Run{}, Prune(q.ctx, q.tx, q.c.Tenant, q.c.Now) })
	}
	prune(23 * time.Hour)
	f.do(get(running))
	f.do(get(resumed))
	prune(25 * time.Hour)
	f.absent(running)
	back := f.do(get(resumed))
	if back.Status != "paused" || back.ExpiresAt == nil || !back.ExpiresAt.Equal(f.c.Now.Add(90*24*time.Hour)) || back.Revision <= resumed.Revision {
		t.Fatal(back)
	}
	prune(89 * 24 * time.Hour)
	f.do(get(paused))
	prune(91 * 24 * time.Hour)
	f.absent(paused)
	f.do(get(resumed))
	prune(92 * 24 * time.Hour)
	f.absent(resumed)
	f.count("sc_flow.interviews", 0)
}

// The state a step saves is the state the next step loads.
func TestScreenStateRoundTrip(t *testing.T) {
	f := setup(t)
	started := f.do(start("round"))
	moved := f.do(next(started))
	var saved string
	check(t, f.root.QueryRow(f.ctx, "SELECT state FROM sc_flow.interviews WHERE tenant_id=$1 AND id=$2", f.c.Tenant, moved.ID).Scan(&saved))
	if again := f.do(get(moved)); fmt.Sprint(again.Screen) != fmt.Sprint(moved.Screen) || again.Revision != moved.Revision {
		t.Fatalf("reload shows another screen:\n%+v\n%+v", again.Screen, moved.Screen)
	}
	back := f.do(previous(moved))
	if back.Screen.Name != "S1" || back.Revision != moved.Revision+1 || !back.Changed {
		t.Fatal(back)
	}
	for _, field := range back.Screen.Fields {
		if field.Name == "Txt" && field.Value != "Account" {
			t.Fatalf("the answer didn't come back: %+v", field)
		}
	}
	var loaded run.State
	check(t, json.Unmarshal([]byte(saved), &loaded))
	again, err := json.Marshal(loaded)
	check(t, err)
	if string(again) != saved || loaded.Screen != "S2" || !strings.Contains(saved, "Account") {
		t.Fatalf("the saved state isn't what the next step loads:\n%s\n%s", saved, again)
	}
}
