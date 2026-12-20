package interviews

import (
	"context"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/flow/run"
	"salescompel/internal/records"
)

// Lookup searches a lookup on the caller's running screen.
func Lookup(ctx context.Context, rtx *records.Tx, tx pgx.Tx, c Caller, id, field, q string) ([]run.LookupRecord, error) {
	s, err := open(ctx, rtx, tx, c, id, "running")
	if err != nil {
		return nil, err
	}
	return run.SearchLookup(ctx, rtx, s.graph, s.state, c.Now, field, q)
}
