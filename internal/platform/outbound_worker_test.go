package platform

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"salescompel/internal/callout"
	"salescompel/internal/metadata"
	"salescompel/internal/outbound"
	"salescompel/internal/records"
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

// outboundSave is a tenant whose saved Accounts queue a message with Name and
// Phone, and a worker as serve opens it. The administrator who saves reads Phone,
// the sender doesn't.
type outboundSave struct {
	savePathFixture
	sender readFixture
	w      *outbound.Worker
	bodies []string // What the endpoint got.
}

func newOutboundSave(t *testing.T) *outboundSave {
	t.Helper()
	o := &outboundSave{}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		o.bodies = append(o.bodies, string(body))
		io.WriteString(w, outboundAck)
	}))
	t.Cleanup(server.Close)
	requireScheduledDB(t)
	base := newWriteFixture(t)
	o.savePathFixture, o.sender = installSavePath(t, base.readFixture), base.newUser("sender", "Standard User")
	var sender string
	o.sqlScan(&sender, "SELECT username FROM sc_setup.users WHERE tenant_id=$1 AND id=$2", o.tenant, o.sender.user)
	o.change(`UPDATE sc_setup.field_permissions SET permissions_read=false,permissions_edit=false WHERE tenant_id=$1 AND field='Account.Phone'
 AND parent_id=(SELECT permission_set_id FROM sc_setup.profiles WHERE tenant_id=$1 AND name='Standard User')`)
	installSaveMessage(t, o.savePathFixture, strings.NewReplacer("https://example.com/hook", server.URL, "sender@example.com", sender,
		"<fields>Name</fields>", "<fields>Name</fields><fields>Phone</fields>").Replace(savePathMessage))
	allow, err := callout.ParseAllow("127.0.0.1")
	if err != nil {
		t.Fatal(err)
	}
	ws, err := OpenOutboundWorker(t.Context(), os.Getenv("TEST_RECORDS_URL"), 1, &callout.Client{Policy: allow, Limits: callout.DefaultLimits()})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(ws.Close)
	o.w = ws.outboundWorker(0, "https://crm.example.com")
	o.w.TenantScope = o.tenant
	return o
}

// change updates one row of the tenant.
func (o *outboundSave) change(sql string, args ...any) {
	o.t.Helper()
	if tag, err := o.s.pool.Exec(o.t.Context(), sql, append([]any{o.tenant}, args...)...); err != nil || tag.RowsAffected() != 1 {
		o.t.Fatal(sql, tag, err)
	}
}

// A save over REST fires a rule, and the worker delivers the message through the
// client it was given, with the fields that the sender may read and the server's
// own URLs. A rehearsal keeps the delivery.
func TestOutboundWorkerDeliversSave(t *testing.T) {
	f := newOutboundSave(t)
	ctx, w := t.Context(), f.w
	f.post("sobjects/Account", `{"Name":"Acme","Phone":"555-0100"}`, 201)
	if rows := f.rows("SELECT Phone FROM Account WHERE Name='Acme'"); len(rows) != 1 || rows[0].(map[string]any)["Phone"] != "555-0100" {
		t.Fatalf("the administrator reads %v", rows)
	}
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
	if len(f.bodies) != 0 {
		t.Fatal("a rehearsal sent a message")
	}
	turn(false, true)
	if len(f.bodies) != 1 {
		t.Fatalf("%d requests", len(f.bodies))
	}
	for _, want := range []string{"<sf:Name>Acme</sf:Name>", "<OrganizationId>" + orgID(f.tenant) + "<", "<PartnerUrl>https://crm.example.com/services/Soap/u/65.0/" + orgID(f.tenant) + "<"} {
		if !strings.Contains(f.bodies[0], want) {
			t.Errorf("no %q in %s", want, f.bodies[0])
		}
	}
	if strings.Contains(f.bodies[0], "Phone") || strings.Contains(f.bodies[0], "555-0100") {
		t.Errorf("the sender may not read Phone: %s", f.bodies[0])
	}
	turn(false, false)
}

