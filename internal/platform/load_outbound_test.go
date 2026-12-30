package platform

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

// An import brings an outbound message with its switch off, so that a test in
// an imported org calls no endpoint. The active rule itself runs.
func TestImportHoldsMessages(t *testing.T) {
	f := newLoadFixture(t, map[string]string{"Account.csv": "Id,Name\n001000000000001AAA,Acme\n"})
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	for name, body := range map[string]string{
		"package.xml": `<Package xmlns="http://soap.sforce.com/2006/04/metadata"><types><members>*</members><name>Workflow</name></types><version>65.0</version></Package>`,
		"workflows/Account.workflow": `<Workflow xmlns="http://soap.sforce.com/2006/04/metadata"><outboundMessages><fullName>Sent</fullName><apiVersion>65.0</apiVersion>
<endpointUrl>https://example.com/hook</endpointUrl><fields>Name</fields><includeSessionId>false</includeSessionId><integrationUser>sender@example.com</integrationUser>
<name>Sent</name><protected>false</protected></outboundMessages><rules><fullName>R</fullName><actions><name>Sent</name><type>OutboundMessage</type></actions>
<active>true</active><formula>TRUE</formula><triggerType>onCreateOnly</triggerType></rules></Workflow>`,
	} {
		fw, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = fw.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	o := f.opts()
	o.Metadata = filepath.Join(t.TempDir(), "metadata.zip")
	if err := os.WriteFile(o.Metadata, b.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err := f.s.Load(f.ctx, o)
	if err != nil || res.Exit != 0 {
		t.Fatalf("exit %d err %v", res.Exit, err)
	}
	if n := f.count("SELECT count(*) FROM sc_flow.outbound_messages WHERE tenant_id=$1 AND name='Sent' AND NOT sending AND runs"); n != 1 {
		t.Error("the import did not leave one message that can be sent and is off")
	}
	if n := f.count("SELECT count(*) FROM sc_setup.workflow_rules WHERE tenant_id=$1 AND active"); n != 1 {
		t.Error("the rule is not active")
	}
	if n := f.count("SELECT count(*) FROM sc_flow.outbound_deliveries WHERE tenant_id=$1"); n != 0 {
		t.Errorf("the import queued %d deliveries", n)
	}
}

// An import checks the messages stored before Plan 98 before it deploys, so
// that a flow it brings can send one. The message stays off. The dry run comes
// before that check and takes the flow for one that can't run, so the blockers
// are accepted here.
func TestImportFlowSendsStoredMessage(t *testing.T) {
	f := newLoadFixture(t, map[string]string{"Account.csv": "Id,Name\n001000000000001AAA,Acme\n"})
	f.exec(`INSERT INTO sc_setup.workflow_actions(tenant_id,sobject_type,kind,name,payload,source) VALUES($1,'Account','OutboundMessage','Sent','{"Name":"Sent","Type":"OutboundMessage"}',
 '<outboundMessages><fullName>Sent</fullName><apiVersion>65.0</apiVersion><endpointUrl>https://example.com/hook</endpointUrl><integrationUser>sender@example.com</integrationUser><name>Sent</name></outboundMessages>')`, f.p.Tenant)
	f.exec("INSERT INTO sc_flow.outbound_messages(tenant_id,id,sobject_type,name,sending) VALUES($1,'04k000000000001AAA','Account','Sent',false)", f.p.Tenant)
	o := f.opts()
	o.AcceptBlockers = true
	o.Metadata = writeZip(t, map[string]string{
		"package.xml": `<Package xmlns="http://soap.sforce.com/2006/04/metadata"><types><members>*</members><name>Flow</name></types><version>65.0</version></Package>`,
		"flows/Sends.flow": `<Flow xmlns="http://soap.sforce.com/2006/04/metadata"><label>Sends</label><processType>AutoLaunchedFlow</processType>
<start><connector><targetReference>Send</targetReference></connector><object>Account</object><recordTriggerType>Create</recordTriggerType><triggerType>RecordAfterSave</triggerType></start>
<actionCalls><name>Send</name><actionName>Account.Sent</actionName><actionType>outboundMessage</actionType></actionCalls><status>Active</status></Flow>`,
	})
	res, err := f.s.Load(f.ctx, o)
	if err != nil || res.Exit != 0 {
		t.Fatalf("exit %d err %v", res.Exit, err)
	}
	if n := f.count("SELECT count(*) FROM sc_catalog.flow_definitions WHERE tenant_id=$1 AND api_name='Sends' AND active_version=1"); n != 1 {
		t.Error("the flow is not active")
	}
	if n := f.count("SELECT count(*) FROM sc_flow.outbound_messages WHERE tenant_id=$1 AND name='Sent' AND NOT sending AND runs"); n != 1 {
		t.Error("the import did not leave one message that can be sent and is off")
	}
}
