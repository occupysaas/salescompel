package migration

import (
	"bytes"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// A small synthetic record-triggered flow in the documented Metadata API shape.
const flowStorageRecordTriggered = `<?xml version="1.0" encoding="UTF-8"?>
<Flow xmlns="http://soap.sforce.com/2006/04/metadata">
    <apiVersion>62.0</apiVersion>
    <description>Stamps updated accounts</description>
    <label>Account Stamp</label>
    <processType>AutoLaunchedFlow</processType>
    <runInMode>DefaultMode</runInMode>
    <start>
        <locationX>50</locationX>
        <locationY>0</locationY>
        <object>Account</object>
        <recordTriggerType>Update</recordTriggerType>
        <triggerType>RecordAfterSave</triggerType>
    </start>
    <status>Active</status>
    <triggerOrder>10</triggerOrder>
</Flow>
`

func flowStorageXML(label string) []byte {
	return []byte(`<Flow xmlns="http://soap.sforce.com/2006/04/metadata"><label>` + label +
		`</label><processType>AutoLaunchedFlow</processType><status>Draft</status></Flow>`)
}

func flowStorageSeed(t *testing.T, p *pgxpool.Pool, tenant, typ, name string, content []byte) {
	t.Helper()
	if _, err := p.Exec(t.Context(), `INSERT INTO sc_setup.metadata_components(tenant_id,type,full_name,path,content,sha256,modified_by) VALUES($1,$2,$3,'path',$4,$5,'actor')`,
		tenant, typ, name, content, "sha-"+tenant+"-"+typ+"-"+name); err != nil {
		t.Fatal(err)
	}
}

func TestFlowStorageMigration(t *testing.T) {
	p := testPool(t)
	ctx := t.Context()
	if err := up(ctx, p, manifest()[:flowStorageAt(t)]); err != nil {
		t.Fatal(err)
	}
	productExec(t, p, "INSERT INTO tenants(id) VALUES('a'),('b')")
	nonUTF8 := []byte{'<', 'F', 'l', 'o', 'w', 0xff, 0xfe, '/', '>'}
	flows := map[string][]byte{
		"A": []byte(flowStorageRecordTriggered), "B": flowStorageXML("B four"), "B-2": flowStorageXML("B two"), "b-3": flowStorageXML("b three"),
		"C": []byte("not xml <"), "D": []byte("<Flow/>"), "E": nonUTF8,
	}
	for name, content := range flows {
		flowStorageSeed(t, p, "a", "Flow", name, content)
	}
	defA := []byte(`<?xml version="1.0" encoding="UTF-8"?>
<FlowDefinition xmlns="http://soap.sforce.com/2006/04/metadata"><activeVersionNumber>1</activeVersionNumber></FlowDefinition>
`)
	defZ := []byte(`<FlowDefinition xmlns="http://soap.sforce.com/2006/04/metadata"><description>Only a definition</description><masterLabel>Zed</masterLabel></FlowDefinition>`)
	flowStorageSeed(t, p, "a", "FlowDefinition", "A", defA)
	flowStorageSeed(t, p, "a", "FlowDefinition", "Z", defZ)
	flowStorageSeed(t, p, "a", "ApexClass", "Keep", []byte("class Keep {}"))
	flowStorageSeed(t, p, "b", "Flow", "A", flowStorageXML("Other tenant"))
	if err := Up(ctx, p); err != nil {
		t.Fatal(err)
	}

	// A: version 1, every parsed field, declared Active but not active.
	var number int
	var content []byte
	var sha, by string
	var status, label, description, process, trigger, recordTrigger, object, mode, apiVersion *string
	var order *int
	if err := p.QueryRow(ctx, `SELECT v.version_number,v.content,v.sha256,v.deployed_by,v.declared_status,v.label,v.description,v.process_type,
  v.trigger_type,v.record_trigger_type,v.trigger_object,v.trigger_order,v.run_in_mode,v.api_version
 FROM sc_catalog.flow_versions v JOIN sc_catalog.flow_definitions d ON d.tenant_id=v.tenant_id AND d.id=v.definition_id
 WHERE d.tenant_id='a' AND d.api_name='A'`).Scan(&number, &content, &sha, &by, &status, &label, &description, &process,
		&trigger, &recordTrigger, &object, &order, &mode, &apiVersion); err != nil {
		t.Fatal(err)
	}
	str := func(s *string) string {
		if s == nil {
			return "<nil>"
		}
		return *s
	}
	if number != 1 || !bytes.Equal(content, flows["A"]) || sha != "sha-a-Flow-A" || by != "actor" || str(status) != "Active" ||
		str(label) != "Account Stamp" || str(description) != "Stamps updated accounts" || str(process) != "AutoLaunchedFlow" ||
		str(trigger) != "RecordAfterSave" || str(recordTrigger) != "Update" || str(object) != "Account" ||
		order == nil || *order != 10 || str(mode) != "DefaultMode" || str(apiVersion) != "62.0" {
		t.Fatal(number, sha, by, str(status), str(label), str(description), str(process), str(trigger), str(recordTrigger), str(object), order, str(mode), str(apiVersion))
	}

	// B-2, b-3 and B are versions 2, 3 and 4 of one flow named B.
	var names string
	if err := p.QueryRow(ctx, `SELECT string_agg(api_name,',') FROM sc_catalog.flow_definitions WHERE tenant_id='a' AND lower(api_name)='b'`).Scan(&names); err != nil || names != "B" {
		t.Fatal(names, err)
	}
	rows, err := p.Query(ctx, `SELECT v.version_number,v.content,v.label FROM sc_catalog.flow_versions v
 JOIN sc_catalog.flow_definitions d ON d.tenant_id=v.tenant_id AND d.id=v.definition_id
 WHERE d.tenant_id='a' AND d.api_name='B' ORDER BY v.version_number`)
	if err != nil {
		t.Fatal(err)
	}
	type version struct {
		number  int
		content []byte
		label   *string
	}
	got, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (version, error) {
		var v version
		err := r.Scan(&v.number, &v.content, &v.label)
		return v, err
	})
	if err != nil {
		t.Fatal(err)
	}
	want := []struct {
		number int
		name   string
		label  string
	}{{2, "B-2", "B two"}, {3, "b-3", "b three"}, {4, "B", "B four"}}
	if len(got) != len(want) {
		t.Fatal(got)
	}
	for i, w := range want {
		if got[i].number != w.number || !bytes.Equal(got[i].content, flows[w.name]) || str(got[i].label) != w.label {
			t.Fatal(i, got[i].number, string(got[i].content), str(got[i].label))
		}
	}

	// C, D and E move as version 1 with their exact bytes and no parsed fields.
	for _, name := range []string{"C", "D", "E"} {
		var count, parsed int
		if err := p.QueryRow(ctx, `SELECT count(*),min(v.version_number),(array_agg(v.content))[1],
  max(num_nonnulls(v.declared_status,v.label,v.description,v.process_type,v.trigger_type,v.record_trigger_type,v.trigger_object,v.trigger_order,v.run_in_mode,v.api_version))
 FROM sc_catalog.flow_versions v JOIN sc_catalog.flow_definitions d ON d.tenant_id=v.tenant_id AND d.id=v.definition_id
 WHERE d.tenant_id='a' AND d.api_name=$1`, name).Scan(&count, &number, &content, &parsed); err != nil {
			t.Fatal(name, err)
		}
		if count != 1 || number != 1 || !bytes.Equal(content, flows[name]) || parsed != 0 {
			t.Fatal(name, count, number, content, parsed)
		}
	}

	// The FlowDefinition files are kept; Z has no versions.
	for name, file := range map[string][]byte{"A": defA, "Z": defZ} {
		var stored []byte
		var digest string
		var versions int
		if err := p.QueryRow(ctx, `SELECT d.definition_file,d.definition_sha256,(SELECT count(*) FROM sc_catalog.flow_versions v WHERE v.tenant_id=d.tenant_id AND v.definition_id=d.id)
 FROM sc_catalog.flow_definitions d WHERE d.tenant_id='a' AND d.api_name=$1`, name).Scan(&stored, &digest, &versions); err != nil {
			t.Fatal(name, err)
		}
		if !bytes.Equal(stored, file) || digest != "sha-a-FlowDefinition-"+name || (name == "Z") != (versions == 0) {
			t.Fatal(name, string(stored), digest, versions)
		}
	}
	if err := p.QueryRow(ctx, `SELECT label FROM sc_catalog.flow_definitions WHERE tenant_id='a' AND api_name='Z'`).Scan(&label); err != nil || str(label) != "Zed" {
		t.Fatal(str(label), err)
	}

	// Nothing is active, nothing stays behind, ids carry their prefixes, and
	// the second tenant's flow moved under that tenant.
	var summary string
	if err := p.QueryRow(ctx, `SELECT concat_ws(';',
  (SELECT count(*) FROM sc_catalog.flow_definitions WHERE active_version IS NOT NULL),
  (SELECT string_agg(tenant_id||':'||type||':'||full_name,',' ORDER BY tenant_id,type,full_name) FROM sc_setup.metadata_components),
  (SELECT string_agg(tenant_id||':'||api_name,',' ORDER BY tenant_id,api_name COLLATE "C") FROM sc_catalog.flow_definitions),
  (SELECT count(*) FROM sc_catalog.flow_versions),
  (SELECT bool_and(id ~ '^300[0-9A-Za-z]{15}$' AND substr(id,16)=sc_setup.id_checksum(left(id,15))) FROM sc_catalog.flow_definitions),
  (SELECT bool_and(id ~ '^301[0-9A-Za-z]{15}$' AND substr(id,16)=sc_setup.id_checksum(left(id,15))) FROM sc_catalog.flow_versions),
  (SELECT v.label FROM sc_catalog.flow_versions v JOIN sc_catalog.flow_definitions d ON d.tenant_id=v.tenant_id AND d.id=v.definition_id
    WHERE v.tenant_id='b' AND d.api_name='A' AND v.version_number=1))`).Scan(&summary); err != nil {
		t.Fatal(err)
	}
	if summary != "0;a:ApexClass:Keep;a:A,a:B,a:C,a:D,a:E,a:Z,b:A;8;t;t;Other tenant" {
		t.Fatal(summary)
	}
}

