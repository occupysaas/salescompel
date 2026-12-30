package migration

import (
	"context"
	"fmt"
	"reflect"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/recordid"
	"salescompel/internal/workflow"
)

// outboundTables are the Plan 98 tables, both for the records role.
var outboundTables = []string{"outbound_messages", "outbound_deliveries"}

// outboundUpgradeFiles are Workflow files as a tenant stored them before Plan
// 73 parsed them: with a default namespace, a prefix, entities and CDATA.
var outboundUpgradeFiles = map[string]string{
	"Opportunity": `<?xml version="1.0" encoding="UTF-8"?>
<Workflow xmlns="http://soap.sforce.com/2006/04/metadata">
 <outboundMessages><fullName>Order_Sent</fullName><apiVersion>65.0</apiVersion><description>A &lt;b&gt; &amp; c</description>
  <endpointUrl>https://example.com/hook?a=1&amp;b=2</endpointUrl><fields>Id</fields><fields>Name</fields>
  <includeSessionId>true</includeSessionId><integrationUser>sender@example.com</integrationUser><name><![CDATA[Order & sent]]></name>
  <protected>false</protected><useDeadLetterQueue>true</useDeadLetterQueue></outboundMessages>
 <outboundMessages><fullName>Bare</fullName></outboundMessages>
 <tasks><fullName>Call</fullName><assignedToType>owner</assignedToType><subject>Call</subject></tasks>
</Workflow>`,
	"Account": `<m:Workflow xmlns:m="http://soap.sforce.com/2006/04/metadata"><m:outboundMessages><m:fullName>Order_Sent</m:fullName>` +
		`<m:apiVersion>65.0</m:apiVersion><m:endpointUrl>https://example.com/account</m:endpointUrl><m:fields>Name</m:fields>` +
		`<m:integrationUser>sender@example.com</m:integrationUser><m:name>Account sent</m:name></m:outboundMessages></m:Workflow>`,
}

