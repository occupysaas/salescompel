package platform

import (
	"context"
	"errors"
	"log"
	"math/rand/v2"
	"net/http"
	"strconv"
)

// usageShards is the number of rows that hold one tenant's count of a day, as
// the check on sc_setup.api_usage.shard (migration "usage limits").
const usageShards = 16

// countRequest counts one authenticated API request for the tenant's current
// UTC day and returns today's count including this request and the tenant's
// daily maximum (D30-26, D30-27). It is one upsert statement in its own short
// transaction, so concurrent requests never lose a count and a request that
// later rolls back is still counted. The count goes to a random one of
// usageShards rows (D48-05): the total is exact, but a request does not see
// requests counted at the same moment in another row, so the returned count
// is sure to grow only between requests of one day sent one after another.
func countRequest(ctx context.Context, s *Store, tenant string) (used, max int64, err error) {
	return countRequests(ctx, s, tenant, 1)
}

// countRequests counts n (n >= 1) API requests at once, the way countRequest
// counts one, and returns today's total including them. D51-06
func countRequests(ctx context.Context, s *Store, tenant string, n int64) (used, max int64, err error) {
	if n < 1 {
		return 0, 0, errors.New("api usage count must be positive")
	}
	tx, err := s.begin(ctx)
	if err != nil {
		return 0, 0, err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", tenant); err != nil {
		return 0, 0, err
	}
	err = tx.QueryRow(ctx, `WITH u AS (
		INSERT INTO sc_setup.api_usage(tenant_id,day,shard,requests) VALUES($1,(now() AT TIME ZONE 'utc')::date,$3,$2)
		ON CONFLICT (tenant_id,day,shard) DO UPDATE SET requests=sc_setup.api_usage.requests+$2 RETURNING day,requests)
		SELECT u.requests+(SELECT coalesce(sum(o.requests),0) FROM sc_setup.api_usage o WHERE o.tenant_id=$1 AND o.day=u.day AND o.shard<>$3)::bigint,
		(SELECT daily_api_requests FROM sc_catalog.settings WHERE tenant_id=$1) FROM u`, tenant, n, rand.IntN(usageShards)).Scan(&used, &max)
	if err != nil {
		return 0, 0, err
	}
	return used, max, tx.Commit(ctx)
}

// countAndAnnounce counts the request and sets Sforce-Limit-Info before any
// body is written. A counting failure is logged without values and never
// fails the request; the header is then left off.
func countAndAnnounce(ctx context.Context, s *Store, tenant string, w http.ResponseWriter) (used, max int64, ok bool) {
	used, max, err := countRequest(ctx, s, tenant)
	if err != nil {
		log.Printf("api usage count failed")
		return 0, 0, false
	}
	announceUsage(w, used, max)
	return used, max, true
}

// countMoreAndAnnounce counts n more requests for a request already counted
// on arrival (a Composite Batch counts one per subrequest, D51-06) and sets
// Sforce-Limit-Info from the new total. Call it before any body is written. A
// counting failure is logged without values and never fails the request; the
// header from arrival then stays.
func countMoreAndAnnounce(ctx context.Context, s *Store, tenant string, w http.ResponseWriter, n int64) {
	used, max, err := countRequests(ctx, s, tenant, n)
	if err != nil {
		log.Printf("api usage count failed")
		return
	}
	announceUsage(w, used, max)
}

func announceUsage(w http.ResponseWriter, used, max int64) {
	w.Header().Set("Sforce-Limit-Info", "api-usage="+strconv.FormatInt(used, 10)+"/"+strconv.FormatInt(max, 10))
}
