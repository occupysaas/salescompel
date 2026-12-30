package platform

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"salescompel/internal/callout"
)

const outboundAck = `<Envelope xmlns="http://schemas.xmlsoap.org/soap/envelope/"><Body><notificationsResponse xmlns="http://soap.sforce.com/2005/09/outbound"><Ack>true</Ack></notificationsResponse></Body></Envelope>`

func TestOpenOutboundWorkerRefuses(t *testing.T) {
	t.Parallel()
	const url = "postgres://records.invalid/none" // Never opened.
	client := &callout.Client{}
	for _, tc := range []struct {
		url    string
		n      int
		client *callout.Client
		want   string
	}{
		{"", 1, client, "DATABASE_URL required"},
		{url, 0, client, "invalid outbound worker count: 0"},
		{url, 1, nil, "outbound workers need the callout client"},
	} {
		if _, err := OpenOutboundWorker(t.Context(), tc.url, tc.n, tc.client); err == nil || err.Error() != tc.want {
			t.Errorf("got %v, want %q", err, tc.want)
		}
	}
}

// A save over REST fires a rule, and a worker as serve opens it delivers the
// message through the client it was given, with the fields that the sender may read
// and the server's own URLs. A rehearsal keeps the delivery.
func TestOutboundWorkerDeliversSave(t *testing.T) {
	var bodies []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(body))
		io.WriteString(w, outboundAck)
	}))
	defer server.Close()
	requireScheduledDB(t)
	base := newWriteFixture(t)
	f := installSavePath(t, base.readFixture)
	ctx := t.Context()
	var sender string
	f.sqlScan(&sender, "SELECT username FROM sc_setup.users WHERE tenant_id=$1 AND id=$2", f.tenant, base.newUser("sender", "Standard User").user)
	// The administrator who saves reads Phone, the sender doesn't.
	if tag, err := f.s.pool.Exec(ctx, `UPDATE sc_setup.field_permissions SET permissions_read=false,permissions_edit=false WHERE tenant_id=$1 AND field='Account.Phone'
 AND parent_id=(SELECT permission_set_id FROM sc_setup.profiles WHERE tenant_id=$1 AND name='Standard User')`, f.tenant); err != nil || tag.RowsAffected() != 1 {
		t.Fatal(tag, err)
	}
	installSaveMessage(t, f, strings.NewReplacer("https://example.com/hook", server.URL, "sender@example.com", sender,
		"<fields>Name</fields>", "<fields>Name</fields><fields>Phone</fields>").Replace(savePathMessage))
	f.post("sobjects/Account", `{"Name":"Acme","Phone":"555-0100"}`, 201)
	if rows := f.rows("SELECT Phone FROM Account WHERE Name='Acme'"); len(rows) != 1 || rows[0].(map[string]any)["Phone"] != "555-0100" {
		t.Fatalf("the administrator reads %v", rows)
	}

	allow, err := callout.ParseAllow("127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	ws, err := OpenOutboundWorker(ctx, os.Getenv("TEST_RECORDS_URL"), 1, &callout.Client{Policy: allow, Limits: callout.DefaultLimits()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(ws.Close)
	w := ws.outboundWorker(0, "https://crm.example.com")
	w.TenantScope = f.tenant
	turn := func(rehearsal, want bool) {
		t.Helper()
		if _, err := f.s.pool.Exec(ctx, "UPDATE public.tenants SET rehearsal=$2 WHERE id=$1", f.tenant, rehearsal); err != nil {
			t.Fatal(err)
		}
		if did, err := w.RunOnce(ctx); err != nil || did != want {
			t.Fatalf("rehearsal %v: did=%v err=%v", rehearsal, did, err)
		}
	}
	turn(true, false)
	if len(bodies) != 0 {
		t.Fatal("a rehearsal sent a message")
	}
	turn(false, true)
	if len(bodies) != 1 {
		t.Fatalf("%d requests", len(bodies))
	}
	for _, want := range []string{"<sf:Name>Acme</sf:Name>", "<OrganizationId>" + orgID(f.tenant) + "<", "<PartnerUrl>https://crm.example.com/services/Soap/u/65.0/" + orgID(f.tenant) + "<"} {
		if !strings.Contains(bodies[0], want) {
			t.Errorf("no %q in %s", want, bodies[0])
		}
	}
	if strings.Contains(bodies[0], "Phone") || strings.Contains(bodies[0], "555-0100") {
		t.Errorf("the sender may not read Phone: %s", bodies[0])
	}
	turn(false, false)
}
