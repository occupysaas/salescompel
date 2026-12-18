package records

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"maps"
)

// failRemaining marks every row of a chunk not yet in failed with the first
// failure of chunk, once retries are exhausted.
func failRemaining(failed map[int]error, rows int, chunk *ChunkError) {
	for i := range rows {
		if _, ok := failed[i]; !ok {
			failed[i] = chunk.Failures[0].Err
		}
	}
}

// RetryChunk rolls back all writes of a rejected attempt before replaying
// its surviving rows. The callback drains the master queue before returning.
func RetryChunk(ctx context.Context, tx pgx.Tx, rows int, run func(context.Context, pgx.Tx, map[int]error) error) (map[int]error, error) {
	ctx = UnitContext(ctx, tx)
	u := unit(ctx)
	u.charged = nil
	entryRow := u.row
	defer func() { u.row = entryRow }()
	o, _ := transactionOutcomes(tx)
	mark := 0
	if o != nil {
		mark = len(o.failures)
		defer o.reparent(mark, entryRow)
	}
	initial := *u
	initial.masters = maps.Clone(u.masters)
	initial.entries = maps.Clone(u.entries)
	failed := map[int]error{}
	for attempt := 1; ; attempt++ {
		sp, err := tx.Begin(ctx)
		if err != nil {
			return nil, err
		}
		reservationMark := 0
		if o != nil {
			reservationMark = len(o.reservations)
		}
		err = run(ctx, sp, failed)
		if err == nil {
			return failed, sp.Commit(ctx)
		}
		if rb := sp.Rollback(ctx); rb != nil {
			return nil, rb
		}
		if o != nil {
			for _, r := range o.reservations[reservationMark:] {
				GiveEmailCredit(tx, r.At, r.Count)
			}
			o.reservations = o.reservations[:reservationMark]
		}
		// Compiled metadata belongs to the transaction, not the rolled-back rows.
		initial.flowDefinitions = u.flowDefinitions
		*u = initial
		u.masters = maps.Clone(initial.masters)
		u.entries = maps.Clone(initial.entries)
		var limit *LimitError
		if errors.As(err, &limit) {
			for i := range rows {
				failed[i] = limit
			}
			return failed, nil
		}
		var chunk *ChunkError
		if !errors.As(err, &chunk) {
			return nil, err
		}
		previous := len(failed)
		for _, f := range chunk.Failures {
			for _, i := range f.Rows {
				if _, ok := failed[i]; !ok {
					failed[i] = f.Err
				}
			}
		}
		if len(failed) == rows {
			return failed, nil
		}
		if attempt == 3 || len(failed) == previous {
			if len(chunk.Failures) == 0 {
				return nil, err
			}
			// Retries are exhausted: every remaining row fails with the
			// first master failure of the last attempt.
			failRemaining(failed, rows, chunk)
			return failed, nil
		}
		if o != nil {
			o.beforeReplay(mark, failed)
		}
	}
}
