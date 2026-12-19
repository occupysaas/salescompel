package migration

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/metadata"
)

// assignmentRulesAt is the manifest index of the assignment rules migration,
// so the tests stay right when it is renumbered at merge.
func assignmentRulesAt(t *testing.T) int {
	t.Helper()
	is := func(c change) bool { return c.entry.Name == "assignment rules" }
	m := manifest()
	at := slices.IndexFunc(m, is)
	if at < 0 || slices.IndexFunc(m[at+1:], is) >= 0 {
		t.Fatal("no single assignment rules migration in the manifest")
	}
	return at
}

func assignmentRulesFile(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "assignment_rules", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// storedComponents renders every stored metadata component, bytes and stamps
// included, so a comparison shows that nothing changed.
func storedComponents(t *testing.T, p *pgxpool.Pool) string {
	t.Helper()
	var out string
	if err := p.QueryRow(t.Context(), `SELECT coalesce(jsonb_agg(to_jsonb(c) ORDER BY c.tenant_id,c.type,c.full_name COLLATE "C")::text,'')
 FROM sc_setup.metadata_components c`).Scan(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

// TestAssignmentRulesMigration: the stored Lead file is parsed into the
// tables with every rule inactive and its declared state kept (D76-16); the
// Case file and every stored row stay byte for byte; bytes that are not XML
// leave no rows.
func TestAssignmentRulesMigration(t *testing.T) {
	p := testPool(t)
	ctx := t.Context()
	if err := up(ctx, p, manifest()[:assignmentRulesAt(t)]); err != nil {
		t.Fatal(err)
	}
	productExec(t, p, "INSERT INTO tenants(id) VALUES('t1'),('t2'),('t3')")
	lead, caseFile := assignmentRulesFile(t, "Lead.assignmentRules"), assignmentRulesFile(t, "Case.assignmentRules")
	flowStorageSeed(t, p, "t1", "AssignmentRules", "Lead", lead)
	flowStorageSeed(t, p, "t1", "AssignmentRules", "Case", caseFile)
	flowStorageSeed(t, p, "t2", "AssignmentRules", "Lead", []byte("not xml <"))
	flowStorageSeed(t, p, "t3", "AssignmentRules", "lead", lead)
	before := storedComponents(t, p)
	if err := Up(ctx, p); err != nil {
		t.Fatal(err)
	}
	if after := storedComponents(t, p); after != before {
		t.Fatalf("stored components changed:\n%s\n%s", before, after)
	}

	str := func(s *string) string {
		if s == nil {
			return "<nil>"
		}
		return *s
	}
	type rule struct {
		name, object, by string
		position         int
		active, declared bool
	}
	rows, err := p.Query(ctx, `SELECT name,sobject_type,coalesce(modified_by,''),position,active,declared_active
 FROM sc_setup.assignment_rules WHERE tenant_id='t1' ORDER BY position`)
	if err != nil {
		t.Fatal(err)
	}
	rules, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (rule, error) {
		var v rule
		err := r.Scan(&v.name, &v.object, &v.by, &v.position, &v.active, &v.declared)
		return v, err
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := []rule{{"R1", "Lead", "actor", 0, false, true}, {"R2", "Lead", "actor", 1, false, false}}; !reflect.DeepEqual(rules, want) {
		t.Fatalf("rules %+v, want %+v", rules, want)
	}

	type entry struct {
		rule                               string
		order                              int
		to, toType                         string
		filter, formula, template, ccNames string
		criteria                           []map[string]string
	}
	rows, err = p.Query(ctx, `SELECT r.name,e.sort_order,e.assigned_to,e.assigned_to_type,e.boolean_filter,e.formula,e.template,e.notify_cc_recipients,e.criteria
 FROM sc_setup.assignment_rule_entries e JOIN sc_setup.assignment_rules r ON r.tenant_id=e.tenant_id AND r.id=e.rule_id
 WHERE e.tenant_id='t1' ORDER BY r.position,e.sort_order`)
	if err != nil {
		t.Fatal(err)
	}
	entries, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (entry, error) {
		var v entry
		var to, filter, formula, template, cc *string
		var raw []byte
		if err := r.Scan(&v.rule, &v.order, &to, &v.toType, &filter, &formula, &template, &cc, &raw); err != nil {
			return v, err
		}
		v.to, v.filter, v.formula, v.template, v.ccNames = str(to), str(filter), str(formula), str(template), str(cc)
		return v, json.Unmarshal(raw, &v.criteria)
	})
	if err != nil {
		t.Fatal(err)
	}
	none := []map[string]string{}
	want := []entry{
		{"R1", 1, "web.owner@example.com", "User", "1 AND 2", "<nil>", "unfiled$public/Synthetic_Lead_Assigned", "cc.owner@example.com", []map[string]string{
			{"field": "Lead.LeadSource", "operation": "equals", "value": "Web,Phone", "valueField": ""},
			{"field": "Lead.Country", "operation": "equals", "value": "US", "valueField": ""},
		}},
		{"R1", 2, "catch.all@example.com", "User", "<nil>", "<nil>", "<nil>", "<nil>", none},
		{"R2", 1, "formula.owner@example.com", "User", "<nil>", `AND(ISPICKVAL(Status, "New"), NOT(ISBLANK(Email)))`, "<nil>", "<nil>", none},
		{"R2", 2, "Synthetic_Lead_Queue", "Queue", "<nil>", "<nil>", "<nil>", "<nil>", none},
	}
	if !reflect.DeepEqual(entries, want) {
		t.Fatalf("entries\n%+v\nwant\n%+v", entries, want)
	}

	// The not-XML tenant has no rules; a Lead file stored as "lead" is read;
	// nothing is active, no Case rule exists, and IDs carry the prefix.
	var summary string
	if err := p.QueryRow(ctx, `SELECT concat_ws(';',
  (SELECT count(*) FROM sc_setup.assignment_rules WHERE tenant_id='t2'),
  (SELECT count(*) FROM sc_setup.assignment_rule_entries WHERE tenant_id='t2'),
  (SELECT string_agg(name||':'||position||':'||declared_active,',' ORDER BY position) FROM sc_setup.assignment_rules WHERE tenant_id='t3'),
  (SELECT count(*) FROM sc_setup.assignment_rule_entries WHERE tenant_id='t3'),
  (SELECT count(*) FROM sc_setup.assignment_rules WHERE active),
  (SELECT count(*) FROM sc_setup.assignment_rules WHERE sobject_type<>'Lead'),
  (SELECT bool_and(id ~ '^01Q[0-9A-Za-z]{15}$' AND substr(id,16)=sc_setup.id_checksum(left(id,15))) FROM sc_setup.assignment_rules),
  (SELECT count(*) FROM pg_proc WHERE proname='assignment_seed_id'))`).Scan(&summary); err != nil {
		t.Fatal(err)
	}
	if summary != "0;0;R1:0:true,R2:1:false;4;0;0;t;0" {
		t.Fatal(summary)
	}
}

// TestAssignmentRulesIsolation: the runtime reads its own tenant's rules and
// entries only, and can't write either table.
func TestAssignmentRulesIsolation(t *testing.T) {
	p := testPool(t)
	ctx := t.Context()
	if err := Up(ctx, p); err != nil {
		t.Fatal(err)
	}
	productExec(t, p, "INSERT INTO tenants(id) VALUES('t1'),('t2')",
		"INSERT INTO sc_setup.assignment_rules(tenant_id,id,sobject_type,name,position) VALUES('t1','01Q000000000001AAA','Lead','One',0),('t2','01Q000000000002AAA','Lead','Two',0)",
		`INSERT INTO sc_setup.assignment_rule_entries(tenant_id,rule_id,sort_order,assigned_to,assigned_to_type) VALUES
 ('t1','01Q000000000001AAA',1,'one@example.com','User'),('t2','01Q000000000002AAA',1,'two@example.com','User')`)
	asRecords := func() pgx.Tx {
		tx, err := p.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = tx.Exec(ctx, "SET LOCAL ROLE salescompel_records"); err != nil {
			t.Fatal(err)
		}
		if _, err = tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id','t1',true)"); err != nil {
			t.Fatal(err)
		}
		return tx
	}
	tx := asRecords()
	for _, table := range []string{"sc_setup.assignment_rules", "sc_setup.assignment_rule_entries"} {
		var seen string
		if err := tx.QueryRow(ctx, "SELECT coalesce(string_agg(tenant_id,','),'') FROM "+table).Scan(&seen); err != nil || seen != "t1" {
			tx.Rollback(ctx)
			t.Fatal(table, seen, err)
		}
	}
	tx.Rollback(ctx)
	for _, write := range []string{
		"INSERT INTO sc_setup.assignment_rules(tenant_id,id,sobject_type,name,position) VALUES('t1','01Q000000000003AAA','Lead','Three',1)",
		"INSERT INTO sc_setup.assignment_rule_entries(tenant_id,rule_id,sort_order,assigned_to,assigned_to_type) VALUES('t1','01Q000000000001AAA',2,'x@example.com','User')",
		"UPDATE sc_setup.assignment_rules SET active=true WHERE id='01Q000000000001AAA'",
		"UPDATE sc_setup.assignment_rule_entries SET assigned_to='x@example.com'",
		"DELETE FROM sc_setup.assignment_rules",
		"DELETE FROM sc_setup.assignment_rule_entries",
	} {
		tx = asRecords()
		_, err := tx.Exec(ctx, write)
		tx.Rollback(ctx)
		if sqlState(err) != "42501" {
			t.Fatal(write, err)
		}
	}
}

// TestAssignmentRuleObjectUpgrade: an upgraded tenant's AssignmentRule object
// and field rows equal those of a tenant seeded after the upgrade, apart from
// tenant-specific ids.
func TestAssignmentRuleObjectUpgrade(t *testing.T) {
	p := testPool(t)
	ctx := t.Context()
	if err := up(ctx, p, manifest()[:1]); err != nil {
		t.Fatal(err)
	}
	productExec(t, p, "INSERT INTO tenants VALUES('rules-old')")
	if err := up(ctx, p, manifest()[:assignmentRulesAt(t)]); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := p.QueryRow(ctx, "SELECT count(*) FROM sc_catalog.objects WHERE tenant_id='rules-old' AND api_name='AssignmentRule'").Scan(&n); err != nil || n != 0 {
		t.Fatal("AssignmentRule before its migration", n, err)
	}
	if err := Up(ctx, p); err != nil {
		t.Fatal(err)
	}
	seedTenant(t, p, "rules-new")
	for _, query := range []string{
		"SELECT jsonb_agg(to_jsonb(o)-'id'-'tenant_id')::text FROM sc_catalog.objects o WHERE tenant_id=$1 AND api_name='AssignmentRule'",
		`SELECT jsonb_agg(jsonb_build_array(f.api_name,f.physical_column,f.definition,f.ordinal) ORDER BY f.ordinal,f.api_name)::text
 FROM sc_catalog.fields f JOIN sc_catalog.objects o ON o.tenant_id=f.tenant_id AND o.id=f.object_id WHERE o.tenant_id=$1 AND o.api_name='AssignmentRule'`,
	} {
		var old, fresh *string
		if err := p.QueryRow(ctx, query, "rules-old").Scan(&old); err != nil {
			t.Fatal(err)
		}
		if err := p.QueryRow(ctx, query, "rules-new").Scan(&fresh); err != nil {
			t.Fatal(err)
		}
		if old == nil || fresh == nil || *old != *fresh {
			t.Fatalf("upgraded and fresh catalogs differ:\n%v\n%v", old, fresh)
		}
	}
	if err := inTenant(p, "rules-old", func(tx pgx.Tx) error {
		s, err := metadata.Load(ctx, tx, "rules-old")
		if err != nil {
			return err
		}
		o, err := s.Object("AssignmentRule")
		if err != nil {
			return err
		}
		var names []string
		for _, f := range o.Fields {
			names = append(names, f.Name)
		}
		if o.Prefix != "01Q" || o.Createable || o.Updateable || o.Deletable || !o.Queryable || !slices.Equal(names, []string{"Id", "Name", "Active", "SobjectType"}) {
			t.Errorf("loaded object %+v fields %v", o, names)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}

// TestAssignmentRulesOneActive: one active rule per object (D76-04), whatever
// the object name's case; other objects and inactive rules are not counted.
func TestAssignmentRulesOneActive(t *testing.T) {
	p := testPool(t)
	ctx := t.Context()
	if err := Up(ctx, p); err != nil {
		t.Fatal(err)
	}
	productExec(t, p, "INSERT INTO tenants(id) VALUES('one'),('two')",
		`INSERT INTO sc_setup.assignment_rules(tenant_id,id,sobject_type,name,position,active) VALUES
 ('one','01Q000000000001AAA','Lead','First',0,true),
 ('one','01Q000000000002AAA','Lead','Second',1,false),
 ('one','01Q000000000003AAA','Case','Cases',0,true),
 ('two','01Q000000000004AAA','Lead','Other tenant',0,true)`)
	for _, bad := range []string{
		"INSERT INTO sc_setup.assignment_rules(tenant_id,id,sobject_type,name,position,active) VALUES('one','01Q000000000005AAA','lead','Third',2,true)",
		"UPDATE sc_setup.assignment_rules SET active=true WHERE tenant_id='one' AND id='01Q000000000002AAA'",
	} {
		if _, err := p.Exec(ctx, bad); sqlState(err) != "23505" {
			t.Fatal(bad, err)
		}
	}
}

// catalogTenantBeforeRules creates tenant with a full catalog and migrates up
// to just before the assignment rules migration.
func catalogTenantBeforeRules(t *testing.T, p *pgxpool.Pool, tenant string) {
	t.Helper()
	if err := up(t.Context(), p, manifest()[:1]); err != nil {
		t.Fatal(err)
	}
	productExec(t, p, "INSERT INTO tenants VALUES('"+tenant+"')")
	if err := up(t.Context(), p, manifest()[:assignmentRulesAt(t)]); err != nil {
		t.Fatal(err)
	}
}

// TestAssignmentRulesBadFileKeepsCatalog: a well-formed file whose second
// rule doesn't fit the tables leaves no rule at all, not the first one, and
// the tenant still gets the AssignmentRule object.
func TestAssignmentRulesBadFileKeepsCatalog(t *testing.T) {
	p := testPool(t)
	ctx := t.Context()
	catalogTenantBeforeRules(t, p, "rules-bad")
	flowStorageSeed(t, p, "rules-bad", "AssignmentRules", "Lead", []byte(`<?xml version="1.0" encoding="UTF-8"?>
<AssignmentRules xmlns="http://soap.sforce.com/2006/04/metadata">
    <assignmentRule><fullName>Fits</fullName><active>true</active>
        <ruleEntry><assignedTo>fits.owner@example.com</assignedTo></ruleEntry></assignmentRule>
    <assignmentRule><fullName>Role</fullName>
        <ruleEntry><assignedTo>Synthetic_Role</assignedTo><assignedToType>Role</assignedToType></ruleEntry></assignmentRule>
</AssignmentRules>`))
	if err := Up(ctx, p); err != nil {
		t.Fatal(err)
	}
	var got string
	if err := p.QueryRow(ctx, `SELECT concat_ws(';',
  (SELECT count(*) FROM sc_setup.assignment_rules WHERE tenant_id='rules-bad'),
  (SELECT count(*) FROM sc_setup.assignment_rule_entries WHERE tenant_id='rules-bad'),
  (SELECT count(*) FROM sc_catalog.objects WHERE tenant_id='rules-bad' AND api_name='AssignmentRule' AND prefix='01Q'))`).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != "0;0;1" {
		t.Fatalf("rules;entries;catalog objects = %s, want 0;0;1", got)
	}
}

// TestAssignmentRulePrefixClash: a custom object that already holds 01Q stops
// the migration with a message naming the tenant and the object.
func TestAssignmentRulePrefixClash(t *testing.T) {
	p := testPool(t)
	catalogTenantBeforeRules(t, p, "rules-clash")
	productExec(t, p, `INSERT INTO sc_catalog.objects(id,tenant_id,api_name,label,plural_label,standard,physical_schema,physical_table,prefix,searchable)
 VALUES(md5('object:rules-clash:Clash__c'),'rules-clash','Clash__c','Clash','Clashes',false,'sc_custom','clash','01Q',false)`)
	err := Up(t.Context(), p)
	if err == nil || !strings.Contains(err.Error(), "rules-clash") || !strings.Contains(err.Error(), "Clash__c") || !strings.Contains(err.Error(), "01Q") {
		t.Fatalf("Up = %v, want the 01Q clash named", err)
	}
}
