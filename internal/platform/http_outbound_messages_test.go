package platform

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"salescompel/internal/flow"
	"salescompel/internal/metadata"
	"salescompel/internal/outbound"
)

const (
	outboundSetupMessages = "candidate/outboundMessages"
	outboundSetupEndpoint = "https://example.com/hook?key=setup"
)

// outboundSetupWorkflow has a message that can be sent and one without a user
// to send as. Two rules send Sent, one of them later; Other sends broken and has
// a task that is called Sent as well.
const outboundSetupWorkflow = `<Workflow>
<outboundMessages><fullName>Sent</fullName><apiVersion>65.0</apiVersion><description>Tells the depot</description><endpointUrl>` + outboundSetupEndpoint + `</endpointUrl>
<fields>Phone</fields><fields>Name</fields><includeSessionId>true</includeSessionId><integrationUser>sender@example.com</integrationUser><name>Account sent</name>
<protected>true</protected><useDeadLetterQueue>true</useDeadLetterQueue></outboundMessages>
<outboundMessages><fullName>broken</fullName><apiVersion>64.0</apiVersion><endpointUrl>https://example.com/broken?key=setup</endpointUrl>
<includeSessionId>false</includeSessionId><name>Broken</name><protected>false</protected></outboundMessages>
<tasks><fullName>Sent</fullName><assignedToType>owner</assignedToType><subject>Call</subject><status>Not Started</status><priority>High</priority></tasks>
<rules><fullName>Send</fullName><active>true</active><formula>TRUE</formula><triggerType>onCreateOnly</triggerType>
<actions><type>OutboundMessage</type><name>Sent</name></actions></rules>
<rules><fullName>Later</fullName><active>false</active><formula>TRUE</formula><triggerType>onCreateOnly</triggerType>
<workflowTimeTriggers><timeLength>1</timeLength><workflowTimeTriggerUnit>Days</workflowTimeTriggerUnit><actions><type>OutboundMessage</type><name>Sent</name></actions></workflowTimeTriggers></rules>
<rules><fullName>Other</fullName><active>false</active><formula>TRUE</formula><triggerType>onCreateOnly</triggerType>
<actions><type>Task</type><name>Sent</name></actions><actions><type>OutboundMessage</type><name>broken</name></actions></rules>
</Workflow>`

// outboundSetupSource is a stored definition that names no field, so nothing
// but its object can be wrong.
const outboundSetupSource = `<outboundMessages><fullName>Left</fullName><apiVersion>65.0</apiVersion><endpointUrl>https://example.com/left</endpointUrl>` +
	`<integrationUser>sender@example.com</integrationUser><name>Left</name></outboundMessages>`

// outboundSetupFixture is an administrator whose requests go through the runtime
// logins, which row-level security binds. The fixture's own store connects as a
// superuser.
func outboundSetupFixture(t *testing.T) writeFixture {
	t.Helper()
	requireScheduledDB(t)
	f := newWriteFixture(t)
	urls := limitedURLs(t)
	rt, err := OpenRuntime(t.Context(), StoreConfig{RecordsURL: urls[0], IdentityURL: urls[1]})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(rt.Close)
	f.h = NewHandler(rt, "")
	return f
}

// outboundSetupOther is a user of another tenant on the same server.
func outboundSetupOther(t *testing.T, f writeFixture) readFixture {
	t.Helper()
	other := newWriteFixture(t).readFixture
	other.h = f.h
	return other
}

// outboundSetupMessage stores message n of a tenant, on and with a stored check
// that says it runs. Without a source it has no definition.
func outboundSetupMessage(f readFixture, n int, object, name, source string) string {
	f.t.Helper()
	id := fmt.Sprintf("04k%015d", n)
	f.sqlAs("INSERT INTO sc_flow.outbound_messages(tenant_id,id,sobject_type,name,sending,runs) VALUES($1,$2,$3,$4,true,true)", f.tenant, id, object, name)
	if source != "" {
		f.sqlAs(`INSERT INTO sc_setup.workflow_actions(tenant_id,sobject_type,kind,name,payload,source)
 VALUES($1,$2,'OutboundMessage',$3,jsonb_build_object('Type','OutboundMessage','Name',$3::text),$4)`, f.tenant, object, name, source)
	}
	return id
}

func outboundSetupDeliveryID(n int) string { return fmt.Sprintf("04l%015d", n) }

