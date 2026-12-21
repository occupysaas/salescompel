package platform

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"salescompel/internal/metadata"
)

func (f readFixture) massMax(max int) {
	f.t.Helper()
	if e := f.s.SetOrgDefaults(context.Background(), f.tenant, metadata.OrgDefaults{DailyMassEmails: max}); e != nil {
		f.t.Fatal(e)
	}
	f.sqlAs("DELETE FROM sc_setup.email_usage WHERE tenant_id=$1", f.tenant)
}

// massTx runs fn in a transaction scoped to the tenant and commits it when
// commit is set.
func (f readFixture) massTx(commit bool, fn func(ctx context.Context, tx pgx.Tx)) {
	f.t.Helper()
	ctx := context.Background()
	tx, e := emailTx(ctx, f.s, f.tenant)
	if e != nil {
		f.t.Fatal(e)
	}
	defer tx.Rollback(ctx)
	fn(ctx, tx)
	if commit {
		if e := tx.Commit(ctx); e != nil {
			f.t.Fatal(e)
		}
	}
}

func (f readFixture) reserveMass(n int, now time.Time) bool {
	f.t.Helper()
	var ok bool
	f.massTx(true, func(ctx context.Context, tx pgx.Tx) {
		var e error
		if ok, e = reserveMassEmails(ctx, tx, f.tenant, n, now); e != nil {
			f.t.Fatal(e)
		}
	})
	return ok
}

func (f readFixture) massUsed(now time.Time) int64 {
	f.t.Helper()
	u, _, e := massEmailUsage(context.Background(), f.s, f.tenant, now)
	if e != nil {
		f.t.Fatal(e)
	}
	return u
}

func TestLimitsMassEmail(t *testing.T) {
	f := newWriteFixture(t)
	day := time.Date(2026, 3, 9, 12, 0, 0, 0, time.UTC)
	f.h = NewHandlerWithOptions(f.s, "", Options{Now: func() time.Time { return day }})
	limit := func(key string) map[string]any {
		code, _, body := f.getWithHeader("limits")
		if code != 200 {
			t.Fatal(code, body)
		}
		return body.(map[string]any)[key].(map[string]any)
	}
	f.sqlAs("UPDATE sc_catalog.settings SET daily_single_emails=NULL, daily_mass_emails=NULL WHERE tenant_id=$1", f.tenant)
	f.sqlAs("DELETE FROM sc_setup.email_usage WHERE tenant_id=$1", f.tenant)
	if m := limit("MassEmail"); m["Max"] != float64(5000) || m["Remaining"] != float64(5000) {
		t.Fatal(m)
	}
	if !f.reserveMass(3, day) {
		t.Fatal("refused")
	}
	if m, s := limit("MassEmail"), limit("SingleEmail"); m["Remaining"] != float64(4997) || s["Remaining"] != float64(5000) {
		t.Fatal(m, s)
	}
	f.reserve(2, day)
	if m, s := limit("MassEmail"), limit("SingleEmail"); m["Remaining"] != float64(4997) || s["Remaining"] != float64(4998) {
		t.Fatal(m, s)
	}
}

// org set's maximum holds, and DefaultLimit gives the built-in one back.
func TestMassEmailOrgSet(t *testing.T) {
	f := newReadFixture(t)
	f.massMax(10)
	if !f.reserveMass(10, emailDay) || f.reserveMass(1, emailDay) || f.massUsed(emailDay) != 10 {
		t.Fatal(f.massUsed(emailDay))
	}
	if e := f.s.SetOrgDefaults(context.Background(), f.tenant, metadata.OrgDefaults{DailyMassEmails: metadata.DefaultLimit}); e != nil {
		t.Fatal(e)
	}
	if u, m, e := massEmailUsage(context.Background(), f.s, f.tenant, emailDay); e != nil || u != 10 || m != 5000 {
		t.Fatal(u, m, e)
	}
	if e := f.s.SetOrgDefaults(context.Background(), f.tenant, metadata.OrgDefaults{DailyMassEmails: -2}); e == nil {
		t.Fatal("negative maximum accepted")
	}
}

