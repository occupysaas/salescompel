package outbound

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"salescompel/internal/callout"
	"salescompel/internal/metadata"
	"salescompel/internal/records"
)

// The tests that use the database don't run in parallel: some of them capture
// the log.

func contains(t *testing.T, body string, wants ...string) {
	t.Helper()
	for _, want := range wants {
		if !strings.Contains(body, want) {
			t.Errorf("no %q in %s", want, body)
		}
	}
}

// oneRequest returns the only request since the last look.
func (f *fixture) oneRequest() request {
	f.t.Helper()
	got := f.got()
	if len(got) != 1 {
		f.t.Fatalf("%d requests, want 1", len(got))
	}
	return got[0]
}

// The endpoint gets the data at the time of the delivery (D98-02), and an
// acknowledged delivery is gone.
func TestDeliveryAcknowledged(t *testing.T) {
	f := newFixture(t)
	message := f.message(f.tenant, "Sent", f.url+"/hook", "Name", "Phone")
	account := f.account(adminID, map[string]any{"Name": "old", "Phone": "1"})
	id := f.queue(f.tenant, message, account, 0, 0)
	must(t, f.within(t.Context(), f.admin, f.tenant, adminID, func(tx *records.Tx) error {
		return tx.Update(t.Context(), "Account", account, map[string]any{"Name": "a<b"})
	}))
	f.run(true)
	r := f.oneRequest()
	contains(t, r.body, "<OrganizationId>"+testOrg+"<", "<ActionId>"+message+"<", `<SessionId xsi:nil="true"/>`,
		"<EnterpriseUrl>https://crm.example.com/services/Soap/c/65.0/"+testOrg+"<", "<PartnerUrl>https://crm.example.com/services/Soap/u/65.0/"+testOrg+"<",
		"<Id>"+id+"<", "<sf:Id>"+account+"<", "<sf:Name>a&lt;b<", "<sf:Phone>1<", `xsi:type="sf:Account"`)
	if r.path != "/hook" || r.header.Get("Content-Type") != ContentType || r.header.Get("SOAPAction") != `""` {
		t.Errorf("sent to %s with %v", r.path, r.header)
	}
	f.want("acknowledged", id, row{})
	f.run(false)
}

// Whatever isn't an acknowledgment is a failed attempt, tried again later.
func TestDeliveryFailures(t *testing.T) {
	f := newFixture(t)

	message := f.message(f.tenant, "Sent", f.url+"/hook")
	account := f.account(adminID, map[string]any{"Name": "a"})
	status := func(code int, body string) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Location", "/elsewhere")
			w.WriteHeader(code)
			io.WriteString(w, body)
		}
	}
	for _, tc := range []struct {
		what   string
		answer http.HandlerFunc
		error  string
		status int
	}{
		{"a server error with an Ack", status(500, acked), ErrorStatus, 500},
		{"another success", status(202, acked), ErrorStatus, 202},
		{"a redirect", status(302, ""), ErrorStatus, 302},
		{"a status that no column holds", func(w http.ResponseWriter, _ *http.Request) {
			c, _, err := http.NewResponseController(w).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			defer c.Close()
			io.WriteString(c, "HTTP/1.1 099 x\r\nContent-Length: 0\r\nConnection: close\r\n\r\n")
		}, ErrorStatus, 0},
		{"a refusal", status(200, strings.Replace(acked, "true", "false", 1)), ErrorAck, 200},
		{"no XML", status(200, "ok"), ErrorAck, 200},
		{"a long answer", status(200, acked+strings.Repeat(" ", MaxAckBytes)), ErrorSize, 200},
		{"no answer", func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }, ErrorTimeout, 0},
	} {
		f.w.timeout = time.Minute
		if tc.error == ErrorTimeout {
			f.w.timeout = 300 * time.Millisecond
		}
		f.respond(tc.answer)
		id := f.queue(f.tenant, message, account, 0, 2)
		f.run(true)
		// On a slow machine the call can time out before the endpoint has read it.
		if tc.error != ErrorTimeout {
			if r := f.oneRequest(); r.path != "/hook" {
				t.Errorf("%s: called %s", tc.what, r.path)
			}
		}
		f.want(tc.what, id, row{State: "pending", Attempts: 3, Error: tc.error, Status: tc.status, Due: 4 * time.Minute})
		f.exec("DELETE FROM sc_flow.outbound_deliveries WHERE tenant_id=$1")
		f.got()
	}
}

