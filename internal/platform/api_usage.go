package platform

import (
	"context"
	"log"
	"net/http"
	"strconv"
)

// countRequest counts one authenticated API request for the tenant's current
// UTC day and returns today's count including this request and the tenant's
// daily maximum (D30-26, D30-27). It is one upsert statement in its own short
// transaction, so concurrent requests never lose a count and a request that
// later rolls back is still counted.
func countRequest(ctx context.Context, s *Store, tenant string) (used, max int64, err error) {
	tx, err := s.begin(ctx)
	if err != nil {
		return 0, 0, err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", tenant); err != nil {
		return 0, 0, err
	}
	err = tx.QueryRow(ctx, `WITH u AS (
		INSERT INTO sc_setup.api_usage(tenant_id,day,requests) VALUES($1,(now() AT TIME ZONE 'utc')::date,1)
		ON CONFLICT (tenant_id,day) DO UPDATE SET requests=sc_setup.api_usage.requests+1 RETURNING requests)
		SELECT u.requests,(SELECT daily_api_requests FROM sc_catalog.settings WHERE tenant_id=$1) FROM u`, tenant).Scan(&used, &max)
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
	w.Header().Set("Sforce-Limit-Info", "api-usage="+strconv.FormatInt(used, 10)+"/"+strconv.FormatInt(max, 10))
	return used, max, true
}
