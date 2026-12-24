package load

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"salescompel/internal/bundle"
	"salescompel/internal/dryrun"
)

func readyDry(context.Context) (dryrun.Report, error) {
	return dryrun.Report{Verdict: "ready", Items: []dryrun.Item{}}, nil
}

func noDeploy(context.Context, []byte) ([]LeftOut, error) { return nil, nil }

// runLoader is a loader over in that runs the whole driver, writing its
// reports to a new folder.
func (tt *testTenant) runLoader(in *bundle.Input, opts Options) *Loader {
	tt.t.Helper()
	opts.Tenant = tt.tenant
	if opts.ActingUser == "" {
		opts.ActingUser = tt.login
	}
	if opts.Out == "" {
		opts.Out = tt.t.TempDir()
	}
	l := New(tt.pool, testBinder{tt.pool}, opts)
	l.in = in
	return l
}

func (tt *testTenant) mustRun(l *Loader) Result {
	tt.t.Helper()
	res, err := l.Run(tt.ctx, readyDry, noDeploy)
	if err != nil {
		tt.t.Fatal(err)
	}
	return res
}

func TestPhasesResumeFromRecorded(t *testing.T) {
	tt := newTestTenant(t)
	in, _ := writeCSVs(t, map[string]string{"Account.csv": "Id,Name\n" + sfID("001000000000Ph1") + ",Acme\n"})
	hash, err := InputHash(in, "")
	if err != nil {
		t.Fatal(err)
	}
	org, _ := SourceOrg("", in)
	run, unlock, err := OpenRun(tt.ctx, tt.pool, tt.tenant, hash, org, tt.login, Options{})
	if err != nil {
		t.Fatal(err)
	}
	unlock()
	tt.exec("UPDATE sc_load.runs SET phase='references' WHERE tenant_id=$1 AND id=$2", tt.tenant, run.ID)
	l := tt.runLoader(in, Options{})
	res, err := l.Run(tt.ctx,
		func(context.Context) (dryrun.Report, error) {
			t.Fatal("dry run ran again")
			return dryrun.Report{}, nil
		},
		func(context.Context, []byte) ([]LeftOut, error) { t.Fatal("metadata deployed again"); return nil, nil })
	if err != nil {
		t.Fatal(err)
	}
	if res.Run.ID != run.ID || res.Run.Phase != "complete" || res.Run.State != "complete" || res.Exit != 0 {
		t.Fatalf("result %+v", res.Run)
	}
	if n := tt.count("SELECT count(*) FROM public.accounts WHERE tenant_id=$1"); n != 0 {
		t.Fatalf("records phase ran again: %d accounts", n)
	}
	if n := tt.count("SELECT count(*) FROM sc_load.steps WHERE tenant_id=$1 AND phase IN ('users','records')"); n != 0 {
		t.Fatalf("users or records phase ran again: %d steps", n)
	}
	for _, p := range res.Report.Phases {
		if p.State != "complete" {
			t.Fatalf("phase %+v", p)
		}
	}
}

func TestExitCodes(t *testing.T) {
	clean := map[string]string{"Campaign.csv": "Id,Name\n" + sfID("701000000000Ex1") + ",Fine\n"}
	tt := newTestTenant(t)
	in, _ := writeCSVs(t, clean)
	if res := tt.mustRun(tt.runLoader(in, Options{})); res.Exit != 0 || res.Run.State != "complete" {
		t.Fatalf("clean load exit %d, state %q", res.Exit, res.Run.State)
	}
	tt = newTestTenant(t)
	in, _ = writeCSVs(t, map[string]string{"Campaign.csv": "Id,Name,StartDate\n" +
		sfID("701000000000Ex2") + ",Fine,\n" + sfID("701000000000Ex3") + ",Bad,not-a-date\n"})
	l := tt.runLoader(in, Options{})
	res := tt.mustRun(l)
	if res.Exit != 4 || res.Run.State != "complete" {
		t.Fatalf("one failed row: exit %d, state %q", res.Exit, res.Run.State)
	}
	body, err := os.ReadFile(filepath.Join(l.opts.Out, "errors", "Campaign.csv"))
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(body)), "\n")
	if len(lines) != 2 || lines[0] != "Row,SourceId,Code,Message,Fields" || !strings.HasPrefix(lines[1], "2,"+sfID("701000000000Ex3")+",") {
		t.Fatalf("errors file %q", body)
	}
}

