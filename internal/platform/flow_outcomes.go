package platform

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"salescompel/internal/flow/runlog"
	"salescompel/internal/records"
)

func (s *Store) flushOutcomes(ctx context.Context, tenant string, o *records.Outcomes, cause error) {
	fs := o.Failures()
	var pg *pgconn.PgError
	var api *records.APIError
	if len(fs) == 0 || errors.As(cause, &pg) || errors.Is(cause, context.Canceled) || errors.Is(cause, context.DeadlineExceeded) || errors.As(cause, &api) && api.Code == "UNABLE_TO_LOCK_ROW" {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", tenant); err != nil {
			return err
		}
		return runlog.Insert(ctx, tx, tenant, fs, nil)
	})
	if err != nil {
		log.Printf("flush flow failures for tenant %s: %v", tenant, err)
	}
}
