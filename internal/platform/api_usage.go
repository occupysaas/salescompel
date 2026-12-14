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

// usageToday returns today's count and the tenant's daily maximum without
// counting anything.
func usageToday(ctx context.Context, s *Store, tenant string) (used, max int64, err error) {
	tx, err := s.begin(ctx)
	if err != nil {
		return 0, 0, err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", tenant); err != nil {
		return 0, 0, err
	}
	err = tx.QueryRow(ctx, `SELECT (SELECT coalesce(sum(requests),0) FROM sc_setup.api_usage WHERE tenant_id=$1 AND day=(now() AT TIME ZONE 'utc')::date)::bigint,
		daily_api_requests FROM sc_catalog.settings WHERE tenant_id=$1`, tenant).Scan(&used, &max)
	return used, max, err
}

// countsTowardAllowance says whether the caller's requests use up the
// tenant's DailyApiRequests. Those of the web app's client (D48-06) and of
// the operator's export (D48-24) do not.
func countsTowardAllowance(s *Store, p Principal) bool {
	return !s.uncounted && p.Client != WebClientID
}

// chargeRequests counts n requests of the caller before they run, sets
// Sforce-Limit-Info and returns the refusal when the tenant's daily allowance
// is passed (D48-23), or when the count fails (D48-04). A refused request
// stays counted. Call it before any body is written.
func chargeRequests(ctx context.Context, s *Store, p Principal, w http.ResponseWriter, n int64) *APIError {
	if !countsTowardAllowance(s, p) {
		return nil
	}
	used, max, err := countRequests(ctx, s, p.Tenant, n)
	if err != nil {
		log.Printf("api usage count failed")
		return &APIError{Status: http.StatusServiceUnavailable, Code: "SERVER_UNAVAILABLE", Message: "Request failed"}
	}
	announceUsage(w, used, max)
	if used > max {
		return &APIError{Status: http.StatusForbidden, Code: "REQUEST_LIMIT_EXCEEDED", Message: "The organization has used up its API requests for today."}
	}
	return nil
}

func announceUsage(w http.ResponseWriter, used, max int64) {
	w.Header().Set("Sforce-Limit-Info", "api-usage="+strconv.FormatInt(used, 10)+"/"+strconv.FormatInt(max, 10))
}