// A message that is larger than a callout may be is never sent.
func TestDeliveryTooLarge(t *testing.T) {
	f := newFixture(t)
	f.w.Client.Limits.MaxRequestBytes = 100
	id := f.queue(f.tenant, f.message(f.tenant, "Sent", f.url), newID(t, "001"), 0, 0)
	f.run(true)
	f.want("too large", id, row{State: "pending", Attempts: 1, Error: ErrorSize, Due: time.Minute})
	if n := len(f.got()); n != 0 {
		t.Errorf("%d requests", n)
	}
}

// A delivery is tried until it is acknowledged or 24 hours old, then listed as
// failed for 7 days.
func TestDeliveryLifetime(t *testing.T) {
	f := newFixture(t)
	message := f.message(f.tenant, "Sent", f.url)
	id := f.queue(f.tenant, message, newID(t, "001"), 0, 0)
	f.respond(func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, strings.Replace(acked, "true", "false", 1))
	})
	f.run(true)
	f.now = f.now.Add(time.Minute - time.Second)
	f.run(false)
	f.now = f.now.Add(time.Second)
	f.run(true)
	f.want("the second attempt", id, row{State: "pending", Attempts: 2, Error: ErrorAck, Status: 200, Due: 2 * time.Minute})
	f.now = f.now.Add(23*time.Hour + 59*time.Minute)
	f.run(false)
	failed := row{State: "failed", Attempts: 2, Error: ErrorAck, Status: 200, Due: 2*time.Minute - (23*time.Hour + 59*time.Minute)}
	f.want("after 24 hours", id, failed)
	f.now = f.now.Add(7 * 24 * time.Hour)
	f.run(false)
	failed.Due -= 7 * 24 * time.Hour
	f.want("after 7 days", id, failed)
	f.now = f.now.Add(time.Hour)
	f.run(false)
	f.want("later", id, row{})
	if n := len(f.got()); n != 2 {
		t.Errorf("%d requests, want 2", n)
	}
}

// The process's address rule holds: without an allowlist entry the listener
// sees no connection.
func TestDeliveryUsesAddressRule(t *testing.T) {
	f := newFixture(t)
	f.w.Client = &callout.Client{Limits: callout.DefaultLimits()}
	for name, endpoint := range map[string]string{"Plain": f.url, "Tls": strings.Replace(f.url, "http:", "https:", 1)} {
		id := f.queue(f.tenant, f.message(f.tenant, name, endpoint), newID(t, "001"), 0, 0)
		f.run(true)
		f.want(name, id, row{State: "pending", Attempts: 1, Error: ErrorAddress, Due: time.Minute})
	}
	if n := len(f.got()); n != 0 {
		t.Errorf("%d requests", n)
	}
}

