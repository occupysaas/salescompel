package platform

import (
	"context"
	"fmt"
	"sync"
	"testing"
)

// withinOneDay runs check again when the UTC day changed while it ran,
// because the count starts over with the day.
func withinOneDay(f readFixture, check func() error) {
	f.t.Helper()
	day := func() (d string) {
		f.sqlScan(&d, "SELECT (now() AT TIME ZONE 'utc')::date::text")
		return d
	}
	for {
		before := day()
		e := check()
		if day() != before {
			continue
		}
		if e != nil {
			f.t.Fatal(e)
		}
		return
	}
}

// D48-05: requests counted at the same time end in an exact sum spread over
// several rows, and never reach another tenant's count.
func TestUsageShardsCountExactly(t *testing.T) {
	a, b := newWriteFixture(t), newWriteFixture(t)
	ctx := context.Background()
	today := func(f writeFixture) (sum int64, shards int) {
		const from = " FROM sc_setup.api_usage WHERE tenant_id=$1 AND day=(now() AT TIME ZONE 'utc')::date"
		f.sqlScan(&sum, "SELECT coalesce(sum(requests),0)::bigint"+from, f.tenant)
		f.sqlScan(&shards, "SELECT count(*)"+from, f.tenant)
		return sum, shards
	}
	withinOneDay(a.readFixture, func() error {
		beforeA, _ := today(a)
		beforeB, _ := today(b)
		const requests = 200
		errs := make(chan error, requests)
		var wg sync.WaitGroup
		for range requests {
			wg.Go(func() {
				_, _, e := countRequest(ctx, a.s, a.tenant)
				errs <- e
			})
		}
		wg.Wait()
		close(errs)
		for e := range errs {
			if e != nil {
				return e
			}
		}
		sum, shards := today(a)
		if sum-beforeA != requests {
			return fmt.Errorf("counted %d of %d", sum-beforeA, requests)
		}
		if shards < 2 || shards > usageShards {
			return fmt.Errorf("%d shards", shards)
		}
		if other, _ := today(b); other != beforeB {
			return fmt.Errorf("another tenant's count %d -> %d", beforeB, other)
		}
		used, _, e := countRequests(ctx, a.s, a.tenant, 5)
		if e != nil || used != sum+5 {
			return fmt.Errorf("after 5 more than %d: %d, %v", sum, used, e)
		}
		return nil
	})
}

// Counts of one day sent one after another never go back, whichever rows they
// land in.
func TestUsageNeverDecreasesInSequence(t *testing.T) {
	f := newWriteFixture(t)
	withinOneDay(f.readFixture, func() error {
		last, _, e := countRequest(context.Background(), f.s, f.tenant)
		if e != nil {
			return e
		}
		for range 50 {
			used, _, e := countRequest(context.Background(), f.s, f.tenant)
			if e != nil || used != last+1 {
				return fmt.Errorf("%d after %d: %v", used, last, e)
			}
			last = used
		}
		return nil
	})
}
