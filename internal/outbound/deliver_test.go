package outbound

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"salescompel/internal/records"
)

// A refused delivery goes out again under the same id, and the acknowledgment
// takes the row away together with its recorded failure.
func TestDeliveryRefusedThenAcknowledged(t *testing.T) {
	f := newFixture(t)
	id := f.queue(f.tenant, f.message(f.tenant, "Sent", f.url), newID(t, "001"), 0, 0)
	f.respond(func(w http.ResponseWriter, _ *http.Request) {
		io.WriteString(w, strings.Replace(acked, "true", "false", 1))
	})
	f.run(true)
	contains(t, f.oneRequest().body, "<Notification><Id>"+id+"</Id>")
	f.want("refused", id, row{State: "pending", Attempts: 1, Error: ErrorAck, Status: 200, Due: time.Minute})
	f.respond(nil)
	f.now = f.now.Add(time.Minute)
	f.run(true)
	contains(t, f.oneRequest().body, "<Notification><Id>"+id+"</Id>")
	f.want("acknowledged", id, row{})
}

// A message that is turned off or deleted once its batch is claimed sends
// nothing, and nothing is read for it.
func TestDeliveryOffAfterClaim(t *testing.T) {
	f := newFixture(t)
	f.before = func() { t.Error("the records were read") }
	for name, tc := range map[string]struct {
		change string
		want   row
	}{
		"Off":  {"UPDATE sc_flow.outbound_messages SET sending=false WHERE tenant_id=$1 AND name='Off'", row{State: "pending"}},
		"Gone": {"DELETE FROM sc_flow.outbound_messages WHERE tenant_id=$1 AND name='Gone'", row{}},
	} {
		id := f.queue(f.tenant, f.message(f.tenant, name, f.url), newID(t, "001"), 0, 0)
		b := f.claimed("one")
		f.exec(tc.change)
		must(t, f.w.deliver(t.Context(), f.tenant, "one", b))
		f.want(name, id, tc.want)
	}
	if n := len(f.got()); n != 0 {
		t.Errorf("%d requests", n)
	}
}

// An error of ours or a shutdown before the renewed lease is no attempt, because
// nothing left. The wait keeps a lasting error from repeating in every round.
func TestDeliveryErrorBeforeSend(t *testing.T) {
	f := newFixture(t)
	message := f.message(f.tenant, "Sent", f.url)
	back := row{State: "pending", Attempts: 2, Due: errorWait}
	for _, when := range []string{"reading the message", "reading the records", "renewing the lease"} {
		id := f.queue(f.tenant, message, newID(t, "001"), 0, 2)
		b := f.claimed("one")
		ctx, stop := context.WithCancel(t.Context())
		switch when {
		case "reading the message":
			stop()
		case "reading the records":
			f.before = stop
		default:
			f.after = stop
		}
		if err := f.w.deliver(ctx, f.tenant, "one", b); !errors.Is(err, context.Canceled) {
			t.Errorf("a shutdown when %s: %v", when, err)
		}
		stop()
		f.before, f.after = nil, nil
		f.want("a shutdown when "+when, id, back)
		f.exec("DELETE FROM sc_flow.outbound_deliveries WHERE tenant_id=$1")
	}

	id := f.queue(f.tenant, message, newID(t, "001"), 0, 2)
	reads := 0
	f.w.Records = failing(func() error { reads++; return &records.APIError{Code: "INVALID_FIELD"} })
	for i := range 2 {
		if did, err := f.w.RunOnce(t.Context()); !did || err == nil || !strings.Contains(err.Error(), "INVALID_FIELD") {
			t.Fatal(did, err)
		}
		f.want("a lasting error", id, back)
		f.run(false)
		if reads != i+1 {
			t.Fatalf("%d reads, want %d", reads, i+1)
		}
		f.now = f.now.Add(errorWait)
	}
	if n := len(f.got()); n != 0 {
		t.Errorf("%d requests", n)
	}
	f.w.Records = f
	f.run(true)
	f.want("sent", id, row{})
}

// Values of every kind come out of the database in the form of the envelope. A
// record can have two deliveries in one batch, and one whose record id is
// malformed fails alone.
func TestDeliveryValues(t *testing.T) {
	f := newFixture(t)
	message := f.messageOf("Opportunity", f.tenant, "Sent", f.url, "Name", "AccountId", "Amount", "Probability", "CloseDate", "CreatedDate", "IsClosed", "NextStep")
	tag, err := f.admin.Exec(t.Context(), "UPDATE sc_setup.workflow_actions SET source=replace(source,'<apiVersion>65.0<','<apiVersion>65<') WHERE tenant_id=$1 AND source LIKE '%<apiVersion>65.0<%'", f.tenant)
	if err != nil || tag.RowsAffected() != 1 {
		t.Fatal(tag, err)
	}
	account := f.account(senderID, map[string]any{"Name": "a"})
	deal := f.record("Opportunity", senderID, map[string]any{"Name": "Deal", "StageName": "Qualify", "CloseDate": "2040-02-03", "AccountId": account, "Amount": json.Number("1234.5"), "Probability": json.Number("40")})
	f.exec("UPDATE public.opportunities SET created_date='2039-05-06 07:08:09+02' WHERE tenant_id=$1 AND id=$2", deal)
	first := f.queue(f.tenant, message, deal, 2*time.Second, 0)
	bad := f.queue(f.tenant, message, "006-malformed-id'", time.Second, 0)
	second := f.queue(f.tenant, message, deal, 0, 0)
	f.run(true)
	body := f.oneRequest().body
	contains(t, body, "/services/Soap/c/65.0/", "/services/Soap/u/65.0/")
	fields := map[string]string{"Id": deal, "Name": "Deal", "AccountId": account, "Amount": "1234.5", "Probability": "40.0", "CloseDate": "2040-02-03", "CreatedDate": "2039-05-06T05:08:09.000Z", "IsClosed": "false"}
	for _, id := range []string{first, second} {
		_, rest, ok := strings.Cut(body, "<Notification><Id>"+id+"</Id>")
		object, _, _ := strings.Cut(rest, "</Notification>")
		if !ok {
			t.Fatalf("no notification %s in %s", id, body)
		}
		for name, value := range fields {
			contains(t, object, "<sf:"+name+">"+value+"</sf:"+name+">")
		}
		if n := len(regexp.MustCompile("<sf:").FindAllString(object, -1)); n != len(fields) {
			t.Errorf("%d elements, want %d: %s", n, len(fields), object)
		}
		f.want("sent", id, row{})
	}
	if strings.Contains(body, bad) {
		t.Error("the malformed one was sent")
	}
	f.want("malformed", bad, row{State: "pending", Attempts: 1, Error: ErrorMessage, Due: time.Minute})
}
