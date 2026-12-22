package records

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// ErrProcessSourceChanged aborts a scheduled process batch so the worker can
// replay it in a new transaction with fresh source records.
var ErrProcessSourceChanged = errors.New("scheduled process source changed concurrently")

type processSourceKey struct{}

type processSources struct {
	object string
	stamps map[string]string
}

// WithProcessSources remembers the audit stamps from the batch's unlocked
// reads. All nested record saves inherit the same snapshot.
func WithProcessSources(ctx context.Context, object string, rows []map[string]any) context.Context {
	sources := processSources{object: object, stamps: make(map[string]string, len(rows))}
	for _, row := range rows {
		id, _ := row["Id"].(string)
		stamp, _ := row["SystemModstamp"].(string)
		if id != "" && stamp != "" {
			sources.stamps[id] = stamp
		}
	}
	return context.WithValue(ctx, processSourceKey{}, sources)
}

// checkProcessSource runs at the save's row-lock step, after the parent
// locks. Every server-side write stamps the row with the transaction time,
// including writes in savepoints. A rolled-back write restores the old stamp.
func checkProcessSource(ctx context.Context, db database, p Principal, object, id string, lock bool) error {
	sources, _ := ctx.Value(processSourceKey{}).(processSources)
	if sources.object != object {
		return nil
	}
	stamp, ok := sources.stamps[id]
	if !ok {
		return nil
	}
	o, err := p.Catalog.Object(object)
	if err != nil {
		return err
	}
	sql := "SELECT system_modstamp=$3::timestamptz OR system_modstamp=now() FROM " + o.TableSQL() + " WHERE tenant_id=$1 AND id=$2"
	if lock {
		sql += " FOR NO KEY UPDATE"
	}
	var same bool
	err = db.QueryRow(ctx, sql, p.Tenant, id, stamp).Scan(&same)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !same {
		return ErrProcessSourceChanged
	}
	return dbError(err)
}