// outboundSetupDelivery stores delivery n: three attempts, the last answered
// with 503, due when it was created and expiring a day later.
func outboundSetupDelivery(f readFixture, n int, message, state string, created, updated time.Time) string {
	f.t.Helper()
	id := outboundSetupDeliveryID(n)
	f.sqlAs(`INSERT INTO sc_flow.outbound_deliveries(tenant_id,id,message_id,record_id,state,attempts,due_at,expires_at,lease_owner,lease_until,last_error,last_status,created_at,updated_at)
 VALUES($1,$2,$3,'001000000000001AAA',$4::text,3,$5::timestamptz,$5::timestamptz+interval '24 hours',CASE WHEN $4::text='sending' THEN 'token' END,
 CASE WHEN $4::text='sending' THEN $5::timestamptz END,'status',503,$5::timestamptz,$6::timestamptz)`, f.tenant, id, message, state, created, updated)
	return id
}

// outboundSetupFlow stores a flow with one version per content, active being the
// number of the active one or nil, and returns the versions' ids.
func outboundSetupFlow(t *testing.T, f readFixture, name string, active any, contents ...string) (definition string, versions []string) {
	t.Helper()
	if err := metadata.OwnerTx(t.Context(), f.s.pool, f.tenant, func(tx pgx.Tx) error {
		for _, content := range contents {
			if _, _, err := flow.AddVersion(t.Context(), tx, name, []byte(content), f.user); err != nil {
				return err
			}
		}
		d, vs, _, err := flow.Get(t.Context(), tx, name)
		definition = d.ID
		for _, v := range vs {
			versions = append(versions, v.ID)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if len(versions) != len(contents) {
		t.Fatalf("flow %s has %d versions", name, len(versions))
	}
	setActiveFlowVersion(f, definition, active)
	return definition, versions
}

func outboundSetupFlowFile(object, action string) string {
	return `<Flow xmlns="http://soap.sforce.com/2006/04/metadata"><label>Sends</label><processType>AutoLaunchedFlow</processType>` +
		`<start><connector><targetReference>Send</targetReference></connector><object>` + object + `</object><recordTriggerType>Create</recordTriggerType><triggerType>RecordAfterSave</triggerType></start>` +
		`<actionCalls><name>Send</name><actionName>` + action + `</actionName><actionType>outboundMessage</actionType></actionCalls></Flow>`
}

func TestOutboundMessageAttachment(t *testing.T) {
	t.Parallel()
	for name, file := range map[string]string{"Order_Sent2": "Order_Sent2", "a b": "outbound_message", `a"b`: "outbound_message", "a\r\nb": "outbound_message",
		"Sent\n": "outbound_message", "Größe": "outbound_message", "": "outbound_message"} {
		if got := outboundMessageAttachment(name); got != `attachment; filename="`+file+`.wsdl"` {
			t.Errorf("%q: %s", name, got)
		}
	}
}

func TestOutboundMessagesSetup(t *testing.T) {
	f := outboundSetupFixture(t)
	a, other := f.readFixture, outboundSetupOther(t, f)
	viewer := flowViewUser(f, "outbound-view-all", "Outbound_View_All", "PermissionsViewAllData")
	installSaveMessage(t, savePathFixture{readFixture: a}, outboundSetupWorkflow)
	// A deploy stores a reference in the case of the message; older rows needn't
	// have it.
	f.sqlAs("UPDATE sc_setup.workflow_action_refs SET name='SENT' WHERE tenant_id=$1 AND trigger_key<>''", f.tenant)
	var sent, broken, ruleIDs string
	f.sqlScan(&sent, "SELECT id FROM sc_flow.outbound_messages WHERE tenant_id=$1 AND name='Sent'", f.tenant)
	f.sqlScan(&broken, "SELECT id FROM sc_flow.outbound_messages WHERE tenant_id=$1 AND name='broken'", f.tenant)
	f.sqlScan(&ruleIDs, "SELECT string_agg(id,' ' ORDER BY position) FROM sc_setup.workflow_rules WHERE tenant_id=$1", f.tenant)
	rules := strings.Fields(ruleIDs)
	if len(rules) != 3 {
		t.Fatal(rules)
	}
	cut := outboundSetupMessage(a, 1, "Contact", "Cut", "<outboundMessages><fullName>Cut</fullName>")
	gone := outboundSetupMessage(a, 2, "Gone__c", "Left", outboundSetupSource)
	orphan := outboundSetupMessage(a, 3, "Account", "Orphan", "")
	foreign := outboundSetupMessage(other, 4, "Account", "Sent", outboundSetupSource)
	now := time.Now()
	for i, state := range []string{"pending", "sending", "failed"} {
		outboundSetupDelivery(a, i+1, sent, state, now, now)
	}
	outboundSetupDelivery(other, 4, foreign, "pending", now, now)
	definition, versions := outboundSetupFlow(t, a, "Sends", 2, outboundSetupFlowFile("Account", "Account.Sent"), outboundSetupFlowFile("Account", "sent"))
	f.sqlAs(`INSERT INTO sc_flow.scheduled_items(tenant_id,id,kind,definition_id,version_id,path_name,record_id,run_as,due_at)
 VALUES($1,'waiting','path',$2,$3,'Later','001000000000001AAA',$4,now()+interval '1 day')`, f.tenant, definition, versions[0], f.user)
	outboundSetupFlow(t, a, "Idle", nil, outboundSetupFlowFile("Account", "Sent"))
	outboundSetupFlow(t, a, "Elsewhere", 1, outboundSetupFlowFile("Contact", "Sent"))

	item := func(id, object, name, label, endpoint, user string, runs bool, waiting, failed float64) map[string]any {
		return map[string]any{"id": id, "object": object, "name": name, "label": label, "endpoint": endpoint, "user": user, "sending": true, "runs": runs,
			"waiting": waiting, "failed": failed}
	}
	sentItem := func() map[string]any {
		return item(sent, "Account", "Sent", "Account sent", outboundSetupEndpoint, "sender@example.com", true, 2, 1)
	}
	problems := func(text string) []any {
		return []any{map[string]any{"code": "outbound-incomplete", "message": text}}
	}
	get := func(t *testing.T, path string) map[string]any {
		t.Helper()
		return lvRequest(t, a, "GET", outboundSetupMessages+path, nil, 200).(map[string]any)
	}
	row := func(id string) (text string) {
		f.sqlScan(&text, "SELECT to_jsonb(m)::text FROM sc_flow.outbound_messages m WHERE tenant_id=$1 AND id=$2", f.tenant, id)
		return text
	}

	t.Run("list", func(t *testing.T) {
		// The row without a definition isn't listed. The stored runs is empty for
		// Sent and broken, and true for Cut and Left, which can't be sent.
		want := map[string]any{"items": []any{sentItem(),
			item(broken, "Account", "broken", "Broken", "https://example.com/broken?key=setup", "", false, 0, 0),
			item(cut, "Contact", "Cut", "", "", "", false, 0, 0),
			item(gone, "Gone__c", "Left", "Left", "https://example.com/left", "sender@example.com", false, 0, 0)}}
		if got := get(t, ""); !reflect.DeepEqual(got, want) {
			t.Errorf("got %v\nwant %v", got, want)
		}
	})
	t.Run("detail", func(t *testing.T) {
		want := sentItem()
		for k, v := range map[string]any{"description": "Tells the depot", "apiVersion": "65.0", "fields": []any{"Phone", "Name"}, "includeSessionId": true,
			"useDeadLetterQueue": true, "protected": true, "problems": []any{},
			"rules": []any{map[string]any{"id": rules[0], "name": "Send", "active": true}, map[string]any{"id": rules[1], "name": "Later", "active": false}},
			"flows": []any{map[string]any{"name": "Sends", "version": 1.0, "active": false, "waiting": true}, map[string]any{"name": "Sends", "version": 2.0, "active": true, "waiting": false}}} {
			want[k] = v
		}
		if got := get(t, "/"+sent); !reflect.DeepEqual(got, want) {
			t.Errorf("got %v\nwant %v", got, want)
		}
	})
	t.Run("problems", func(t *testing.T) {
		none := []any{}
		for _, tc := range []struct {
			id, problem string
			rules       []any
		}{{broken, "The message has no user to send as", []any{map[string]any{"id": rules[2], "name": "Other", "active": false}}},
			{cut, "The definition of the message can't be read", none}, {gone, "The object of the message does not exist", none}} {
			got := get(t, "/"+tc.id)
			if got["runs"] != false || !reflect.DeepEqual(got["problems"], problems(tc.problem)) || !reflect.DeepEqual(got["rules"], tc.rules) ||
				!reflect.DeepEqual(got["fields"], none) || !reflect.DeepEqual(got["flows"], none) {
				t.Errorf("%s: %v", tc.problem, got)
			}
		}
	})
	t.Run("switch", func(t *testing.T) {
		// broken can't be sent, and its switch works all the same.
		before := row(broken)
		for _, on := range []bool{false, true} {
			got := lvRequest(t, a, "PATCH", outboundSetupMessages+"/"+broken, map[string]any{"sending": on}, 200)
			if !reflect.DeepEqual(got, any(get(t, "/"+broken))) || got.(map[string]any)["sending"] != on || got.(map[string]any)["runs"] != false {
				t.Errorf("%v: %v", on, got)
			}
			// Nothing but the switch changes.
			if want := strings.Replace(before, `"sending": true`, fmt.Sprintf(`"sending": %v`, on), 1); row(broken) != want {
				t.Errorf("%v: stored %s, want %s", on, row(broken), want)
			}
		}
		before = row(sent)
		for body, want := range map[string]string{`{}`: "INVALID_INPUT", `{"sending":null}`: "INVALID_INPUT", `{"sending":"off"}`: "JSON_PARSER_ERROR",
			`{"sending":false,"endpoint":"https://example.org"}`: "JSON_PARSER_ERROR", `[`: "JSON_PARSER_ERROR"} {
			code, out := a.do("PATCH", outboundSetupMessages+"/"+sent, body, false)
			wantFailure(t, body, code, out, 400, want)
		}
		if row(sent) != before {
			t.Error("a refused change was stored")
		}
	})
	t.Run("wsdl", func(t *testing.T) {
		catalog, err := f.s.Catalog(t.Context(), Principal{Tenant: f.tenant, User: f.user})
		if err != nil {
			t.Fatal(err)
		}
		account, err := catalog.Object("Account")
		if err != nil {
			t.Fatal(err)
		}
		columns, err := outbound.Columns(account, []string{"Name", "Phone"})
		if err != nil || len(columns) != 2 {
			t.Fatal(columns, err)
		}
		want, err := outbound.WSDL("Account", columns, outboundSetupEndpoint)
		if err != nil {
			t.Fatal(err)
		}
		w := bodyValidationRequest(t, f.h, "GET", apiBase+outboundSetupMessages+"/"+sent+"/wsdl", "", f.token)
		if w.Code != 200 || w.Body.String() != string(want) {
			t.Errorf("%d %s", w.Code, w.Body.String())
		}
		for name, value := range map[string]string{"Content-Type": "text/xml; charset=UTF-8", "Content-Disposition": `attachment; filename="Sent.wsdl"`, "X-Content-Type-Options": "nosniff"} {
			if got := w.Header().Values(name); !reflect.DeepEqual(got, []string{value}) {
				t.Errorf("%s: %v", name, got)
			}
		}
		for _, id := range []string{broken, cut, gone} {
			code, out := a.do("GET", outboundSetupMessages+"/"+id+"/wsdl", "", false)
			wantFailure(t, id, code, out, 409, "CONFLICT")
			if strings.Contains(fmt.Sprint(out), "example.com") {
				t.Errorf("the refusal names the endpoint: %v", out)
			}
		}
	})
	t.Run("not found", func(t *testing.T) {
		for _, id := range []string{"nope", orphan, foreign} {
			for _, x := range [][3]string{{"GET", "", ""}, {"PATCH", "", `{"sending":false}`}, {"GET", "/wsdl", ""}} {
				code, out := a.do(x[0], outboundSetupMessages+"/"+id+x[1], x[2], false)
				wantFailure(t, x[0]+" "+id+x[1], code, out, 404, "NOT_FOUND")
			}
		}
		var on int
		f.sqlScan(&on, "SELECT count(*) FROM sc_flow.outbound_messages WHERE sending AND (tenant_id,id) IN (($1,$2),($3,$4))", f.tenant, orphan, other.tenant, foreign)
		if on != 2 {
			t.Errorf("%d of 2 messages are still on", on)
		}
		// The other tenant sees its own message, and only that.
		want := item(foreign, "Account", "Sent", "Left", "https://example.com/left", "sender@example.com", true, 1, 0)
		if got := lvRequest(t, other, "GET", outboundSetupMessages, nil, 200); !reflect.DeepEqual(got, any(map[string]any{"items": []any{want}})) {
			t.Errorf("another tenant: %v", got)
		}
	})
	t.Run("routes", func(t *testing.T) {
		for _, x := range []struct {
			verb, path string
			status     int
		}{{"POST", "", 405}, {"DELETE", "/" + sent, 405}, {"POST", "/" + sent + "/wsdl", 405}, {"GET", "/" + sent + "/other", 404}, {"GET", "/" + sent + "/wsdl/x", 404}, {"GET", "//wsdl", 404}} {
			lvRequest(t, a, x.verb, outboundSetupMessages+x.path, nil, x.status)
		}
	})
	t.Run("access", func(t *testing.T) {
		// Also for a path, a verb and a body that would be refused otherwise.
		for _, x := range [][3]string{{"GET", "", ""}, {"POST", "", ""}, {"GET", "/" + sent, ""}, {"PATCH", "/" + sent, `{"sending":false}`}, {"PATCH", "/" + sent, `[`},
			{"GET", "/" + sent + "/wsdl", ""}, {"GET", "/a/b/c", ""}} {
			code, out := viewer.do(x[0], outboundSetupMessages+x[1], x[2], false)
			wantFailure(t, x[0]+" "+x[1], code, out, 403, "INSUFFICIENT_ACCESS")
		}
		if !strings.Contains(row(sent), `"sending": true`) {
			t.Error("a refused request turned the message off")
		}
	})
}