// The "User to send as" decides what is sent, not the user who saved.
func TestDeliveryAsIntegrationUser(t *testing.T) {
	f := newFixture(t)
	message := f.message(f.tenant, "Sent", f.url, "Name", "Phone")
	f.exec(`UPDATE sc_setup.field_permissions SET permissions_read=false,permissions_edit=false WHERE tenant_id=$1 AND field='Account.Phone'`)
	f.exec(`INSERT INTO sc_sharing.object_settings(tenant_id,object_id,internal_access) SELECT tenant_id,id,$2 FROM sc_catalog.objects WHERE tenant_id=$1 AND api_name='Account'
 ON CONFLICT(tenant_id,object_id) DO UPDATE SET internal_access=excluded.internal_access`, metadata.AccessNone)
	own := f.account(senderID, map[string]any{"Name": "own"})
	hidden := f.account(adminID, map[string]any{"Name": "hidden", "Phone": "555"})
	deleted := f.account(adminID, map[string]any{"Name": "deleted"})
	must(t, f.within(t.Context(), f.admin, f.tenant, adminID, func(tx *records.Tx) error {
		if err := tx.Update(t.Context(), "Account", own, map[string]any{"Phone": "777"}); err != nil {
			return err
		}
		return tx.Delete(t.Context(), "Account", deleted)
	}))
	queue := func() (out []string) {
		for i, record := range []string{hidden, own, deleted} {
			out = append(out, f.queue(f.tenant, message, record, time.Duration(3-i)*time.Second, 0))
		}
		return out
	}
	object := func(delivery, record, fields string) string {
		return "<Notification><Id>" + delivery + `</Id><sObject xmlns:sf="` + objectNS + `" xsi:type="sf:Account"><sf:Id>` + record + "</sf:Id>" + fields + "</sObject></Notification>"
	}
	d := queue()
	f.run(true)
	contains(t, f.oneRequest().body, object(d[0], hidden, "")+object(d[1], own, "<sf:Name>own</sf:Name>")+object(d[2], deleted, ""))

	// Without access to the object every record is hidden.
	f.exec("UPDATE sc_setup.object_permissions SET permissions_read=false,permissions_create=false,permissions_edit=false,permissions_delete=false WHERE tenant_id=$1 AND sobject_type='Account'")
	d = queue()
	f.run(true)
	contains(t, f.oneRequest().body, object(d[0], hidden, "")+object(d[1], own, "")+object(d[2], deleted, ""))

	f.exec("UPDATE sc_setup.users SET is_active=false WHERE tenant_id=$1 AND id=$2", senderID)
	d = queue()
	f.run(true)
	for _, id := range d {
		f.want("an inactive user", id, row{State: "pending", Attempts: 1, Error: ErrorUser, Due: time.Minute})
	}
	if n := len(f.got()); n != 0 {
		t.Errorf("%d requests as an inactive user", n)
	}
}

// A definition that can't be sent, or is gone, fails the attempt.
func TestDeliveryWithoutDefinition(t *testing.T) {
	f := newFixture(t)
	for name, change := range map[string]string{
		"Incomplete": "UPDATE sc_setup.workflow_actions SET source=replace(source,'<apiVersion>65.0</apiVersion>','') WHERE tenant_id=$1 AND name=$2 AND source LIKE '%<apiVersion>65.0<%'",
		"Gone":       "DELETE FROM sc_setup.workflow_actions WHERE tenant_id=$1 AND name=$2",
	} {
		id := f.queue(f.tenant, f.message(f.tenant, name, f.url, "Name"), newID(t, "001"), 0, 0)
		if tag, err := f.admin.Exec(t.Context(), change, f.tenant, name); err != nil || tag.RowsAffected() != 1 {
			t.Fatal(name, tag, err)
		}
		f.run(true)
		f.want(name, id, row{State: "pending", Attempts: 1, Error: ErrorMessage, Due: time.Minute})
	}
	if n := len(f.got()); n != 0 {
		t.Errorf("%d requests", n)
	}
}