// TestOutboundUpgrade: a message stored before Plan 98 gets a row with its
// switch off and no check result, what Plan 73's backfill stored of it loads
// with every field, and a job that was waiting is held. The migrations run on
// the operator's login, which forced row-level security applies to.
func TestOutboundUpgrade(t *testing.T) {
	p := testPool(t)
	operator := operatorPool(t, p)
	ctx := t.Context()
	at := func(name string) int {
		i := slices.IndexFunc(manifest(), func(c change) bool { return c.entry.Name == name })
		if i < 0 {
			t.Fatalf("no %s migration in the manifest", name)
		}
		return i
	}
	step := func(n int) {
		t.Helper()
		if err := up(ctx, operator, manifest()[:n]); err != nil {
			t.Fatal(err)
		}
	}
	step(1)
	productExec(t, p, "INSERT INTO tenants(id) VALUES('upgraded'),('second'),('without')")
	step(at("workflow rules"))
	store := func(tenant, object string) {
		t.Helper()
		if err := execIn(p, tenant, `INSERT INTO sc_setup.metadata_components(tenant_id,type,full_name,path,content,sha256,modified_by)
			VALUES($1,'Workflow',$2,'workflows/'||$2||'.workflow',$3,'x','fixture')`, tenant, object, []byte(outboundUpgradeFiles[object])); err != nil {
			t.Fatal(err)
		}
	}
	store("upgraded", "Opportunity")
	store("upgraded", "Account")
	store("second", "Account")
	step(at("outbound messages"))
	if err := execIn(p, "upgraded", "INSERT INTO sc_setup.metadata_jobs(id,tenant_id,kind,created_by,status) VALUES('waiting','upgraded','deploy','fixture','Pending')"); err != nil {
		t.Fatal(err)
	}
	if err := Up(ctx, operator); err != nil {
		t.Fatal(err)
	}
	seedTenant(t, p, "fresh")

	ids := map[string]bool{}
	for tenant, want := range map[string][]string{
		"upgraded": {"Account.Order_Sent", "Opportunity.Bare", "Opportunity.Order_Sent"},
		"second":   {"Account.Order_Sent"}, "without": nil, "fresh": nil,
	} {
		var got []string
		if err := inTenant(p, tenant, func(tx pgx.Tx) error {
			rows, err := tx.Query(ctx, `SELECT id,sobject_type||'.'||name,sending,runs FROM sc_flow.outbound_messages
				WHERE tenant_id=$1 ORDER BY (sobject_type||'.'||name) COLLATE "C"`, tenant)
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var id, name string
				var sending bool
				var runs *bool
				if err = rows.Scan(&id, &name, &sending, &runs); err != nil {
					return err
				}
				if sending || runs != nil {
					t.Errorf("%s %s: sending=%v, checked=%v", tenant, name, sending, runs != nil)
				}
				if normal, e := recordid.Normalize("04k", id); e != nil || normal != id || ids[id] {
					t.Errorf("%s %s: id %q, %v, used before: %v", tenant, name, id, e, ids[id])
				}
				ids[id] = true
				got = append(got, name)
			}
			return rows.Err()
		}); err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: messages %q, want %q", tenant, got, want)
		}
	}
	for object, file := range outboundUpgradeFiles {
		want, err := workflow.Parse(object, []byte(file))
		if err != nil {
			t.Fatal(err)
		}
		if err = inTenant(p, "upgraded", func(tx pgx.Tx) error {
			got, err := workflow.Load(ctx, tx, object)
			if err == nil && !reflect.DeepEqual(got.Messages, want.Messages) {
				t.Errorf("%s: stored %+v, parsed %+v", object, got.Messages, want.Messages)
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if m := want.Messages["Order_Sent"]; m.Invalid || m.Endpoint == "" || m.Label == "" || m.User == "" || len(m.Fields) == 0 {
			t.Errorf("%s: the file's own message is incomplete: %+v", object, m)
		}
	}
	var held bool
	if err := inTenant(p, "upgraded", func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SELECT hold_outbound FROM sc_setup.metadata_jobs WHERE tenant_id='upgraded' AND id='waiting'").Scan(&held)
	}); err != nil || !held {
		t.Errorf("the waiting job is held: %v, %v", held, err)
	}
}

const (
	insertOutboundMessage  = "INSERT INTO sc_flow.outbound_messages(tenant_id,id,sobject_type,name,sending) VALUES($1,$2,$3,$4,true)"
	insertOutboundDelivery = "INSERT INTO sc_flow.outbound_deliveries(tenant_id,id,message_id,record_id,expires_at) VALUES($1,$2,$3,'001000000000001AAA',now()+interval '1 day')"
)

// TestOutboundIsolation: on the records login no tenant reads, writes or
// names another's messages or deliveries; the identity login gets nothing; a
// name is unique per tenant and object in any case; deliveries go with their
// message, and both with their tenant.
func TestOutboundIsolation(t *testing.T) {
	admin := testPool(t)
	ctx := t.Context()
	if e := Up(ctx, admin); e != nil {
		t.Fatal(e)
	}
	productExec(t, admin, "INSERT INTO tenants(id) VALUES('t1'),('t2')")
	for _, table := range outboundTables {
		var ok bool
		if e := admin.QueryRow(ctx, `SELECT relrowsecurity AND relforcerowsecurity AND pg_get_userbyid(relowner)='salescompel_owner'
			AND (SELECT count(*)=1 AND bool_and(polname='tenant_isolation') FROM pg_policy WHERE polrelid=c.oid)
			AND (SELECT bool_and(has_table_privilege('salescompel_records',oid,priv)) FROM unnest(ARRAY['SELECT','INSERT','UPDATE','DELETE']) priv)
			AND NOT (SELECT bool_or(has_table_privilege('salescompel_identity',oid,priv)) FROM unnest(ARRAY['SELECT','INSERT','UPDATE','DELETE','TRUNCATE']) priv)
			FROM pg_class c WHERE oid=('sc_flow.'||$1)::regclass`, table).Scan(&ok); e != nil || !ok {
			t.Errorf("rules of sc_flow.%s: %v, %v", table, ok, e)
		}
	}
	records := recordsPool(t, admin)
	const message, second, delivery = "04k000000000001AAA", "04k000000000002AAA", "04l000000000001AAA"
	exec := func(want, what, tenant, sql string, args ...any) {
		t.Helper()
		if e := execIn(records, tenant, sql, args...); e != nil && sqlState(e) == "" || sqlState(e) != want {
			t.Errorf("%s: %v, want SQLSTATE %q", what, e, want)
		}
	}
	count := func(p *pgxpool.Pool, tenant, table string) (n int) {
		t.Helper()
		if e := inTenant(p, tenant, func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, "SELECT count(*) FROM sc_flow."+table).Scan(&n)
		}); e != nil {
			t.Fatal(e)
		}
		return n
	}
	exec("", "a message", "t1", insertOutboundMessage, "t1", message, "Account", "Sent")
	exec("", "a delivery", "t1", insertOutboundDelivery, "t1", delivery, message)
	for _, table := range outboundTables {
		if a, b := count(records, "t1", table), count(records, "t2", table); a != 1 || b != 0 {
			t.Errorf("%s: t1 reads %d rows and t2 %d, want 1 and 0", table, a, b)
		}
		exec("", "an update across tenants", "t2", "UPDATE sc_flow."+table+" SET created_at='2000-01-01' WHERE tenant_id='t1'")
		exec("", "a delete across tenants", "t2", "DELETE FROM sc_flow."+table+" WHERE tenant_id='t1'")
		var changed, total int
		if e := inTenant(records, "t1", func(tx pgx.Tx) error {
			return tx.QueryRow(ctx, "SELECT count(*) FILTER (WHERE created_at='2000-01-01'),count(*) FROM sc_flow."+table).Scan(&changed, &total)
		}); e != nil || changed != 0 || total != 1 {
			t.Errorf("%s after t2's writes: %d changed of %d, %v", table, changed, total, e)
		}
	}
	exec("42501", "a message written for another tenant", "t2", insertOutboundMessage, "t1", second, "Account", "Other")
	exec("42501", "a delivery written for another tenant", "t2", insertOutboundDelivery, "t1", "04l000000000002AAA", message)
	exec("23503", "a delivery naming another tenant's message", "t2", insertOutboundDelivery, "t2", "04l000000000002AAA", message)
	exec("23505", "a name in other case", "t1", insertOutboundMessage, "t1", second, "ACCOUNT", "SENT")
	exec("", "the name on another object", "t1", insertOutboundMessage, "t1", second, "Contact", "Sent")
	exec("", "the name and id in another tenant", "t2", insertOutboundMessage, "t2", message, "Account", "Sent")
	exec("", "its delivery", "t2", insertOutboundDelivery, "t2", delivery, message)

	exec("", "deleting the message", "t1", "DELETE FROM sc_flow.outbound_messages WHERE id=$1", message)
	if a, b := count(records, "t1", "outbound_deliveries"), count(records, "t2", "outbound_deliveries"); a != 0 || b != 1 {
		t.Errorf("deliveries after deleting t1's message: t1 %d, t2 %d, want 0 and 1", a, b)
	}
	productExec(t, admin, "DELETE FROM tenants WHERE id='t2'")
	for _, table := range outboundTables {
		if n := count(records, "t2", table); n != 0 {
			t.Errorf("%s after deleting the tenant: %d rows", table, n)
		}
	}
}