func TestFlowStorageIsolation(t *testing.T) {
	p := testPool(t)
	ctx := t.Context()
	if err := Up(ctx, p); err != nil {
		t.Fatal(err)
	}
	productExec(t, p, "INSERT INTO tenants(id) VALUES('t1'),('t2')",
		"INSERT INTO sc_catalog.flow_definitions(tenant_id,id,api_name) VALUES('t1','300000000000001AAA','One'),('t2','300000000000002AAA','Two')",
		`INSERT INTO sc_catalog.flow_versions(tenant_id,id,definition_id,version_number,content,sha256,deployed_by) VALUES
 ('t1','301000000000001AAA','300000000000001AAA',1,convert_to('<Flow/>','UTF8'),'s','actor'),
 ('t2','301000000000002AAA','300000000000002AAA',1,convert_to('<Flow/>','UTF8'),'s','actor')`)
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
	defer func() { tx.Rollback(ctx) }()
	for _, table := range []string{"sc_catalog.flow_definitions", "sc_catalog.flow_versions"} {
		var seen string
		if err := tx.QueryRow(ctx, "SELECT coalesce(string_agg(tenant_id,','),'') FROM "+table).Scan(&seen); err != nil || seen != "t1" {
			t.Fatal(table, seen, err)
		}
	}
	if _, err := tx.Exec(ctx, "INSERT INTO sc_catalog.flow_definitions(tenant_id,id,api_name) VALUES('t1','300000000000003AAA','Three')"); sqlState(err) != "42501" {
		t.Fatal(err)
	}
	tx.Rollback(ctx)
	tx = asRecords()
	if _, err := tx.Exec(ctx, `INSERT INTO sc_catalog.flow_versions(tenant_id,id,definition_id,version_number,content,sha256,deployed_by)
 VALUES('t1','301000000000003AAA','300000000000001AAA',2,convert_to('<Flow/>','UTF8'),'s','actor')`); sqlState(err) != "42501" {
		t.Fatal(err)
	}
}

