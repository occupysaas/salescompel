package platform

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

var emailDay = time.Date(2026, 12, 14, 23, 30, 0, 0, time.UTC)

func (f readFixture) emailMax(max int) {
	f.t.Helper()
	f.sqlAs("UPDATE sc_catalog.settings SET daily_single_emails=$2 WHERE tenant_id=$1", f.tenant, max)
	f.sqlAs("DELETE FROM sc_setup.email_usage WHERE tenant_id=$1", f.tenant)
}

func (f readFixture) reserve(n int, now time.Time) bool {
	f.t.Helper()
	ok, e := reserveEmails(context.Background(), f.s, f.tenant, n, now)
	if e != nil {
		f.t.Fatal(e)
	}
	return ok
}

func (f readFixture) emailUsed(now time.Time) int64 {
	f.t.Helper()
	u, _, e := emailUsage(context.Background(), f.s, f.tenant, now)
	if e != nil {
		f.t.Fatal(e)
	}
	return u
}

func TestEmailAllowanceStopsAtMax(t *testing.T) {
	f := newReadFixture(t)
	f.emailMax(3)
	if !f.reserve(2, emailDay) || f.reserve(2, emailDay) || !f.reserve(1, emailDay) || f.reserve(1, emailDay) {
		t.Fatal("reservations did not stop at the maximum")
	}
	if u, m, e := emailUsage(context.Background(), f.s, f.tenant, emailDay); e != nil || u != 3 || m != 3 {
		t.Fatal(u, m, e)
	}
	// A first reservation above the maximum is refused and leaves no row.
	f.emailMax(3)
	if f.reserve(4, emailDay) {
		t.Fatal("over-max first reservation allowed")
	}
	var rows int
	f.sqlScan(&rows, "SELECT count(*) FROM sc_setup.email_usage WHERE tenant_id=$1", f.tenant)
	if rows != 0 {
		t.Fatal(rows)
	}
}

func TestEmailAllowanceRefund(t *testing.T) {
	f := newReadFixture(t)
	f.emailMax(3)
	f.reserve(3, emailDay)
	if e := refundEmails(context.Background(), f.s, f.tenant, 2, emailDay); e != nil || f.emailUsed(emailDay) != 1 {
		t.Fatal(e, f.emailUsed(emailDay))
	}
	if !f.reserve(2, emailDay) {
		t.Fatal("refunded emails not available")
	}
	if e := refundEmails(context.Background(), f.s, f.tenant, 10, emailDay); e != nil || f.emailUsed(emailDay) != 0 {
		t.Fatal(e, f.emailUsed(emailDay))
	}
	if e := refundEmails(context.Background(), f.s, f.tenant, 1, emailDay.AddDate(0, 0, 5)); e != nil {
		t.Fatal(e)
	}
}

func TestEmailAllowancePerTenantAndDay(t *testing.T) {
	f, other := newReadFixture(t), newReadFixture(t)
	f.emailMax(2)
	other.emailMax(2)
	if !f.reserve(2, emailDay) || f.reserve(1, emailDay) {
		t.Fatal("first tenant")
	}
	if !other.reserve(2, emailDay) || other.emailUsed(emailDay) != 2 {
		t.Fatal("second tenant shares the first one's count")
	}
	// The next UTC day starts at zero; 23:30 UTC and a +02:00 clock after midnight are one day.
	if !f.reserve(1, emailDay.Add(time.Hour)) {
		t.Fatal("next day")
	}
	zone := time.FixedZone("x", 2*3600)
	if f.emailUsed(emailDay.In(zone)) != 2 {
		t.Fatal(f.emailUsed(emailDay.In(zone)))
	}
}

func TestEmailAllowanceConcurrentReserve(t *testing.T) {
	f := newReadFixture(t)
	f.emailMax(5)
	var ok atomic.Int64
	var wg sync.WaitGroup
	for range 10 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if got, e := reserveEmails(context.Background(), f.s, f.tenant, 1, emailDay); e != nil {
				t.Error(e)
			} else if got {
				ok.Add(1)
			}
		}()
	}
	wg.Wait()
	if ok.Load() != 5 || f.emailUsed(emailDay) != 5 {
		t.Fatal(ok.Load(), f.emailUsed(emailDay))
	}
}

func TestLimitsSingleEmail(t *testing.T) {
	f := newWriteFixture(t)
	// The handler's clock, not the wall clock, picks the day.
	day := time.Date(2026, 3, 9, 12, 0, 0, 0, time.UTC)
	f.h = NewHandlerWithOptions(f.s, "", Options{Now: func() time.Time { return day }})
	single := func() map[string]any {
		code, _, body := f.getWithHeader("limits")
		if code != 200 {
			t.Fatal(code, body)
		}
		return body.(map[string]any)["SingleEmail"].(map[string]any)
	}
	f.sqlAs("UPDATE sc_catalog.settings SET daily_single_emails=NULL WHERE tenant_id=$1", f.tenant)
	f.sqlAs("DELETE FROM sc_setup.email_usage WHERE tenant_id=$1", f.tenant)
	if s := single(); s["Max"] != float64(5000) || s["Remaining"] != float64(5000) {
		t.Fatal(s)
	}
	f.emailMax(4)
	f.reserve(3, day)
	if s := single(); s["Max"] != float64(4) || s["Remaining"] != float64(1) {
		t.Fatal(s)
	}
	// A count above a lowered maximum never shows below 0.
	f.sqlAs("UPDATE sc_catalog.settings SET daily_single_emails=2 WHERE tenant_id=$1", f.tenant)
	if s := single(); s["Max"] != float64(2) || s["Remaining"] != float64(0) {
		t.Fatal(s)
	}
}
