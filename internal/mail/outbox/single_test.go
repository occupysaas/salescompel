package outbox

import (
	"context"
	"slices"
	"testing"
	"time"

	"salescompel/internal/mail/mailtest"
)

func (f *fixture) single(tenant string) string {
	id := f.insert(tenant, row{kind: "single", messageID: "<large@example.invalid>", rcp: "p@example.invalid"})
	_, err := f.admin.Exec(f.t.Context(), "UPDATE sc_flow.email_outbox SET email_message_id='02s000000000001AAA' WHERE tenant_id=$1 AND id=$2", tenant, id)
	must(f.t, err)
	return id
}

// watch records the logged emails that w marks as undelivered.
func watch(w *Worker) *[]string {
	var marked []string
	w.Undelivered = func(_ context.Context, _, message, category string, _ time.Time) error {
		marked = append(marked, message+" "+category)
		return nil
	}
	return &marked
}

// A large single email whose outcome is open is never sent again, and its log
// isn't marked: the server may have taken it.
func TestSingleUncertainIsUnknown(t *testing.T) {
	f := newFixture(t)
	tenant := f.tenant("a")
	id := f.single(tenant)
	drop, w := f.smtp(mailtest.DropAfterMessage())
	marked := watch(w)
	f.drain(w)
	good := mailtest.Start(t)
	f.restart(good)
	if len(drop.Messages()) != 1 || len(good.Messages()) != 0 {
		t.Fatalf("sent %d, then %d", len(drop.Messages()), len(good.Messages()))
	}
	if s := f.get(tenant, id); s.State != "failed" || s.LastError != categoryUnknown || s.HasMessage {
		t.Fatalf("row %+v", s)
	}
	if len(*marked) != 0 {
		t.Fatal("marked", *marked)
	}
}

// A lease that ran out after the handover ends the email as unknown, and it
// lasts longer than other mail's.
func TestSingleLeaseExpiredIsUnknown(t *testing.T) {
	f := newFixture(t)
	tenant := f.tenant("a")
	id := f.single(tenant)
	sink, w := f.smtp()
	f.handOver(w, tenant, false)
	f.now = f.now.Add(w.leaseDuration() + time.Second)
	f.drain(w)
	if s := f.get(tenant, id); s.State != "sending" {
		t.Fatalf("reclaimed within its lease: %+v", s)
	}
	f.now = f.now.Add(w.leaseFor("single"))
	f.drain(w)
	if s := f.get(tenant, id); s.State != "failed" || s.LastError != categoryUnknown || len(sink.Messages()) != 0 {
		t.Fatalf("row %+v, sent %d", s, len(sink.Messages()))
	}
}

// A refusal is certain: the email is tried five times, then its log is marked.
func TestSingleCertainFailureRetried(t *testing.T) {
	f := newFixture(t)
	tenant := f.tenant("a")
	id := f.single(tenant)
	_, w := f.smtp(mailtest.RejectAll(550))
	marked := watch(w)
	for i := range MaxAttempts {
		if len(*marked) != 0 {
			t.Fatal("marked after", i, "attempts")
		}
		f.drain(w)
		f.now = f.now.Add(time.Hour)
	}
	if s := f.get(tenant, id); s.State != "failed" || s.Attempts != MaxAttempts || s.HasMessage {
		t.Fatalf("row %+v", s)
	}
	if want := []string{"02s000000000001AAA recipient refused (550)"}; !slices.Equal(*marked, want) {
		t.Fatalf("marked %q, want %q", *marked, want)
	}
	if len(f.logs(tenant)) != 0 {
		t.Fatal("a single email is in the flow run log")
	}
}