// TestOutboundNameKey: a message's row and its definition agree on which names
// are the same. Whether that holds for a name outside ASCII depends on the
// database's collation, so the two tables are compared with each other.
func TestOutboundNameKey(t *testing.T) {
	p := testPool(t)
	if e := Up(t.Context(), p); e != nil {
		t.Fatal(e)
	}
	productExec(t, p, "INSERT INTO tenants(id) VALUES('t1')")
	for i, tc := range []struct{ object, name, state string }{
		{"Account", "Sent", ""}, {"ACCOUNT", "sENT", "23505"}, {"Contact", "Sent", ""},
		{"Account", "Été", ""}, {"Account", "ÉTÉ", "either"}, {"Account", "Invite", ""}, {"Account", "invite", "either"},
	} {
		action := sqlState(execIn(p, "t1", `INSERT INTO sc_setup.workflow_actions(tenant_id,sobject_type,kind,name,payload,source)
			VALUES('t1',$1,'OutboundMessage',$2,'{}','')`, tc.object, tc.name))
		row := sqlState(execIn(p, "t1", insertOutboundMessage, "t1", fmt.Sprintf("04k00000000000%dAAA", i), tc.object, tc.name))
		if action != row || row != "" && row != "23505" || tc.state != "either" && row != tc.state {
			t.Errorf("%s.%s: the definition gives %q and the row %q, want %q", tc.object, tc.name, action, row, tc.state)
		}
	}
}

