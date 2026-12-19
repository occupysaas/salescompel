package platform

import (
	"context"
	"errors"
	"log"
	"maps"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"salescompel/internal/flow/runlog"
	"salescompel/internal/records"
)

func (s *Store) flushOutcomes(ctx context.Context, tenant string, o *records.Outcomes, cause error) {
	ctx = context.WithoutCancel(ctx)
	if err := s.refundFlowEmails(ctx, tenant, o); err != nil {
		log.Printf("refund flow email for tenant %s: %v", tenant, err)
	}
	fs := o.Failures()
	var pg *pgconn.PgError
	var api *records.APIError
	if len(fs) == 0 || errors.As(cause, &pg) || errors.Is(cause, context.Canceled) || errors.Is(cause, context.DeadlineExceeded) || errors.As(cause, &api) && api.Code == "UNABLE_TO_LOCK_ROW" {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", tenant); err != nil {
			return err
		}
		return runlog.Record(ctx, tx, tenant, fs, s.errorMail())
	})
	if err != nil {
		log.Printf("flush flow failures for tenant %s: %v", tenant, err)
	}
}

func (s *Store) refundFlowEmails(ctx context.Context, tenant string, o *records.Outcomes) error {
	refunds := o.EmailCredits()
	rs := o.Reservations()
	if len(refunds)+len(rs) == 0 {
		return nil
	}
	if refunds == nil {
		refunds = make(map[time.Time]int)
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	tx, err := emailTx(ctx, s, tenant)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if len(rs) > 0 {
		ids := make([]string, len(rs))
		for i, r := range rs {
			ids[i] = r.OutboxID
		}
		rows, err := tx.Query(ctx, "SELECT id FROM sc_flow.email_outbox WHERE tenant_id=$1 AND id=ANY($2::varchar[])", tenant, ids)
		if err != nil {
			return err
		}
		kept := make(map[string]bool, len(rs))
		var id string
		_, err = pgx.ForEachRow(rows, []any{&id}, func() error { kept[id] = true; return nil })
		if err != nil {
			return err
		}
		for _, r := range rs {
			if !kept[r.OutboxID] {
				refunds[r.At.UTC().Truncate(24*time.Hour)] += r.Count
			}
		}
	}
	scoped := *s
	scoped.tx = tx
	for _, day := range slices.SortedFunc(maps.Keys(refunds), time.Time.Compare) {
		if err := refundEmails(ctx, &scoped, tenant, refunds[day], day); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}
