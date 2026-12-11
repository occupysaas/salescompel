package platform

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"salescompel/internal/load"
	"salescompel/internal/recordid"
)

// loadFixture is a provisioned tenant with an active System Administrator,
// and a folder of synthetic input.
type loadFixture struct {
	t     *testing.T
	s     *Store
	ctx   context.Context
	p     Principal
	admin string
	dir   string
	out   string
}

func newLoadFixture(t *testing.T, files map[string]string) *loadFixture {
	t.Helper()
	s := testStore(t)
	f := &loadFixture{t: t, s: s, ctx: context.Background(), p: dryTenant(t, s), dir: t.TempDir(), out: filepath.Join(t.TempDir(), "out")}
	f.admin = f.addUser("admin", "System Administrator", true)
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(f.dir, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return f
}

func (f *loadFixture) exec(sql string, args ...any) {
	f.t.Helper()
	if _, err := f.s.pool.Exec(f.ctx, sql, args...); err != nil {
		f.t.Fatal(sql, err)
	}
}

func (f *loadFixture) addUser(name, profile string, active bool) string {
	f.t.Helper()
	id, err := recordid.New("005")
	if err != nil {
		f.t.Fatal(err)
	}
	username := fmt.Sprintf("%s.%s@example.invalid", name, f.p.Tenant)
	f.exec("INSERT INTO public.users(id,tenant_id,username,username_canonical,password_hash,role) VALUES($1,$2,$3::text,lower($3::text),'','restricted')", id, f.p.Tenant, username)
	f.exec(`INSERT INTO sc_setup.users(id,tenant_id,username,username_canonical,last_name,alias,email,profile_id,time_zone_sid_key,locale_sid_key,language_locale_key,email_encoding_key,is_active)
		SELECT $1,$2,$3::text,lower($3::text),'User','usr',$3,id,'America/Los_Angeles','en_US','en_US','UTF-8',$5 FROM sc_setup.profiles WHERE tenant_id=$2 AND name=$4`,
		id, f.p.Tenant, username, profile, active)
	psa, err := recordid.New("0Pa")
	if err != nil {
		f.t.Fatal(err)
	}
	f.exec(`INSERT INTO sc_setup.permission_set_assignments(id,tenant_id,assignee_id,permission_set_id)
		SELECT $1,tenant_id,$3,permission_set_id FROM sc_setup.profiles WHERE tenant_id=$2 AND name=$4`, psa, f.p.Tenant, id, profile)
	return username
}

func (f *loadFixture) opts() LoadOptions {
	return LoadOptions{Tenant: f.p.Tenant, Inputs: []string{f.dir}, Out: f.out, SourceOrg: "00D000000000001AAA"}
}

func (f *loadFixture) count(sql string, args ...any) int {
	f.t.Helper()
	var n int
	if err := f.s.pool.QueryRow(f.ctx, sql, append([]any{f.p.Tenant}, args...)...).Scan(&n); err != nil {
		f.t.Fatal(sql, err)
	}
	return n
}

func (f *loadFixture) runs() int {
	return f.count("SELECT count(*) FROM sc_load.runs WHERE tenant_id=$1")
}

const loadAccounts = "Id,Name\n001000000000001AAA,Acme\n001000000000002AAA,Globex\n"

func TestLoadGateInvalid(t *testing.T) {
	f := newLoadFixture(t, map[string]string{"Account.csv": "Id,Name\n\"001000000000001AAA,Acme\n"})
	res, err := f.s.Load(f.ctx, f.opts())
	if !errors.Is(err, load.ErrDryRunInvalid) || res.Exit != 3 {
		t.Fatalf("exit %d err %v", res.Exit, err)
	}
	if n := f.runs(); n != 0 {
		t.Fatalf("%d runs", n)
	}
	if _, err := os.Stat(filepath.Join(f.out, "dry-run", "report.json")); err != nil {
		t.Fatal(err)
	}
}

func TestLoadGateBlocked(t *testing.T) {
	// A Gizmo__c object that doesn't exist is a blocker.
	f := newLoadFixture(t, map[string]string{"Account.csv": loadAccounts, "Gizmo__c.csv": "Id,Name\na00000000000001AAA,One\n"})
	res, err := f.s.Load(f.ctx, f.opts())
	if !errors.Is(err, load.ErrDryRunBlocked) || res.Exit != 2 {
		t.Fatalf("exit %d err %v", res.Exit, err)
	}
	if n := f.runs(); n != 0 {
		t.Fatalf("%d runs", n)
	}
	o := f.opts()
	o.AcceptBlockers = true
	res, err = f.s.Load(f.ctx, o)
	if err != nil || res.Exit != 0 && res.Exit != 4 {
		t.Fatalf("exit %d err %v", res.Exit, err)
	}
	if got := f.count(`SELECT count(*) FROM sc_load.runs WHERE tenant_id=$1 AND accepted_blockers->>'object-absent'='1'`); got != 1 {
		t.Fatalf("accepted_blockers not stored: %d", got)
	}
	if res.Run.State != "complete" {
		t.Fatalf("%+v", res.Run)
	}
}

func TestLoadOtherRunExit5(t *testing.T) {
	f := newLoadFixture(t, map[string]string{"Account.csv": loadAccounts})
	// An unfinished run for another input.
	f.exec(`INSERT INTO sc_load.runs(id,tenant_id,input_hash,source_org,acting_user,options,phase,state) VALUES('run-x',$1,'different','x','x','{}','','running')`, f.p.Tenant)
	res, err := f.s.Load(f.ctx, f.opts())
	if !errors.Is(err, load.ErrOtherRun) || res.Exit != 5 {
		t.Fatalf("exit %d err %v", res.Exit, err)
	}
	if err := f.s.LoadAbandon(f.ctx, f.p.Tenant); err != nil {
		t.Fatal(err)
	}
	if res, err = f.s.Load(f.ctx, f.opts()); err != nil || res.Exit != 0 {
		t.Fatalf("after abandon: exit %d err %v", res.Exit, err)
	}
}

func TestLoadActingUserNeedsModifyAll(t *testing.T) {
	f := newLoadFixture(t, map[string]string{"Account.csv": loadAccounts})
	std := f.addUser("std", "Standard User", true)
	o := f.opts()
	o.ActingUser = std
	res, err := f.s.Load(f.ctx, o)
	if !errors.Is(err, load.ErrActingUser) || res.Exit != 1 {
		t.Fatalf("exit %d err %v", res.Exit, err)
	}
	inactive := f.addUser("off", "System Administrator", false)
	o.ActingUser = inactive
	if res, err = f.s.Load(f.ctx, o); !errors.Is(err, load.ErrActingUser) || res.Exit != 1 {
		t.Fatalf("inactive: exit %d err %v", res.Exit, err)
	}
	if n := f.runs(); n != 0 {
		t.Fatalf("%d runs", n)
	}
}

// accountMetadata is a metadata ZIP adding Tier__c to Account.
func accountMetadata(t *testing.T) string { return metadataZip(t, "Text", "<length>40</length>") }

// metadataZip is accountMetadata with the field's type and its type-specific
// XML chosen, so a bad type makes the engine reject the deploy.
func metadataZip(t *testing.T, fieldType, extra string) string {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for name, body := range map[string]string{
		"package.xml":            `<?xml version="1.0" encoding="UTF-8"?><Package xmlns="http://soap.sforce.com/2006/04/metadata"><types><members>*</members><name>CustomObject</name></types><version>65.0</version></Package>`,
		"objects/Account.object": `<?xml version="1.0" encoding="UTF-8"?><CustomObject xmlns="http://soap.sforce.com/2006/04/metadata"><fields><fullName>Tier__c</fullName><label>Tier</label><type>` + fieldType + `</type>` + extra + `</fields></CustomObject>`,
	} {
		fw, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		fw.Write([]byte(body))
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "metadata.zip")
	if err := os.WriteFile(path, b.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func (f *loadFixture) tierField() int {
	return f.count(`SELECT count(*) FROM sc_catalog.fields fl JOIN sc_catalog.objects o ON o.tenant_id=fl.tenant_id AND o.id=fl.object_id WHERE fl.tenant_id=$1 AND o.api_name='Account' AND fl.api_name='Tier__c'`)
}

func TestLoadDeploysMetadata(t *testing.T) {
	csv := "Id,Name,Tier__c\n001000000000001AAA,Acme,Gold\n"
	f := newLoadFixture(t, map[string]string{"Account.csv": csv})
	o := f.opts()
	o.Metadata = accountMetadata(t)
	res, err := f.s.Load(f.ctx, o)
	if err != nil || res.Exit != 0 {
		t.Fatalf("exit %d err %v", res.Exit, err)
	}
	if f.tierField() != 1 {
		t.Fatal("Tier__c was not deployed")
	}
	if n := f.count("SELECT count(*) FROM sc_load.id_map WHERE tenant_id=$1"); n != 1 {
		t.Fatalf("%d records loaded", n)
	}
}

func TestLoadSkipMetadataDoesNotDeploy(t *testing.T) {
	f := newLoadFixture(t, map[string]string{"Account.csv": "Id,Name\n001000000000001AAA,Acme\n"})
	o := f.opts()
	o.Metadata = accountMetadata(t)
	o.SkipMetadata = true
	if res, err := f.s.Load(f.ctx, o); err != nil || res.Exit != 0 {
		t.Fatalf("exit %d err %v", res.Exit, err)
	}
	if f.tierField() != 0 {
		t.Fatal("--skip-metadata deployed")
	}
}

func TestLoadStatusAndAbandon(t *testing.T) {
	f := newLoadFixture(t, map[string]string{"Account.csv": loadAccounts})
	if _, _, err := f.s.LoadStatus(f.ctx, f.p.Tenant); !errors.Is(err, load.ErrNoRun) {
		t.Fatalf("no run: %v", err)
	}
	if res, err := f.s.Load(f.ctx, f.opts()); err != nil || res.Exit != 0 {
		t.Fatalf("exit %d err %v", res.Exit, err)
	}
	run, rep, err := f.s.LoadStatus(f.ctx, f.p.Tenant)
	if err != nil || run.State != "complete" || rep.Format != "salescompel-load-report" || rep.Run != run.ID {
		t.Fatalf("%+v %+v %v", run, rep, err)
	}
	// Abandon touches only unfinished runs.
	f.exec(`INSERT INTO sc_load.runs(id,tenant_id,input_hash,source_org,acting_user,options,phase,state,created_at) VALUES('run-y',$1,'h','x','x','{}','','running',now()+interval '1 minute')`, f.p.Tenant)
	if err = f.s.LoadAbandon(f.ctx, f.p.Tenant); err != nil {
		t.Fatal(err)
	}
	if run, _, err = f.s.LoadStatus(f.ctx, f.p.Tenant); err != nil || run.ID != "run-y" || run.State != "abandoned" {
		t.Fatalf("%+v %v", run, err)
	}
	if got := f.count("SELECT count(*) FROM sc_load.runs WHERE tenant_id=$1 AND state='complete'"); got != 1 {
		t.Fatalf("complete runs %d", got)
	}
}

func (f *loadFixture) metadataJobs() int {
	return f.count("SELECT count(*) FROM sc_setup.metadata_jobs WHERE tenant_id=$1")
}

func (f *loadFixture) runPhase() string {
	f.t.Helper()
	var phase string
	if err := f.s.pool.QueryRow(f.ctx, "SELECT phase FROM sc_load.runs WHERE tenant_id=$1 ORDER BY created_at DESC LIMIT 1", f.p.Tenant).Scan(&phase); err != nil {
		f.t.Fatal(err)
	}
	return phase
}

// failDeploys makes field inserts for the tenant fail while one of its
// deploy jobs runs; the dry run's check has no job, so it still passes.
func (f *loadFixture) failDeploys() {
	f.t.Helper()
	f.exec(`CREATE OR REPLACE FUNCTION sc_catalog.fail_deploy() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN
			IF EXISTS(SELECT 1 FROM sc_setup.metadata_jobs WHERE tenant_id=NEW.tenant_id AND status='InProgress') THEN
				RAISE EXCEPTION 'synthetic deploy failure';
			END IF;
			RETURN NEW;
		END $$`)
	f.exec("REVOKE EXECUTE ON FUNCTION sc_catalog.fail_deploy() FROM PUBLIC")
	f.exec("CREATE TRIGGER fail_deploy BEFORE INSERT ON sc_catalog.fields FOR EACH ROW WHEN (NEW.tenant_id='" + f.p.Tenant + "') EXECUTE FUNCTION sc_catalog.fail_deploy()")
	f.t.Cleanup(func() {
		f.s.pool.Exec(context.Background(), "DROP TRIGGER IF EXISTS fail_deploy ON sc_catalog.fields")
		f.s.pool.Exec(context.Background(), "DROP FUNCTION IF EXISTS sc_catalog.fail_deploy()")
	})
}

func TestLoadDeployFailure(t *testing.T) {
	f := newLoadFixture(t, map[string]string{"Account.csv": "Id,Name\n001000000000001AAA,Acme\n"})
	o := f.opts()
	o.Metadata = accountMetadata(t)
	f.failDeploys()
	res, err := f.s.Load(f.ctx, o)
	if err == nil || !strings.Contains(err.Error(), "metadata deploy failed") || res.Exit != 1 {
		t.Fatalf("exit %d err %v", res.Exit, err)
	}
	if got := f.runPhase(); got != "dry-run" {
		t.Fatalf("phase %q, want dry-run", got)
	}
	if f.count("SELECT count(*) FROM sc_load.id_map WHERE tenant_id=$1") != 0 {
		t.Fatal("records loaded after a failed deploy")
	}
	// Fixed: the same input resumes the run and deploys again.
	f.exec("DROP TRIGGER fail_deploy ON sc_catalog.fields")
	if res, err = f.s.Load(f.ctx, o); err != nil || res.Exit != 0 || !res.Run.Resumed || f.tierField() != 1 {
		t.Fatalf("exit %d err %v", res.Exit, err)
	}
}

func TestLoadDeployUsesDefaultOwner(t *testing.T) {
	f := newLoadFixture(t, map[string]string{"Account.csv": "Id,Name\n001000000000001AAA,Acme\n"})
	o := f.opts()
	o.Metadata = accountMetadata(t)
	if res, err := f.s.Load(f.ctx, o); err != nil || res.Exit != 0 {
		t.Fatalf("exit %d err %v", res.Exit, err)
	}
	var user string
	if err := f.s.pool.QueryRow(f.ctx, "SELECT created_by FROM sc_setup.metadata_jobs WHERE tenant_id=$1", f.p.Tenant).Scan(&user); err != nil || user != f.admin {
		t.Fatalf("created_by %q (%v), want %q", user, err, f.admin)
	}
}

func TestLoadResumeDoesNotRedeploy(t *testing.T) {
	f := newLoadFixture(t, map[string]string{"Account.csv": "Id,Name\n001000000000001AAA,Acme\n"})
	o := f.opts()
	o.Metadata = accountMetadata(t)
	o.UsersFile = filepath.Join(t.TempDir(), "missing.csv")
	res, err := f.s.Load(f.ctx, o)
	if err == nil || res.Exit != 1 {
		t.Fatalf("exit %d err %v", res.Exit, err)
	}
	if got := f.runPhase(); got != "metadata" || f.metadataJobs() != 1 {
		t.Fatalf("phase %q, jobs %d", got, f.metadataJobs())
	}
	o.UsersFile = ""
	if res, err = f.s.Load(f.ctx, o); err != nil || res.Exit != 0 || !res.Run.Resumed {
		t.Fatalf("exit %d err %v run %+v", res.Exit, err, res.Run)
	}
	if n := f.metadataJobs(); n != 1 {
		t.Fatalf("%d deploy jobs, want 1", n)
	}
}