// What changes between the claim and the send keeps the batch back, without an
// attempt, also when the records were read already.
func TestDeliveryChangedMeanwhile(t *testing.T) {
	f := newFixture(t)
	message := f.message(f.tenant, "Sent", f.url)
	for what, change := range map[string]string{
		"turned off":      "UPDATE sc_flow.outbound_messages SET sending=false WHERE tenant_id=$1",
		"another catalog": "UPDATE sc_catalog.revisions SET revision=revision+1 WHERE tenant_id=$1",
		"a rehearsal":     "UPDATE public.tenants SET rehearsal=true WHERE id=$1",
		"lease ran out":   "UPDATE sc_flow.outbound_deliveries SET lease_until='2039-12-31' WHERE tenant_id=$1",
	} {
		for when, hook := range map[string]*func(){"before the read": &f.before, "after it": &f.after} {
			what := what + " " + when
			id := f.queue(f.tenant, message, newID(t, "001"), 0, 0)
			*hook = func() { f.exec(change) }
			f.run(true)
			f.want(what, id, row{State: "pending"})
			if n := len(f.got()); n != 0 {
				t.Errorf("%s: %d requests", what, n)
			}
			*hook = nil
			f.exec("UPDATE sc_flow.outbound_messages SET sending=true WHERE tenant_id=$1")
			f.exec("UPDATE public.tenants SET rehearsal=false WHERE id=$1")
			f.run(true)
			f.want(what+", then sent", id, row{})
			f.got()
		}
	}
	// A deleted row takes its batch back to the queue, where the others go on.
	gone, left := f.queue(f.tenant, message, newID(t, "001"), 0, 0), f.queue(f.tenant, message, newID(t, "001"), 0, 0)
	f.before = func() { f.exec("DELETE FROM sc_flow.outbound_deliveries WHERE tenant_id=$1 AND id=$2", gone) }
	f.run(true)
	f.want("the other row", left, row{State: "pending"})
	if n := len(f.got()); n != 0 {
		t.Errorf("a deleted row: %d requests", n)
	}
}

// A rehearsal sends nothing, but its rows end like all others.
func TestRehearsalSendsNothing(t *testing.T) {
	f := newFixture(t)
	id := f.queue(f.tenant, f.message(f.tenant, "Sent", f.url), newID(t, "001"), 0, 0)
	f.exec("UPDATE public.tenants SET rehearsal=true WHERE id=$1")
	f.run(false)
	f.want("queued", id, row{State: "pending"})
	f.now = f.now.Add(records.OutboundLifetime)
	f.run(false)
	f.want("expired", id, row{State: "failed", Due: -records.OutboundLifetime})
	f.now = f.now.Add(failedKeep + time.Hour)
	f.run(false)
	f.want("pruned", id, row{})
	if n := len(f.got()); n != 0 {
		t.Errorf("%d requests", n)
	}
}

// A refusal by our own limits is no attempt.
func TestDeliveryLimit(t *testing.T) {
	f := newFixture(t)
	f.w.Client.Limits.PerTenant = 0
	id := f.queue(f.tenant, f.message(f.tenant, "Sent", f.url), newID(t, "001"), time.Hour, 0)
	f.run(true)
	f.want("limited", id, row{State: "pending", Due: 5 * time.Second})
	if n := len(f.got()); n != 0 {
		t.Errorf("%d requests", n)
	}
}

// One envelope holds up to 100 deliveries, and fewer when they are large.
func TestDeliveryBatches(t *testing.T) {
	f := newFixture(t)
	message := f.message(f.tenant, "Sent", f.url, "Name")
	for range MaxNotifications + 1 {
		f.queue(f.tenant, message, newID(t, "001"), 0, 0)
	}
	older := f.queue(f.tenant, message, newID(t, "001"), 0, 1) // Another number of attempts, so another batch.
	count := func() []int {
		var out []int
		for _, r := range f.got() {
			out = append(out, strings.Count(r.body, "<Notification>"))
		}
		slices.Sort(out)
		return out
	}
	for range 3 {
		f.run(true)
	}
	f.run(false)
	if got := count(); !slices.Equal(got, []int{1, 1, 100}) {
		t.Fatalf("batches of %v", got)
	}
	f.want("the other batch", older, row{})

	f.w.envelope = 1500
	var all []string
	for i := range 3 {
		all = append(all, f.queue(f.tenant, message, f.account(senderID, map[string]any{"Name": strings.Repeat("n", 200)}), time.Duration(3-i)*time.Second, 0))
	}
	f.run(true)
	r := f.oneRequest()
	sent := strings.Count(r.body, "<Notification>")
	if sent == 0 || sent == 3 || !strings.Contains(r.body, all[0]) {
		t.Fatalf("%d of 3 sent: %s", sent, r.body)
	}
	f.want("the rest", all[2], row{State: "pending", Due: -time.Second})
}