// TestOutboundChecks: each column refuses a value outside its CHECK, and a
// lease belongs to a delivery that is being sent.
func TestOutboundChecks(t *testing.T) {
	admin := testPool(t)
	ctx := context.Background()
	if e := Up(ctx, admin); e != nil {
		t.Fatal(e)
	}
	productExec(t, admin, "INSERT INTO tenants(id) VALUES('t1')")
	records := recordsPool(t, admin)
	const message, delivery = "04k000000000001AAA", "04l000000000001AAA"
	if e := execIn(records, "t1", insertOutboundMessage, "t1", message, "Account", "Sent"); e != nil {
		t.Fatal(e)
	}
	if e := execIn(records, "t1", insertOutboundDelivery, "t1", delivery, message); e != nil {
		t.Fatal(e)
	}
	const lease = "lease_owner='w',lease_until=now()"
	for _, tc := range []struct{ table, set, state string }{
		{"messages", "id='04l000000000001AAA'", "23514"}, {"messages", "id='04k1'", "23514"},
		{"messages", "sending=NULL", "23502"}, {"messages", "runs=false", ""}, {"messages", "runs=NULL", ""},
		{"deliveries", "id='04k000000000001AAA'", "23514"}, {"deliveries", "id='04l1'", "23514"},
		{"deliveries", "attempts=-1", "23514"}, {"deliveries", "expires_at=NULL", "23502"},
		{"deliveries", "state='sent'", "23514"}, {"deliveries", "state='failed'", ""}, {"deliveries", "state='pending'", ""},
		{"deliveries", "last_error='https://example.com/?token=1'", "23514"}, {"deliveries", "last_error='ack'", ""},
		{"deliveries", "last_status=99", "23514"}, {"deliveries", "last_status=1000", "23514"}, {"deliveries", "last_status=503", ""},
		{"deliveries", lease, "23514"}, {"deliveries", "state='failed'," + lease, "23514"},
		{"deliveries", "state='sending'", "23514"}, {"deliveries", "state='sending',lease_owner='w'", "23514"},
		{"deliveries", "state='sending',lease_until=now()", "23514"},
		{"deliveries", "state='sending'," + lease, ""}, {"deliveries", "state='pending'", "23514"},
	} {
		e := execIn(records, "t1", "UPDATE sc_flow.outbound_"+tc.table+" SET "+tc.set)
		if e != nil && sqlState(e) == "" || sqlState(e) != tc.state {
			t.Errorf("%s: %s: %v, want SQLSTATE %q", tc.table, tc.set, e, tc.state)
		}
	}
	// Every writer names the switch.
	if e := execIn(records, "t1", "INSERT INTO sc_flow.outbound_messages(tenant_id,id,sobject_type,name) VALUES('t1','04k000000000003AAA','Account','Next')"); sqlState(e) != "23502" {
		t.Errorf("a message without a switch: %v", e)
	}
}