func TestMassEmailFirstReservationOverMax(t *testing.T) {
	f := newReadFixture(t)
	f.massMax(3)
	if f.reserveMass(4, emailDay) {
		t.Fatal("over-max first reservation allowed")
	}
	var rows int
	f.sqlScan(&rows, "SELECT count(*) FROM sc_setup.email_usage WHERE tenant_id=$1", f.tenant)
	if rows != 0 {
		t.Fatal(rows)
	}
	// A charge of 0 is allowed and writes nothing; a negative one is an error.
	if !f.reserveMass(0, emailDay) {
		t.Fatal("zero refused")
	}
	f.massTx(false, func(ctx context.Context, tx pgx.Tx) {
		if _, e := reserveMassEmails(ctx, tx, f.tenant, -1, emailDay); e == nil {
			t.Fatal("negative accepted")
		}
	})
	// A new day's row from a list email keeps single email's count at 0.
	if !f.reserveMass(2, emailDay) || f.emailUsed(emailDay) != 0 || !f.reserve(1, emailDay) || f.emailUsed(emailDay) != 1 {
		t.Fatal(f.emailUsed(emailDay))
	}
}

func TestMassEmailRollbackGivesBack(t *testing.T) {
	f := newReadFixture(t)
	f.massMax(10)
	f.massTx(false, func(ctx context.Context, tx pgx.Tx) {
		if ok, e := reserveMassEmails(ctx, tx, f.tenant, 4, emailDay); e != nil || !ok {
			t.Fatal(ok, e)
		}
	})
	if f.massUsed(emailDay) != 0 {
		t.Fatal(f.massUsed(emailDay))
	}
}

// A refund lowers the day that was charged, not today, and never below 0.
func TestMassEmailRefundChargedDay(t *testing.T) {
	f := newReadFixture(t)
	f.massMax(10)
	next := emailDay.Add(time.Hour) // after midnight UTC
	if !f.reserveMass(3, emailDay) || !f.reserveMass(2, next) {
		t.Fatal("refused")
	}
	refund := func(n int, day time.Time) {
		f.massTx(true, func(ctx context.Context, tx pgx.Tx) {
			if e := refundMassEmails(ctx, tx, f.tenant, n, day); e != nil {
				t.Fatal(e)
			}
		})
	}
	refund(1, emailDay)
	if f.massUsed(emailDay) != 2 || f.massUsed(next) != 2 {
		t.Fatal(f.massUsed(emailDay), f.massUsed(next))
	}
	refund(5, emailDay)
	if f.massUsed(emailDay) != 0 || f.massUsed(next) != 2 {
		t.Fatal(f.massUsed(emailDay), f.massUsed(next))
	}
	refund(1, emailDay.AddDate(0, 0, -9)) // a day without a row
	f.massTx(false, func(ctx context.Context, tx pgx.Tx) {
		if e := refundMassEmails(ctx, tx, f.tenant, 0, emailDay); e == nil {
			t.Fatal("zero refund accepted")
		}
	})
}

func TestMassEmailConcurrentReserve(t *testing.T) {
	f := newReadFixture(t)
	f.massMax(10)
	var ok atomic.Int64
	var wg sync.WaitGroup
	ctx := context.Background()
	start := make(chan struct{})
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			tx, e := emailTx(ctx, f.s, f.tenant)
			if e != nil {
				t.Error(e)
				return
			}
			defer tx.Rollback(ctx)
			<-start
			got, e := reserveMassEmails(ctx, tx, f.tenant, 6, emailDay)
			if e == nil {
				e = tx.Commit(ctx)
			}
			if e != nil {
				t.Error(e)
			} else if got {
				ok.Add(1)
			}
		}()
	}
	close(start)
	wg.Wait()
	if ok.Load() != 1 || f.massUsed(emailDay) != 6 {
		t.Fatal(ok.Load(), f.massUsed(emailDay))
	}
}
