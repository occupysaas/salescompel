package load

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/bundle"
)

func TestOpenRunResumeCreateRefuse(t *testing.T) {
	tt := newTestTenant(t)
	org := sfID("00D000000000001")
	r1, unlock, err := OpenRun(tt.ctx, tt.pool, tt.tenant, "hash-a", org, tt.login, Options{Chunk: 200})
	if err != nil {
		t.Fatal(err)
	}
	if r1.Resumed || r1.State != "running" || r1.InputHash != "hash-a" || r1.SourceOrg != org || r1.ActingUser != tt.login || r1.Phase != "" {
		t.Fatalf("new run %+v", r1)
	}
	tt.inTx(func(tx pgx.Tx) {
		if err := r1.CompletePhase(tt.ctx, tx, "dry-run"); err != nil {
			t.Fatal(err)
		}
	})
	unlock()

	r2, unlock, err := OpenRun(tt.ctx, tt.pool, tt.tenant, "hash-a", org, tt.login, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if !r2.Resumed || r2.ID != r1.ID || r2.Phase != "dry-run" {
		t.Fatalf("resumed run %+v, first %+v", r2, r1)
	}
	unlock()

	if _, _, err = OpenRun(tt.ctx, tt.pool, tt.tenant, "hash-b", org, tt.login, Options{}); !errors.Is(err, ErrOtherRun) {
		t.Fatalf("different hash: %v, want ErrOtherRun", err)
	}
	if err = Abandon(tt.ctx, tt.pool, tt.tenant); err != nil {
		t.Fatal(err)
	}
	r3, unlock, err := OpenRun(tt.ctx, tt.pool, tt.tenant, "hash-b", org, tt.login, Options{})
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	if r3.Resumed || r3.ID == r1.ID {
		t.Fatalf("after abandon %+v", r3)
	}
	latest, err := Latest(tt.ctx, tt.pool, tt.tenant)
	if err != nil || latest.ID != r3.ID {
		t.Fatalf("latest %+v %v, want %s", latest, err, r3.ID)
	}
	if got := tt.text("SELECT state FROM sc_load.runs WHERE tenant_id=$1 AND id=$2", r1.ID); got != "abandoned" {
		t.Fatalf("first run state %s", got)
	}
	tt.inTx(func(tx pgx.Tx) {
		if err := r3.CompletePhase(tt.ctx, tx, "complete"); err != nil {
			t.Fatal(err)
		}
	})
	if got := tt.text("SELECT state FROM sc_load.runs WHERE tenant_id=$1 AND id=$2", r3.ID); got != "complete" {
		t.Fatalf("completed run state %s", got)
	}
}

func TestOpenRunExclusive(t *testing.T) {
	tt := newTestTenant(t)
	org := sfID("00D000000000001")
	_, unlock, err := OpenRun(tt.ctx, tt.pool, tt.tenant, "hash-a", org, tt.login, Options{})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = OpenRun(tt.ctx, tt.pool, tt.tenant, "hash-a", org, tt.login, Options{}); !errors.Is(err, ErrAlreadyRunning) {
		t.Fatalf("second open: %v, want ErrAlreadyRunning", err)
	}
	if err = Abandon(tt.ctx, tt.pool, tt.tenant); !errors.Is(err, ErrAlreadyRunning) {
		t.Fatalf("abandon while running: %v, want ErrAlreadyRunning", err)
	}
	unlock()
	unlock() // idempotent
	_, unlock, err = OpenRun(tt.ctx, tt.pool, tt.tenant, "hash-a", org, tt.login, Options{})
	if err != nil {
		t.Fatalf("after unlock: %v", err)
	}
	unlock()
}

func TestInputHashStable(t *testing.T) {
	root := t.TempDir()
	a, b := filepath.Join(root, "a"), filepath.Join(root, "b")
	for _, d := range []string{a, b} {
		if err := os.Mkdir(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	write := func(path, body string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(a, "Account.csv"), "Id,Name\n001000000000001AAA,One\n")
	write(filepath.Join(b, "Contact.csv"), "Id,LastName\n003000000000001AAA,Two\n")
	meta := filepath.Join(root, "metadata.zip")
	write(meta, "not really a zip")
	hash := func(paths ...string) string {
		t.Helper()
		in, err := bundle.Open(paths, bundle.Limits{})
		if err != nil {
			t.Fatal(err)
		}
		defer in.Close()
		h, err := InputHash(in, meta)
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	first := hash(a, b)
	if len(first) != 64 {
		t.Fatalf("hash %q", first)
	}
	if again := hash(b, a); again != first {
		t.Fatalf("argument order changed the hash: %s vs %s", again, first)
	}
	write(filepath.Join(b, "Contact.csv"), "Id,LastName\n003000000000001AAA,Twp\n")
	if changed := hash(a, b); changed == first {
		t.Fatal("a changed byte kept the hash")
	}
	write(filepath.Join(b, "Contact.csv"), "Id,LastName\n003000000000001AAA,Two\n")
	// The load's report folder, or any file the bundle reader ignores,
	// doesn't change the run's identity.
	if err := os.MkdirAll(filepath.Join(a, "load-report"), 0o700); err != nil {
		t.Fatal(err)
	}
	write(filepath.Join(a, "load-report", "load-report.json"), "{}")
	write(filepath.Join(a, "notes.txt"), "stray")
	if again := hash(a, b); again != first {
		t.Fatal("an unrelated file changed the hash")
	}
	// A symlinked folder hashes its files: the same as the folder itself,
	// and a byte changed behind the link changes it.
	link := filepath.Join(root, "link")
	if err := os.Symlink(a, link); err != nil {
		t.Fatal(err)
	}
	if viaLink := hash(link, b); viaLink != first {
		t.Fatalf("symlinked folder hash %s, want %s", viaLink, first)
	}
	write(filepath.Join(a, "Account.csv"), "Id,Name\n001000000000001AAA,Onf\n")
	if viaLink := hash(link, b); viaLink == first {
		t.Fatal("a changed byte behind a symlinked folder kept the hash")
	}
	write(filepath.Join(a, "Account.csv"), "Id,Name\n001000000000001AAA,One\n")
	write(meta, "not really a zip!")
	if changed := hash(a, b); changed == first {
		t.Fatal("a changed metadata ZIP kept the hash")
	}
}

func TestSourceOrgFallbacks(t *testing.T) {
	org := sfID("00D000000000001")
	in, _ := writeCSVs(t, map[string]string{"Organization.csv": "Id,Name\n" + org[:15] + ",Org\n"})
	if got, warned := SourceOrg("00Dflag", in); got != "00Dflag" || warned {
		t.Fatalf("flag: %s %v", got, warned)
	}
	if got, warned := SourceOrg("", in); got != org || warned {
		t.Fatalf("Organization.csv: %s %v, want %s", got, warned, org)
	}
	manifestOrg := sfID("00D000000000002")
	in.Manifest = &bundle.Manifest{Source: bundle.ManifestSource{OrgID: manifestOrg}}
	if got, warned := SourceOrg("", in); got != manifestOrg || warned {
		t.Fatalf("manifest: %s %v", got, warned)
	}
	two, _ := writeCSVs(t, map[string]string{"Organization.csv": "Id,Name\n" + org + ",A\n" + manifestOrg + ",B\n", "Account.csv": "Id,Name\n"})
	if got, warned := SourceOrg("", two); got != "unknown" || !warned {
		t.Fatalf("two Organization rows: %s %v", got, warned)
	}
	none, _ := writeCSVs(t, map[string]string{"Account.csv": "Id,Name\n"})
	if got, warned := SourceOrg("", none); got != "unknown" || !warned {
		t.Fatalf("no source: %s %v", got, warned)
	}
}

func TestLoadValidationRulesPrincipal(t *testing.T) {
	for _, run := range []bool{false, true} {
		l := New(nil, nil, Options{Tenant: "t", ValidationRules: run})
		l.actor = &actingUser{id: "u"}
		if p := l.principal(); !p.Load || p.LoadValidationRules != run {
			t.Fatalf("ValidationRules %v: principal %+v", run, p)
		}
	}
}
