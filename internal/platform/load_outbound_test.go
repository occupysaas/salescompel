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