func TestFlowStorageActiveVersionKey(t *testing.T) {
	p := testPool(t)
	ctx := t.Context()
	if err := Up(ctx, p); err != nil {
		t.Fatal(err)
	}
	productExec(t, p, "INSERT INTO tenants(id) VALUES('k')",
		"INSERT INTO sc_catalog.flow_definitions(tenant_id,id,api_name) VALUES('k','300000000000001AAA','One'),('k','300000000000002AAA','Two')",
		`INSERT INTO sc_catalog.flow_versions(tenant_id,id,definition_id,version_number,content,sha256,deployed_by) VALUES
 ('k','301000000000001AAA','300000000000001AAA',1,convert_to('<Flow/>','UTF8'),'s','actor'),
 ('k','301000000000002AAA','300000000000002AAA',1,convert_to('<Flow/>','UTF8'),'s','actor')`,
		"UPDATE sc_catalog.flow_definitions SET active_version=1 WHERE tenant_id='k'")
	// The active version can't be deleted, and a missing version can't be active.
	if _, err := p.Exec(ctx, "DELETE FROM sc_catalog.flow_versions WHERE tenant_id='k' AND id='301000000000001AAA'"); sqlState(err) != "23503" {
		t.Fatal(err)
	}
	if _, err := p.Exec(ctx, "UPDATE sc_catalog.flow_definitions SET active_version=2 WHERE tenant_id='k' AND id='300000000000001AAA'"); sqlState(err) != "23503" {
		t.Fatal(err)
	}
	// Deleting a definition, or the tenant, still removes an active flow.
	productExec(t, p, "DELETE FROM sc_catalog.flow_definitions WHERE tenant_id='k' AND id='300000000000002AAA'",
		"DELETE FROM tenants WHERE id='k'")
	var left int
	if err := p.QueryRow(ctx, "SELECT (SELECT count(*) FROM sc_catalog.flow_definitions)+(SELECT count(*) FROM sc_catalog.flow_versions)").Scan(&left); err != nil || left != 0 {
		t.Fatal(left, err)
	}
}