// A worker that dies keeps its lease. When it runs out the outcome is unknown,
// which counts as an attempt.
func TestDeliveryInterrupted(t *testing.T) {
	f := newFixture(t)
	id := f.queue(f.tenant, f.message(f.tenant, "Sent", f.url), newID(t, "001"), 0, 3)
	f.before = func() { panic("a value") }
	var out bytes.Buffer
	log.SetOutput(&out)
	did, err := f.w.runOnceGuarded(t.Context())
	log.SetOutput(os.Stderr)
	if did || err == nil || strings.Contains(err.Error()+out.String(), "a value") {
		t.Fatal(did, err, out.String())
	}
	f.before = nil
	f.want("a panic", id, row{State: "sending", Attempts: 3, Leased: true})
	f.now = f.now.Add(defaultLease - time.Second)
	f.run(false)
	f.want("still leased", id, row{State: "sending", Attempts: 3, Leased: true, Due: -defaultLease + time.Second})
	f.now = f.now.Add(time.Second)
	f.run(false)
	f.want("reclaimed", id, row{State: "pending", Attempts: 4, Error: ErrorInterrupted, Due: Backoff(4)})
	f.now = f.now.Add(Backoff(4))
	f.run(true)
	f.want("sent again", id, row{})

	// So does a shutdown before the answer.
	id = f.queue(f.tenant, f.row0Message(), newID(t, "001"), 0, 0)
	ctx, stop := context.WithCancel(t.Context())
	f.respond(func(_ http.ResponseWriter, r *http.Request) { stop(); <-r.Context().Done() })
	if did, err := f.w.RunOnce(ctx); !did || err == nil {
		t.Fatal(did, err)
	}
	f.want("a shutdown", id, row{State: "sending", Leased: true})
}

// An outcome is recorded after a shutdown began, and also when the first try to
// record it fails. An acknowledged message would be sent again otherwise.
func TestOutcomeIsRecorded(t *testing.T) {
	f := newFixture(t)
	message := f.message(f.tenant, "Sent", f.url)
	id := f.queue(f.tenant, message, newID(t, "001"), 0, 0)
	b := f.claimed("one")
	ctx, stop := context.WithCancel(t.Context())
	stop()
	must(t, f.w.finish(ctx, f.tenant, "one", b, b.deliveries, outcome{delivered: true}))
	f.want("after a shutdown", id, row{})

	// The database refuses the first update.
	defer func(d time.Duration) { markPause = d }(markPause)
	markPause = 10 * time.Millisecond
	id = f.queue(f.tenant, message, newID(t, "001"), 0, 0)
	b = f.claimed("two")
	tries := 0
	f.w.Now = func() time.Time { // Each try reads it, and then the check of the lease.
		if tries++; tries == 1 {
			return time.Date(300000, 1, 1, 0, 0, 0, 0, time.UTC) // No timestamptz holds it.
		}
		return f.now
	}
	must(t, f.w.finish(t.Context(), f.tenant, "two", b, b.deliveries, outcome{failure: ErrorAck, status: 200}))
	f.want("the second try", id, row{State: "pending", Attempts: 1, Error: ErrorAck, Status: 200, Due: time.Minute})
}

func (f *fixture) row0Message() (id string) {
	f.t.Helper()
	must(f.t, f.admin.QueryRow(f.t.Context(), "SELECT id FROM sc_flow.outbound_messages WHERE tenant_id=$1", f.tenant).Scan(&id))
	return id
}

