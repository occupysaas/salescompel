package records

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
)

// UndeleteUnit restores the IDs of one recycle-bin request, including
// draining master saves before a successful per-ID result is returned.
func (t *Tx) UndeleteUnit(ctx context.Context, ids []string) ([]BinResult, error) {
	out := make([]BinResult, len(ids))
	failed, err := RetryChunk(ctx, t.db, len(ids), func(ctx context.Context, sp pgx.Tx, skip map[int]error) error {
		inner := *t
		inner.db = sp
		for i, id := range ids {
			if skip[i] != nil {
				continue
			}
			MarkRow(ctx, i)
			result, err := inner.Undelete(ctx, []string{id})
			if err != nil {
				return err
			}
			out[i] = result[0]
		}
		return inner.EndUnit(ctx)
	})
	if err != nil {
		return nil, err
	}
	for i, reason := range failed {
		var api *APIError
		var limit *LimitError
		if errors.As(reason, &limit) {
			api = limit.APIError()
		} else if !errors.As(reason, &api) {
			return nil, reason
		}
		out[i] = BinResult{ID: ids[i], Err: api}
	}
	return out, nil
}