// TestFlowStorageJobKind: the metadata worker accepts flow activation jobs,
// and the kind check still refuses any other unknown kind.
func TestFlowStorageJobKind(t *testing.T) {
	p := testPool(t)
	ctx := t.Context()
	if err := Up(ctx, p); err != nil {
		t.Fatal(err)
	}
	productExec(t, p, "INSERT INTO tenants(id) VALUES('j')",
		`INSERT INTO sc_setup.metadata_jobs(tenant_id,id,kind,status,created_by,options) VALUES('j','job1','flow-activation','Pending','actor','{"apiName":"X","version":1}')`)
	if _, err := p.Exec(ctx, "INSERT INTO sc_setup.metadata_jobs(tenant_id,id,kind,status,created_by) VALUES('j','job2','other','Pending','actor')"); sqlState(err) != "23514" {
		t.Fatal(err)
	}
}

// TestFlowStorageCaseCollisions: names that differ only in case are one flow
// (Q66-04). Rows that share a number, or are both bare, are numbered in
// deploy order, the latest bare spelling names the flow, and of two
// FlowDefinition files the one deployed last is kept.
func TestFlowStorageCaseCollisions(t *testing.T) {
	p := testPool(t)
	ctx := t.Context()
	if err := up(ctx, p, manifest()[:flowStorageAt(t)]); err != nil {
		t.Fatal(err)
	}
	productExec(t, p, "INSERT INTO tenants(id) VALUES('c')")
	seed := func(typ, name, at string, content []byte) {
		if _, err := p.Exec(ctx, `INSERT INTO sc_setup.metadata_components(tenant_id,type,full_name,path,content,sha256,modified_by,modified_at) VALUES('c',$1,$2,'path',$3,'sha','actor',$4)`,
			typ, name, content, at); err != nil {
			t.Fatal(err)
		}
	}
	seed("Flow", "Foo", "2026-01-02T00:00:00Z", flowStorageXML("Foo newer"))
	seed("Flow", "foo", "2026-01-01T00:00:00Z", flowStorageXML("foo older"))
	seed("Flow", "Bar-2", "2026-01-02T00:00:00Z", flowStorageXML("Bar-2 newer"))
	seed("Flow", "bar-2", "2026-01-01T00:00:00Z", flowStorageXML("bar-2 older"))
	seed("Flow", "Qux", "2026-01-01T00:00:00Z", flowStorageXML("Qux older"))
	seed("Flow", "qux", "2026-01-02T00:00:00Z", flowStorageXML("qux newer"))
	seed("FlowDefinition", "Foo", "2026-01-01T00:00:00Z", []byte("<FlowDefinition>older</FlowDefinition>"))
	seed("FlowDefinition", "foo", "2026-01-02T00:00:00Z", []byte("<FlowDefinition>newer</FlowDefinition>"))
	if err := Up(ctx, p); err != nil {
		t.Fatal(err)
	}
	var got string
	if err := p.QueryRow(ctx, `SELECT string_agg(d.api_name||':'||v.version_number||':'||v.label||':'||coalesce(convert_from(d.definition_file,'UTF8'),'-'),',' ORDER BY d.api_name COLLATE "C",v.version_number)
 FROM sc_catalog.flow_definitions d JOIN sc_catalog.flow_versions v ON v.tenant_id=d.tenant_id AND v.definition_id=d.id WHERE d.tenant_id='c'`).Scan(&got); err != nil {
		t.Fatal(err)
	}
	want := "Bar:2:bar-2 older:-,Bar:3:Bar-2 newer:-,Foo:1:foo older:<FlowDefinition>newer</FlowDefinition>,Foo:2:Foo newer:<FlowDefinition>newer</FlowDefinition>,qux:1:Qux older:-,qux:2:qux newer:-"
	if got != want {
		t.Fatalf("flows = %s", got)
	}
	var left, definitions int
	if err := p.QueryRow(ctx, `SELECT (SELECT count(*) FROM sc_setup.metadata_components WHERE tenant_id='c'),(SELECT count(*) FROM sc_catalog.flow_definitions WHERE tenant_id='c')`).Scan(&left, &definitions); err != nil {
		t.Fatal(err)
	}
	if left != 0 || definitions != 3 {
		t.Fatal(left, definitions)
	}
}

// flowStorageAt is the manifest index of the flow storage migration, so the
// tests stay right when it is renumbered at merge.
func flowStorageAt(t *testing.T) int {
	t.Helper()
	isFlow := func(c change) bool { return c.entry.Name == "flow storage" }
	m := manifest()
	at := slices.IndexFunc(m, isFlow)
	if at < 0 || slices.IndexFunc(m[at+1:], isFlow) >= 0 {
		t.Fatal("no single flow storage migration in the manifest")
	}
	return at
}