// The access of the sender at the time of the send decides, not that of the
// user who saved: of a record that the sender may not see, only the id goes out.
func TestOutboundWorkerSenderAccess(t *testing.T) {
	f := newOutboundSave(t)
	send := func(what string, want ...string) {
		t.Helper()
		f.bodies = nil
		if did, err := f.w.RunOnce(t.Context()); err != nil || !did || len(f.bodies) != 1 {
			t.Fatalf("%s: did=%v err=%v, %d requests", what, did, err, len(f.bodies))
		}
		for _, object := range want {
			if !strings.Contains(f.bodies[0], object+"</sObject>") {
				t.Errorf("%s: no %q in %s", what, object, f.bodies[0])
			}
		}
	}
	id := func(record string) string { return "<sf:Id>" + record + "</sf:Id>" }

	setOWD(t, writeFixture{readFixture: f.readFixture}, "Account", metadata.AccessNone)
	hidden, own := f.created("Account", `{"Name":"Hidden"}`), f.sender.created("Account", `{"Name":"Own"}`)
	send("private accounts", id(hidden), id(own)+"<sf:Name>Own</sf:Name>")

	own = f.sender.created("Account", `{"Name":"Own"}`)
	f.change(`UPDATE sc_setup.object_permissions SET permissions_read=false,permissions_create=false,permissions_edit=false,permissions_delete=false
 WHERE tenant_id=$1 AND sobject_type='Account' AND parent_id=(SELECT permission_set_id FROM sc_setup.profiles WHERE tenant_id=$1 AND name='Standard User')`)
	f.change("UPDATE sc_setup.revisions SET revision=revision+1 WHERE tenant_id=$1") // As every change of a permission does.
	send("no access to the object", id(own))
}

// A sender who is deactivated once the message was read, but before the records
// are, sends nothing. It is an error before the send, so no attempt; the next
// claim, a minute later, finds the user inactive and counts one (D98-12).
func TestOutboundWorkerSenderDeactivated(t *testing.T) {
	f := newOutboundSave(t)
	f.created("Account", `{"Name":"Acme"}`)
	bound := f.w.Records
	var read error // The worker's own error names no cause.
	f.w.Records = beforeRecords{bound, func() {
		f.change("UPDATE sc_setup.users SET is_active=false WHERE tenant_id=$1 AND id=$2", f.sender.user)
	}, &read}
	if did, err := f.w.RunOnce(t.Context()); !did || err == nil || !errors.Is(read, errInactiveUser) {
		t.Fatalf("did=%v err=%v, reading the records: %v", did, err, read)
	}
	want := func(want string) {
		t.Helper()
		var left string
		f.sqlScan(&left, "SELECT concat_ws(' ',state,attempts,last_error,due_at-updated_at) FROM sc_flow.outbound_deliveries WHERE tenant_id=$1", f.tenant)
		if left != want || len(f.bodies) != 0 {
			t.Errorf("left %q, want %q, %d requests", left, want, len(f.bodies))
		}
	}
	want("pending 0 00:01:00")
	f.w.Records, f.w.Now = bound, func() time.Time { return time.Now().Add(2 * time.Minute) }
	if did, err := f.w.RunOnce(t.Context()); !did || err != nil {
		t.Fatalf("the next claim: did=%v err=%v", did, err)
	}
	want("pending 1 user 00:01:00")
}

// beforeRecords runs fn before it reads the records, and keeps the error of the
// reading in err.
type beforeRecords struct {
	outbound.Records
	fn  func()
	err *error
}

func (b beforeRecords) Within(ctx context.Context, tenant, user string, fn func(*records.Tx) error) error {
	b.fn()
	*b.err = b.Records.Within(ctx, tenant, user, fn)
	return *b.err
}
