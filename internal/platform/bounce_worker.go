package platform

import (
	"context"
	"errors"
	"log"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/mail/bounce"
	"salescompel/internal/mail/pop3"
	"salescompel/internal/policy"
)

const (
	bounceLock   = "SELECT pg_try_advisory_lock(hashtextextended('sc_flow.bounce_poll',0))"
	bounceUnlock = "SELECT pg_advisory_unlock(hashtextextended('sc_flow.bounce_poll',0))"

	bounceTokenKeep = 30 * 24 * time.Hour
)

// OpenBounceWorker opens a separate records pool for the poller of the bounce
// mailbox: one connection holds the lock of a round, one stores reports.
func OpenBounceWorker(ctx context.Context, recordsURL string) (*Store, error) {
	if recordsURL == "" {
		return nil, errors.New("DATABASE_URL required")
	}
	pool, err := checkedPoolSized(ctx, recordsURL, "salescompel_records", 2)
	if err != nil {
		return nil, err
	}
	return &Store{sidePool: new(sidePool), pool: pool, perms: &policy.Cache{}}, nil
}

// RunBouncePoller polls mailbox for reports to base until ctx ends.
func (s *Store) RunBouncePoller(ctx context.Context, base bounce.Base, mailbox *pop3.Server) error {
	return s.bouncePoller(base, mailbox).Run(ctx)
}

func (s *Store) bouncePoller(base bounce.Base, mailbox *pop3.Server) *bounce.Poller {
	var pruned time.Time
	return &bounce.Poller{Mailbox: mailbox, Base: base, Begin: func(ctx context.Context, now time.Time) (bounce.Apply, func(), bool, error) {
		end, ok, err := s.lockBounces(ctx)
		if err != nil || !ok {
			return nil, nil, false, err
		}
		started := false
		defer func() {
			if !started { // a panic: the lock would stay
				end()
			}
		}()
		if pruned.IsZero() || !now.Before(pruned.Add(time.Hour)) {
			pruned = now
			// Old tokens are no reason to leave new reports unread.
			if err := s.pruneBounceTokens(ctx, now); err != nil {
				log.Printf("bounce mailbox: old tokens stay: %s", bounce.Category(err))
			}
		}
		started = true
		keys := s.BounceKeys()
		return func(ctx context.Context, r bounce.Report, now time.Time) (bool, error) {
			result, err := s.ApplyBounce(ctx, keys, r, now)
			return result != BounceUnknown, err
		}, end, true, nil
	}}
}

// lockBounces lets one process poll at a time.
func (s *Store) lockBounces(ctx context.Context) (unlock func(), ok bool, err error) {
	conn, err := s.pool.Acquire(ctx)
	if err != nil {
		return nil, false, err
	}
	if err = conn.QueryRow(ctx, bounceLock).Scan(&ok); err != nil || !ok {
		conn.Release()
		return nil, false, err
	}
	return func() {
		// A session lock must never go back to the pool.
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if _, err := conn.Exec(ctx, bounceUnlock); err != nil {
			_ = conn.Conn().Close(ctx)
		}
		conn.Release()
	}, true, nil
}

// pruneBounceTokens deletes the tokens that are too old for a report.
func (s *Store) pruneBounceTokens(ctx context.Context, now time.Time) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		tenants, err := bounceTenants(ctx, tx)
		if err != nil {
			return err
		}
		var b pgx.Batch
		for _, tenant := range tenants {
			b.Queue("SELECT set_config('salescompel.tenant_id',$1,true)", tenant)
			b.Queue("DELETE FROM sc_flow.email_bounce_tokens WHERE tenant_id=$1 AND created_at<$2", tenant, now.Add(-bounceTokenKeep))
		}
		return tx.SendBatch(ctx, &b).Close()
	})
}

func bounceTenants(ctx context.Context, tx pgx.Tx) ([]string, error) {
	rows, err := tx.Query(ctx, "SELECT id FROM public.tenants")
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}
