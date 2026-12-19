package migration

import (
	"archive/zip"
	"bytes"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/mdapi"
	"salescompel/internal/metadeploy"
	"salescompel/internal/recordid"
)

// deployRulesFile deploys file as the tenant's Lead AssignmentRules through
// the metadata deploy and fails the test unless it succeeds.
func deployRulesFile(t *testing.T, p *pgxpool.Pool, tenant string, file []byte) {
	t.Helper()
	ctx := t.Context()
	pkg := mdapi.Package{Version: "65.0", Types: []mdapi.PackageType{{Name: "AssignmentRules", Members: []string{"*"}}}}
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for name, data := range map[string][]byte{"package.xml": pkg.Marshal(), "assignmentRules/Lead.assignmentRules": file} {
		f, err := w.Create(name)
		if err == nil {
			_, err = f.Write(data)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	id, err := metadeploy.StartDeploy(ctx, p, tenant, "actor", b.Bytes(), mdapi.DeployOptions{RollbackOnError: true})
	if err != nil {
		t.Fatal(err)
	}
	if ran, err := (&metadeploy.Engine{Pool: p}).RunOnceDeploy(ctx); !ran || err != nil {
		t.Fatal(ran, err)
	}
	r, err := metadeploy.DeployStatus(ctx, p, tenant, id, true)
	if err != nil || !r.Success {
		t.Fatalf("deploy to %s: %v %+v", tenant, err, r)
	}
}

// ruleRows renders a tenant's rules and entries without IDs, stamps and
// modifiers; with active false it leaves out the rules' active state.
func ruleRows(t *testing.T, p *pgxpool.Pool, tenant string, active bool) string {
	t.Helper()
	var out string
	if err := p.QueryRow(t.Context(), `SELECT coalesce(jsonb_agg(jsonb_build_array(r.name,r.sobject_type,r.position,r.declared_active,
  CASE WHEN $2::boolean THEN to_jsonb(r.active) END,
  (SELECT coalesce(jsonb_agg(to_jsonb(e)-'tenant_id'-'rule_id' ORDER BY e.sort_order),'[]'::jsonb)
     FROM sc_setup.assignment_rule_entries e WHERE e.tenant_id=r.tenant_id AND e.rule_id=r.id)) ORDER BY r.position),'[]'::jsonb)::text
 FROM sc_setup.assignment_rules r WHERE r.tenant_id=$1`, tenant, active).Scan(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

func ruleStatesOf(t *testing.T, p *pgxpool.Pool, tenant string) string {
	t.Helper()
	var out string
	if err := p.QueryRow(t.Context(), `SELECT coalesce(string_agg(name||':'||active||':'||declared_active,' ' ORDER BY position),'')
 FROM sc_setup.assignment_rules WHERE tenant_id=$1`, tenant).Scan(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

// TestAssignmentRulesUpgradeEqualsFresh: a tenant upgraded from a stored Lead
// file holds the rules and entries a fresh deploy of the same file gives.
// Only activation differs (D76-16): the upgrade keeps a declared-active rule
// inactive, while the deploy activates it once its check passes.
func TestAssignmentRulesUpgradeEqualsFresh(t *testing.T) {
	p := testPool(t)
	ctx := t.Context()
	if err := up(ctx, p, manifest()[:1]); err != nil {
		t.Fatal(err)
	}
	productExec(t, p, "INSERT INTO tenants VALUES('rules-up-off'),('rules-up-on')")
	if err := up(ctx, p, manifest()[:assignmentRulesAt(t)]); err != nil {
		t.Fatal(err)
	}
	on := assignmentRulesFile(t, "Lead.assignmentRules")
	off := bytes.Replace(on, []byte("<active>true</active>"), []byte("<active>false</active>"), 1)
	if bytes.Equal(on, off) {
		t.Fatal("the testdata file declares no active rule")
	}
	flowStorageSeed(t, p, "rules-up-off", "AssignmentRules", "Lead", off)
	flowStorageSeed(t, p, "rules-up-on", "AssignmentRules", "Lead", on)
	if err := Up(ctx, p); err != nil {
		t.Fatal(err)
	}
	seedTenant(t, p, "rules-fresh-off")
	seedTenant(t, p, "rules-fresh-on")
	// R1's assignees, so the fresh deploy can activate it.
	for _, name := range []string{"web.owner@example.com", "catch.all@example.com"} {
		id := newUserID(t)
		if _, err := p.Exec(ctx, "INSERT INTO public.users(id,tenant_id,username,username_canonical,password_hash,role) VALUES($1,'rules-fresh-on',$2,$2,'unused','admin')", id, name); err != nil {
			t.Fatal(err)
		}
		if _, err := p.Exec(ctx, `INSERT INTO sc_setup.users(id,tenant_id,username,username_canonical,last_name,alias,email,profile_id,time_zone_sid_key,locale_sid_key,language_locale_key,email_encoding_key)
 SELECT $1,'rules-fresh-on',$2,$2,'Owner','owner',$2,id,'America/Los_Angeles','en_US','en_US','UTF-8' FROM sc_setup.profiles WHERE tenant_id='rules-fresh-on' AND name='Standard User'`, id, name); err != nil {
			t.Fatal(err)
		}
		// Provisioning assigns the profile's own set; permissions are read
		// only through assignments (policy.LoadPermissions).
		link, err := recordid.New("0Pa")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = p.Exec(ctx, `INSERT INTO sc_setup.permission_set_assignments(id,tenant_id,assignee_id,permission_set_id)
 SELECT $1,tenant_id,$2,permission_set_id FROM sc_setup.profiles WHERE tenant_id='rules-fresh-on' AND name='Standard User'`, link, id); err != nil {
			t.Fatal(err)
		}
	}
	deployRulesFile(t, p, "rules-fresh-off", off)
	deployRulesFile(t, p, "rules-fresh-on", on)

	if upgraded, fresh := ruleRows(t, p, "rules-up-off", true), ruleRows(t, p, "rules-fresh-off", true); upgraded != fresh || upgraded == "[]" {
		t.Fatalf("all inactive: upgraded and fresh differ:\n%s\n%s", upgraded, fresh)
	}
	if upgraded, fresh := ruleRows(t, p, "rules-up-on", false), ruleRows(t, p, "rules-fresh-on", false); upgraded != fresh || upgraded == "[]" {
		t.Fatalf("one declared active: upgraded and fresh differ:\n%s\n%s", upgraded, fresh)
	}
	for tenant, want := range map[string]string{
		"rules-up-off": "R1:false:false R2:false:false", "rules-fresh-off": "R1:false:false R2:false:false",
		"rules-up-on": "R1:false:true R2:false:false", "rules-fresh-on": "R1:true:true R2:false:false",
	} {
		if got := ruleStatesOf(t, p, tenant); got != want {
			t.Errorf("%s: rules %q, want %q", tenant, got, want)
		}
	}
}