// A failure leaves no answer, URL or field value behind, in the row, in the
// returned error or in the log.
func TestDeliveryErrorsHideAnswer(t *testing.T) {
	f := newFixture(t)
	f.w.Client.Resolver = noHosts{}
	const marker = "k3yM4rker"
	account := f.account(senderID, map[string]any{"Name": marker})
	var out bytes.Buffer
	log.SetOutput(&out)
	defer log.SetOutput(os.Stderr)
	f.respond(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("X-Marker", marker)
		w.WriteHeader(500)
		io.WriteString(w, marker)
	})
	for i, endpoint := range []string{f.url + "/" + marker + "?key=" + marker, "https://" + marker + ".invalid/", "http://" + marker + ".invalid/"} {
		id := f.queue(f.tenant, f.message(f.tenant, fmt.Sprintf("M%d", i), endpoint, "Name"), account, 0, 0)
		did, err := f.w.runOnceGuarded(t.Context())
		if !did || err != nil {
			t.Fatal(did, err)
		}
		if r := f.row(id); r.Error == "" || r.Attempts != 1 {
			t.Errorf("%d: %+v", i, r)
		}
	}
	if got := f.got(); len(got) != 1 || !strings.Contains(got[0].body, marker) {
		t.Fatalf("the marker was not sent: %+v", got)
	}
	// An error of the records service quotes the value.
	f.queue(f.tenant, f.row0Message(), account, time.Minute, 0)
	f.w.Records = failing(func() error { return &records.APIError{Code: "INVALID_FIELD", Message: marker} })
	_, err := f.w.runOnceGuarded(t.Context())
	if err == nil {
		t.Fatal("no error")
	}
	rows, qerr := f.admin.Query(t.Context(), "SELECT d::text FROM sc_flow.outbound_deliveries d WHERE tenant_id=$1", f.tenant)
	must(t, qerr)
	texts, qerr := pgx.CollectRows(rows, pgx.RowTo[string])
	must(t, qerr)
	if all := strings.ToLower(strings.Join(texts, "\n") + err.Error() + out.String()); len(texts) != 4 || strings.Contains(all, strings.ToLower(marker)) {
		t.Errorf("%d rows, or the marker in %s", len(texts), all)
	}
}

// noHosts knows no host name, so no test asks the machine's resolver.
type noHosts struct{}

func (noHosts) LookupNetIP(_ context.Context, _, host string) ([]netip.Addr, error) {
	return nil, &net.DNSError{Err: "no such host", Name: host, IsNotFound: true}
}

type failing func() error

func (fn failing) Within(context.Context, string, string, func(*records.Tx) error) error { return fn() }

// A value that can't be written fails its own delivery only.
func TestBuildLeavesBadValuesOut(t *testing.T) {
	t.Parallel()
	h := Header{OrgID: testOrg, ActionID: "04k000000000001AAA", Object: "Account", Columns: []Column{{"Name", "string"}}}
	ds := []delivery{{"04l000000000001AAA", "001000000000001AAA"}, {"04l000000000002AAA", "001000000000002AAA"}, {"04l000000000003AAA", "001000000000003AAA"}}
	values := map[string]map[string]any{ds[0].record: {"Name": "a"}, ds[1].record: {"Name": 7}}
	p := build(h, ds, values, maxEnvelopeBytes)
	if !slices.Equal(p.sent, []delivery{ds[0], ds[2]}) || !slices.Equal(p.bad, ds[1:2]) || len(p.rest) != 0 || strings.Contains(string(p.body), ds[1].id) {
		t.Errorf("%+v %s", p, p.body)
	}
	h.Object = "a b"
	if p = build(h, ds, values, maxEnvelopeBytes); len(p.bad) != 3 || len(p.sent) != 0 || p.body != nil {
		t.Errorf("a bad header: %+v", p)
	}
}
