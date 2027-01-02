package platform

import (
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
	"salescompel/internal/workflow"
)

const savePathMessage = `<Workflow>
<outboundMessages><fullName>Sent</fullName><apiVersion>65.0</apiVersion><endpointUrl>https://example.com/hook</endpointUrl><fields>Name</fields>
<includeSessionId>false</includeSessionId><integrationUser>sender@example.com</integrationUser><name>Sent</name><protected>false</protected></outboundMessages>
<rules><fullName>Send</fullName><active>true</active><formula>TRUE</formula><triggerType>onCreateOnly</triggerType>
<actions><type>OutboundMessage</type><name>Sent</name></actions></rules>
</Workflow>`

// installSaveMessage stores the Workflow file of Account with its rule Send
// active and its message on.
func installSaveMessage(t *testing.T, f savePathFixture, file string) {
	t.Helper()
	ctx := t.Context()
	set, err := workflow.Parse("Account", []byte(file))
	if err != nil {
		t.Fatal(err)
	}
	if err = metadata.OwnerTx(ctx, f.s.pool, f.tenant, func(tx pgx.Tx) error {
		if err := workflow.Merge(ctx, tx, set, f.user); err != nil {
			return err
		}
		stored, err := workflow.Load(ctx, tx, "Account")
		if err != nil {
			return err
		}
		for _, r := range stored.Rules {
			if r.Name == "Send" {
				if err := workflow.SetActive(ctx, tx, r.ID, true); err != nil {
					return err
				}
			}
		}
		_, err = tx.Exec(ctx, "UPDATE sc_flow.outbound_messages SET sending=true WHERE tenant_id=$1", f.tenant)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

// An all-or-none request that undoes a good record takes its queued message
// back too. The same records without all-or-none leave one.
func TestCollectionsAllOrNoneQueuesNoMessage(t *testing.T) {
	f := newSavePath(t)
	installSaveMessage(t, f, savePathMessage)
	for _, c := range []struct {
		allOrNone string
		saved     bool
		want      int
	}{{"true", false, 0}, {"false", true, 1}} {
		rows := f.post("composite/sobjects", `{"allOrNone":`+c.allOrNone+`,"records":[
 {"attributes":{"type":"Account"},"Name":"Acme"},{"attributes":{"type":"Account"},"Name":"Refused"}]}`, 200).([]any)
		if len(rows) != 2 || rows[0].(map[string]any)["success"] != c.saved || itemCode(rows[1].(map[string]any)) != "REQUIRED_FIELD_MISSING" {
			t.Fatalf("allOrNone %s: %v", c.allOrNone, rows)
		}
		var n int
		if err := f.s.pool.QueryRow(t.Context(), "SELECT count(*) FROM sc_flow.outbound_deliveries WHERE tenant_id=$1", f.tenant).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != c.want {
			t.Errorf("allOrNone %s: %d deliveries, want %d", c.allOrNone, n, c.want)
		}
	}
}