func TestDryRunGate(t *testing.T) {
	tt := newTestTenant(t)
	in, _ := writeCSVs(t, map[string]string{"Campaign.csv": "Id,Name\n" + sfID("701000000000Gt1") + ",Fine\n"})
	blocked := func(context.Context) (dryrun.Report, error) {
		return dryrun.Report{Verdict: "blocked", Items: []dryrun.Item{
			{Code: "field-absent", Severity: dryrun.Blocker}, {Code: "field-absent", Severity: dryrun.Blocker}, {Code: "value-unlisted", Severity: dryrun.Warning}}}, nil
	}
	invalid := func(context.Context) (dryrun.Report, error) { return dryrun.Report{Verdict: "invalid"}, nil }
	for _, c := range []struct {
		dry  func(context.Context) (dryrun.Report, error)
		exit int
		err  error
	}{{invalid, 3, ErrDryRunInvalid}, {blocked, 2, ErrDryRunBlocked}} {
		res, err := tt.runLoader(in, Options{}).Run(tt.ctx, c.dry, noDeploy)
		if !errors.Is(err, c.err) || res.Exit != c.exit {
			t.Fatalf("exit %d err %v, want %d %v", res.Exit, err, c.exit, c.err)
		}
		if n := tt.count("SELECT count(*) FROM sc_load.runs WHERE tenant_id=$1"); n != 0 {
			t.Fatalf("%d runs after a refused dry run", n)
		}
	}
	// Another input's unfinished run is exit 5 before the dry run refuses.
	other, unlock, err := OpenRun(tt.ctx, tt.pool, tt.tenant, "other-hash", "unknown", tt.login, Options{})
	if err != nil {
		t.Fatal(err)
	}
	unlock()
	for _, dry := range []func(context.Context) (dryrun.Report, error){blocked, invalid} {
		if res, err := tt.runLoader(in, Options{}).Run(tt.ctx, dry, noDeploy); !errors.Is(err, ErrOtherRun) || res.Exit != 5 {
			t.Fatalf("other run: exit %d err %v, want 5", res.Exit, err)
		}
	}
	tt.exec("DELETE FROM sc_load.runs WHERE tenant_id=$1 AND id=$2", tt.tenant, other.ID)
	res, err := tt.runLoader(in, Options{AcceptBlockers: true}).Run(tt.ctx, blocked, noDeploy)
	if err != nil || res.Exit != 0 {
		t.Fatalf("accepted blockers: exit %d err %v", res.Exit, err)
	}
	var accepted map[string]int
	if err := json.Unmarshal([]byte(tt.text("SELECT accepted_blockers::text FROM sc_load.runs WHERE tenant_id=$1")), &accepted); err != nil {
		t.Fatal(err)
	}
	if len(accepted) != 1 || accepted["field-absent"] != 2 || res.Report.AcceptedBlockers["field-absent"] != 2 {
		t.Fatalf("accepted blockers %v / %v", accepted, res.Report.AcceptedBlockers)
	}
	if res.Report.DryRun.Verdict != "blocked" || res.Report.DryRun.Report != "dry-run/report.json" {
		t.Fatalf("dry run %+v", res.Report.DryRun)
	}
}

