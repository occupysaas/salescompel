package platform

import (
	"bytes"
	"os"
	"testing"
	"time"

	"salescompel/internal/mail/mailtest"
	"salescompel/internal/mail/outbox"
)

func (f emailFixture) mailWorker(t *testing.T) *outbox.Worker {
	t.Helper()
	ws, err := OpenMailWorker(t.Context(), os.Getenv("TEST_RECORDS_URL"), 1, f.mailer)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(ws.Close)
	w := ws.mailWorker(0)
	w.TenantScope = f.tenant
	return w
}

// sendFile sends a logged email with one file of size bytes.
func (f emailFixture) sendFile(t *testing.T, size int) []byte {
	t.Helper()
	setTestBlobStore(t, f.s)
	data := bytes.Repeat([]byte("large"), size/5+1)[:size]
	file, _ := fileVersion(t, f.writeFixture, f.user, fileFields("Large", "large.bin", data))
	in := basicEmail()
	in.Log, in.Attachments = true, []string{file}
	if e := f.send(f.user, in); e != nil {
		t.Fatal(e)
	}
	return data
}

// An email above emailQueueBytes is logged and charged by its request and sent
// by a mail worker; one at the limit goes out within the request (issue 178).
func TestLargeEmailIsQueued(t *testing.T) {
	f := newEmailFixture(t)
	data := f.sendFile(t, emailQueueBytes+1)
	if n := len(f.sink.Messages()); n != 0 {
		t.Fatalf("the request sent %d messages", n)
	}
	if m, _, _ := f.counts(); m != 1 || f.emailUsed(time.Now()) != 1 {
		t.Fatalf("logged %d, charged %d", m, f.emailUsed(time.Now()))
	}
	w := f.mailWorker(t)
	if did, err := w.RunOnce(t.Context()); err != nil || !did {
		t.Fatalf("did=%v err=%v", did, err)
	}
	if files := f.onlyFiles(t); len(files) != 1 || files[0].name != "Large.bin" || !bytes.Equal(files[0].data, data) {
		t.Fatalf("sent %d files", len(files))
	}
	if did, err := w.RunOnce(t.Context()); err != nil || did {
		t.Fatalf("a second round: did=%v err=%v", did, err)
	}
}

func TestEmailAtQueueLimitIsSentAtOnce(t *testing.T) {
	f := newEmailFixture(t)
	data := f.sendFile(t, emailQueueBytes)
	if files := f.onlyFiles(t); len(files) != 1 || !bytes.Equal(files[0].data, data) {
		t.Fatalf("sent %d files", len(files))
	}
}

// A large email that fails for good shows on its log.
func TestLargeEmailFailureMarksLog(t *testing.T) {
	f := newEmailFixture(t, mailtest.RejectAll(550))
	f.sendFile(t, emailQueueBytes+1)
	w := f.mailWorker(t)
	now := time.Now()
	w.Now = func() time.Time { return now }
	for range outbox.MaxAttempts {
		if did, err := w.RunOnce(t.Context()); err != nil || !did {
			t.Fatalf("did=%v err=%v", did, err)
		}
		now = now.Add(time.Hour)
	}
	var bounced bool
	f.sqlScan(&bounced, "SELECT is_bounced FROM public.email_messages WHERE tenant_id=$1", f.tenant)
	if !bounced {
		t.Fatal("the logged email isn't marked")
	}
}
