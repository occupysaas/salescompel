package platform

import (
	"strings"
	"testing"

	"salescompel/internal/dryrun"
)

const (
	drySendsFlow = `<Flow xmlns="http://soap.sforce.com/2006/04/metadata"><label>Sends</label><processType>AutoLaunchedFlow</processType>` +
		`<start><connector><targetReference>Send</targetReference></connector><object>Account</object><recordTriggerType>Create</recordTriggerType><triggerType>RecordAfterSave</triggerType></start>` +
		`<actionCalls><name>Send</name><actionName>Account.Sent</actionName><actionType>outboundMessage</actionType></actionCalls><status>Active</status></Flow>`
	dryMessage = `<outboundMessages><fullName>Sent</fullName><apiVersion>65.0</apiVersion><endpointUrl>https://example.com/hook</endpointUrl>` +
		`<integrationUser>sender@example.com</integrationUser><name>Sent</name></outboundMessages>`
)

// sendsItem is the report's only item for the flow Sends.
func sendsItem(t *testing.T, r dryrun.Report) dryrun.Item {
	t.Helper()
	var got []dryrun.Item
	for _, it := range r.Items {
		if it.Type == "Flow" {
			got = append(got, it)
		}
	}
	if len(got) != 1 || got[0].Name != "Sends" {
		t.Fatalf("flow items: %+v", got)
	}
	return got[0]
}

// A bundle can bring a flow and the message it sends.
func TestDryRunMessageAndFlow(t *testing.T) {
	s := testStore(t)
	p := dryTenant(t, s)
	r := dryRunFlowFiles(t, s, p, map[string]string{"flows/Sends.flow": drySendsFlow, "workflows/Account.workflow": "<Workflow>" + dryMessage + "</Workflow>"})
	if it := sendsItem(t, r); it.Classification != dryrun.Supported || it.Code != "" {
		t.Errorf("with the message: %+v", it)
	}
	r = dryRunFlowFiles(t, s, p, map[string]string{"flows/Sends.flow": drySendsFlow})
	if it := sendsItem(t, r); it.Code != "flow-inactive" {
		t.Errorf("without it: %+v", it)
	}
}

// The dry run checks a message stored before Plan 98, as the import will, and
// stores no result.
func TestDryRunChecksStoredMessage(t *testing.T) {
	f := newLoadFixture(t, nil)
	f.exec("INSERT INTO sc_flow.outbound_messages(tenant_id,id,sobject_type,name,sending) VALUES($1,'04k000000000001AAA','Account','Sent',false)", f.p.Tenant)
	for _, tc := range []struct{ source, code string }{
		{"", "flow-inactive"}, // An older server deleted the message, not its row.
		{strings.Replace(dryMessage, "<integrationUser>sender@example.com</integrationUser>", "", 1), "flow-inactive"},
		{dryMessage, ""},
	} {
		f.exec("DELETE FROM sc_setup.workflow_actions WHERE tenant_id=$1", f.p.Tenant)
		if tc.source != "" {
			f.exec(`INSERT INTO sc_setup.workflow_actions(tenant_id,sobject_type,kind,name,payload,source) VALUES($1,'Account','OutboundMessage','Sent','{"Name":"Sent","Type":"OutboundMessage"}',$2)`, f.p.Tenant, tc.source)
		}
		if it := sendsItem(t, dryRunFlowFiles(t, f.s, f.p, map[string]string{"flows/Sends.flow": drySendsFlow})); it.Code != tc.code {
			t.Errorf("%q: %+v", tc.source, it)
		}
		if n := f.count("SELECT count(*) FROM sc_flow.outbound_messages WHERE tenant_id=$1 AND runs IS NULL AND NOT sending"); n != 1 {
			t.Fatalf("%q: the dry run changed the message", tc.source)
		}
	}
}
