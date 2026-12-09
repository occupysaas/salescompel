package bulk

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// appendEvent writes one outbox row in tx. The tenant's counter row is
// locked by the upsert until tx ends, so sequence numbers are gapless and
// in commit order per tenant; a rolled-back change leaves no event and no
// gap. Nothing reads the outbox in Plan 32 (G32-05): a later publisher sets
// published_at.
func appendEvent(ctx context.Context, tx pgx.Tx, tenant, job string, state State, at time.Time) error {
	var seq int64
	if e := tx.QueryRow(ctx, `INSERT INTO sc_bulk.event_counters(tenant_id,last_seq) VALUES($1,1)
 ON CONFLICT(tenant_id) DO UPDATE SET last_seq=sc_bulk.event_counters.last_seq+1 RETURNING last_seq`, tenant).Scan(&seq); e != nil {
		return e
	}
	_, e := tx.Exec(ctx, "INSERT INTO sc_bulk.job_events(tenant_id,seq,job_id,state,at) VALUES($1,$2,$3,$4,$5)", tenant, seq, job, string(state), at)
	return e
}
