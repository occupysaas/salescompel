package platform

import (
	"os"
	"strings"
	"testing"

	"salescompel/internal/mail"
)

func TestOpenMailWorkerRefusesWhenEmailIsOff(t *testing.T) {
	url := os.Getenv("TEST_RECORDS_URL")
	if _, err := OpenMailWorker(t.Context(), url, 1, mail.Disabled{}); err == nil {
		t.Fatal("opened with email off")
	}
	if _, err := OpenMailWorker(t.Context(), url, 1, nil); err == nil {
		t.Fatal("opened without a sender")
	}
}

func TestMailWorkerSendsFlowEmailToSink(t *testing.T) {
	f := queueFixture(t)
	installAfterSaveFlow(t, f.readFixture, "Opportunity", mailStep("a@example.com", "", ""))
	f.created("Opportunity", f.oppBody("mail worker"))
	f.queued(1)
	ws, err := OpenMailWorker(t.Context(), os.Getenv("TEST_RECORDS_URL"), 1, f.mailer)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(ws.Close)
	w := ws.mailWorker(0)
	w.TenantScope = f.tenant
	if did, err := w.RunOnce(t.Context()); err != nil || !did {
		t.Fatalf("did=%v err=%v", did, err)
	}
	got := f.sink.Messages()
	if len(got) != 1 || !strings.Contains(string(got[0].Data), "Subject: Hello") || len(got[0].To) != 1 || got[0].To[0] != "a@example.com" {
		t.Fatalf("sink got %+v", got)
	}
	var state string
	f.sqlScan(&state, "SELECT state FROM sc_flow.email_outbox WHERE tenant_id=$1", f.tenant)
	if state != "sent" {
		t.Fatalf("row is %s", state)
	}
}