func TestMetadataPhaseDeploys(t *testing.T) {
	tt := newTestTenant(t)
	in, _ := writeCSVs(t, map[string]string{"Campaign.csv": "Id,Name\n" + sfID("701000000000Md1") + ",Fine\n"})
	zip := filepath.Join(t.TempDir(), "metadata.zip")
	if err := os.WriteFile(zip, []byte("zip bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	var got []byte
	deploy := func(_ context.Context, b []byte) ([]LeftOut, error) { got = b; return nil, nil }
	if _, err := tt.runLoader(in, Options{Metadata: zip}).Run(tt.ctx, readyDry, deploy); err != nil {
		t.Fatal(err)
	}
	if string(got) != "zip bytes" {
		t.Fatalf("deployed %q", got)
	}
	tt = newTestTenant(t)
	got = nil
	if _, err := tt.runLoader(in, Options{Metadata: zip, SkipMetadata: true}).Run(tt.ctx, readyDry, deploy); err != nil {
		t.Fatal(err)
	}
	if got != nil {
		t.Fatal("--skip-metadata deployed")
	}
	tt = newTestTenant(t)
	fail := errors.New("deploy failed")
	res, err := tt.runLoader(in, Options{Metadata: zip}).Run(tt.ctx, readyDry, func(context.Context, []byte) ([]LeftOut, error) { return nil, fail })
	if !errors.Is(err, fail) || res.Exit != 1 {
		t.Fatalf("failed deploy: exit %d err %v", res.Exit, err)
	}
	if n := tt.count("SELECT count(*) FROM public.campaigns WHERE tenant_id=$1"); n != 0 {
		t.Fatalf("%d records after a failed deploy", n)
	}
}

func TestRerunAfterAbandonDifferentInput(t *testing.T) {
	tt := newTestTenant(t)
	a1, a2, a3 := sfID("001000000000Ab1"), sfID("001000000000Ab2"), sfID("001000000000Ab3")
	inA, _ := writeCSVs(t, map[string]string{"Account.csv": "Id,Name\n" + a1 + ",One\n" + a2 + ",Two\n",
		"Contact.csv": "Id,LastName\n" + sfID("003000000000Ab1") + ",Smith\n"})
	ctx, cancel := context.WithCancel(tt.ctx)
	defer cancel()
	// Stop after the source org warning, the dry-run, metadata and users
	// phases, and both accounts.
	l := tt.runLoader(inA, Options{Chunk: 1, Progress: &cancelAfter{n: 6, cancel: cancel}})
	if res, err := l.Run(ctx, readyDry, noDeploy); err == nil || res.Exit != 1 {
		t.Fatalf("stopped run: exit %d err %v", res.Exit, err)
	}
	inB, _ := writeCSVs(t, map[string]string{"Account.csv": "Id,Name\n" + a1 + ",One\n" + a2 + ",Two\n" + a3 + ",Three\n"})
	if res, err := tt.runLoader(inB, Options{}).Run(tt.ctx, readyDry, noDeploy); !errors.Is(err, ErrOtherRun) || res.Exit != 5 {
		t.Fatalf("other input: exit %d err %v", res.Exit, err)
	}
	if err := Abandon(tt.ctx, tt.pool, tt.tenant); err != nil {
		t.Fatal(err)
	}
	res := tt.mustRun(tt.runLoader(inB, Options{}))
	if res.Exit != 0 {
		t.Fatalf("exit %d", res.Exit)
	}
	if n := tt.count("SELECT count(*) FROM public.accounts WHERE tenant_id=$1"); n != 3 {
		t.Fatalf("%d accounts, want 3", n)
	}
	acct := res.Report.object("records", 1, "Account")
	if acct == nil || acct.InputRows != 3 || acct.Already != 2 || acct.Loaded != 1 {
		t.Fatalf("account counts %+v", acct)
	}
}

func TestNoOutboxWrites(t *testing.T) {
	tt := newTestTenant(t)
	before := tt.count("SELECT (SELECT count(*) FROM sc_bulk.jobs)+(SELECT count(*) FROM sc_bulk.job_events)+0*length($1)")
	camp := sfID("701000000000Ob1")
	in, _ := writeCSVs(t, map[string]string{
		"Account.csv":  "Id,Name\n" + sfID("001000000000Ob1") + ",Acme\n",
		"Campaign.csv": "Id,Name,ParentId\n" + sfID("701000000000Ob2") + ",Child," + camp + "\n" + camp + ",Root,\n",
	})
	tt.mustRun(tt.runLoader(in, Options{}))
	if after := tt.count("SELECT (SELECT count(*) FROM sc_bulk.jobs)+(SELECT count(*) FROM sc_bulk.job_events)+0*length($1)"); after != before {
		t.Fatalf("bulk jobs and events %d -> %d", before, after)
	}
}

// A second process with the same input is refused by the lock before its
// dry run, so it never overwrites the running load's dry-run report. A
// refused dry run releases the lock.
func TestLockBeforeDryRun(t *testing.T) {
	tt := newTestTenant(t)
	in, _ := writeCSVs(t, map[string]string{"Account.csv": "Id,Name\n" + sfID("001000000000Lk1") + ",Acme\n"})
	unlock, err := LockTenant(tt.ctx, tt.pool, tt.tenant)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { unlock() }) // the pool can't close while the lock's connection is out
	dried := false
	spy := func(ctx context.Context) (dryrun.Report, error) { dried = true; return readyDry(ctx) }
	res, err := tt.runLoader(in, Options{}).Run(tt.ctx, spy, noDeploy)
	if !errors.Is(err, ErrAlreadyRunning) || res.Exit != 1 || dried {
		t.Fatalf("locked: exit %d err %v dry run ran %v", res.Exit, err, dried)
	}
	unlock()
	if n := tt.count("SELECT count(*) FROM sc_load.runs WHERE tenant_id=$1"); n != 0 {
		t.Fatalf("%d runs after a lock refusal", n)
	}
	invalid := func(context.Context) (dryrun.Report, error) { return dryrun.Report{Verdict: "invalid"}, nil }
	if res, err = tt.runLoader(in, Options{}).Run(tt.ctx, invalid, noDeploy); !errors.Is(err, ErrDryRunInvalid) || res.Exit != 3 {
		t.Fatalf("invalid: exit %d err %v", res.Exit, err)
	}
	if n := tt.count("SELECT count(*) FROM sc_load.runs WHERE tenant_id=$1"); n != 0 {
		t.Fatalf("%d runs after a refused dry run", n)
	}
	unlock, err = LockTenant(tt.ctx, tt.pool, tt.tenant)
	if err != nil {
		t.Fatalf("lock kept after a refused dry run: %v", err)
	}
	unlock()
}
