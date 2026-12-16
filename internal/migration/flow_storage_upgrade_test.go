package migration

import (
	"crypto/sha256"
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/flow"
)

// TestFlowStorageUpgradeEqualsFresh: a tenant whose flows were stored before
// the flow storage migration (X-1, X-2, X and a FlowDefinition) ends up as one that deploys the
// same files fresh, through the calls the deploy's apply step makes in its
// order (X-n by n, then X, then the definition). Ids and times are ignored.
// The other flows hold what the migration's XMLTABLE and flow.Parse must read
// alike: repeated and empty elements, nested text, and trigger orders with
// white space, a sign or more than nine digits; definition Y has a bad
// activeVersionNumber, which a deploy refuses but the migration keeps.
func TestFlowStorageUpgradeEqualsFresh(t *testing.T) {
	p := testPool(t)
	ctx := t.Context()
	if err := up(ctx, p, manifest()[:flowStorageAt(t)]); err != nil {
		t.Fatal(err)
	}
	productExec(t, p, "INSERT INTO tenants(id) VALUES('upgraded'),('fresh')")
	const ns = `<Flow xmlns="http://soap.sforce.com/2006/04/metadata">`
	order := func(s string) []byte {
		return []byte(ns + `<label>` + s + `</label><triggerOrder>` + s + `</triggerOrder></Flow>`)
	}
	files := []struct {
		name    string
		content []byte
	}{{"X-1", flowStorageXML("one")}, {"X-2", flowStorageXML("two")}, {"X", []byte(flowStorageRecordTriggered)},
		{"Y", []byte(ns + `<label>Y first</label><label>Y second</label><description></description><processType> AutoLaunchedFlow </processType>` +
			`<start><object>Lead</object><object>Account</object><triggerType/></start><start><object>Case</object></start>` +
			"<triggerOrder>\n 12\t</triggerOrder><triggerOrder>13</triggerOrder><status>Draft</status><runInMode>a<x>b</x>c</runInMode></Flow>")},
		{"T", order("1234567890")}, {"U", order("-1")}, {"V", order("4294967296")}, {"W", order("+5")}, {"Z", order("000000009")}}
	def := []byte(`<FlowDefinition xmlns="http://soap.sforce.com/2006/04/metadata"><activeVersionNumber>3</activeVersionNumber><masterLabel>Ex</masterLabel></FlowDefinition>`)
	defY := []byte(`<FlowDefinition xmlns="http://soap.sforce.com/2006/04/metadata"><activeVersionNumber>two</activeVersionNumber>` +
		`<description></description><masterLabel>Why</masterLabel><masterLabel>Not this</masterLabel></FlowDefinition>`)
	// Stored as the deploy stored them before that migration: the sha256 in hex.
	seed := func(typ, name string, content []byte) {
		if _, err := p.Exec(ctx, `INSERT INTO sc_setup.metadata_components(tenant_id,type,full_name,path,content,sha256,modified_by) VALUES('upgraded',$1,$2,'path',$3,$4,'actor')`,
			typ, name, content, fmt.Sprintf("%x", sha256.Sum256(content))); err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range files {
		seed("Flow", f.name, f.content)
	}
	seed("FlowDefinition", "X", def)
	seed("FlowDefinition", "Y", defY)
	if err := Up(ctx, p); err != nil {
		t.Fatal(err)
	}

	err := pgx.BeginFunc(ctx, p, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SET LOCAL ROLE salescompel_owner"); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id','fresh',true)"); err != nil {
			return err
		}
		for _, f := range files[:2] {
			if err := flow.PutVersion(ctx, tx, "X", int(f.name[2]-'0'), f.content, "actor"); err != nil {
				return err
			}
		}
		for _, f := range files[2:] {
			if _, _, err := flow.AddVersion(ctx, tx, f.name, f.content, "actor"); err != nil {
				return err
			}
		}
		if err := flow.PutDefinitionFile(ctx, tx, "Y", defY); err != nil {
			return err
		}
		// The definition asks for version 3, which the empty registry refuses.
		if err := flow.PutDefinitionFile(ctx, tx, "X", def); err != nil {
			return err
		}
		r, err := flow.Activate(ctx, tx, "X", 3)
		if err == nil && r.Supported {
			err = fmt.Errorf("activated: %+v", r)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}

	state := func(tenant string) string {
		t.Helper()
		var s string
		// row(...)::text keeps NULLs apart from empty and from each other;
		// every definition of the tenant is compared, in name order.
		err := p.QueryRow(ctx, `SELECT count(*)||' '||coalesce(string_agg(row(d.api_name,d.label,d.description,d.active_version,
 encode(d.definition_file,'hex'),d.definition_sha256,
 (SELECT string_agg(row(v.version_number,encode(v.content,'hex'),v.sha256,v.declared_status,v.label,v.description,v.process_type,
   v.trigger_type,v.record_trigger_type,v.trigger_object,v.trigger_order,v.run_in_mode,v.api_version,v.deployed_by)::text,' ' ORDER BY v.version_number)
  FROM sc_catalog.flow_versions v WHERE v.tenant_id=d.tenant_id AND v.definition_id=d.id))::text,' ' ORDER BY lower(d.api_name COLLATE "C") COLLATE "C"),'')
 FROM sc_catalog.flow_definitions d WHERE d.tenant_id=$1`, tenant).Scan(&s)
		if err != nil {
			t.Fatal(tenant, err)
		}
		return s
	}
	upgraded, fresh := state("upgraded"), state("fresh")
	if upgraded != fresh {
		t.Fatalf("upgraded and fresh tenants differ:\nupgraded %s\nfresh    %s", upgraded, fresh)
	}
	// The values both sides read, so neither can drop a field unnoticed.
	var got string
	if err := p.QueryRow(ctx, `SELECT string_agg(d.api_name||'|'||concat_ws('|',coalesce(d.label,'-'),coalesce(d.description,'-'),
  coalesce(v.label,'-'),coalesce(v.description,'-'),coalesce(v.process_type,'-'),coalesce(v.trigger_type,'-'),
  coalesce(v.trigger_object,'-'),coalesce(v.trigger_order::text,'-'),coalesce(v.declared_status,'-'),coalesce(v.run_in_mode,'-')),
  ',' ORDER BY d.api_name COLLATE "C")
 FROM sc_catalog.flow_definitions d JOIN sc_catalog.flow_versions v ON v.tenant_id=d.tenant_id AND v.definition_id=d.id
 WHERE d.tenant_id='upgraded' AND d.api_name<>'X'`).Scan(&got); err != nil {
		t.Fatal(err)
	}
	want := "T|-|-|1234567890|-|-|-|-|-|-|-,U|-|-|-1|-|-|-|-|-|-|-,V|-|-|4294967296|-|-|-|-|-|-|-,W|-|-|+5|-|-|-|-|-|-|-," +
		"Y|Why|-|Y first|-| AutoLaunchedFlow |-|Lead|12|Draft|abc,Z|-|-|000000009|-|-|-|-|9|-|-"
	if got != want {
		t.Fatalf("parsed fields\n got %s\nwant %s", got, want)
	}
}
