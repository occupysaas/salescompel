package flow

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// ErrWaiting refuses to delete or replace a process version whose scheduled
// actions haven't run: they run under the version that queued them (S8, S10).
//
// The check holds against a save only under the exclusive catalog lock of
// metadata.OwnerTx. Every record transaction holds that lock shared, so one
// that has queued an action is committed and seen, and a later one no longer
// finds the version.
var ErrWaiting = errors.New("the version has scheduled actions that haven't run")

// WaitingVersions counts the pending and running scheduled actions of a
// process by version number, leaving out versions without any.
func WaitingVersions(ctx context.Context, tx pgx.Tx, apiName string) (map[int]int, error) {
	rows, err := tx.Query(ctx, `SELECT v.version_number,count(*) FROM sc_catalog.flow_definitions d
 JOIN sc_catalog.flow_versions v ON (v.tenant_id,v.definition_id)=(d.tenant_id,d.id)
 JOIN sc_flow.scheduled_items i ON (i.tenant_id,i.version_id)=(v.tenant_id,v.id)
 WHERE d.tenant_id=`+tenant+` AND lower(d.api_name COLLATE "C")=lower($1 COLLATE "C")
 AND i.kind='process' AND i.state IN ('pending','running') GROUP BY 1`, apiName)
	if err != nil {
		return nil, err
	}
	counts := map[int]int{}
	var n, count int
	_, err = pgx.ForEachRow(rows, []any{&n, &count}, func() error { counts[n] = count; return nil })
	return counts, err
}

// Waiting counts the pending and running scheduled actions of version n, or
// of every version when n is 0.
func Waiting(ctx context.Context, tx pgx.Tx, apiName string, n int) (int, error) {
	counts, err := WaitingVersions(ctx, tx, apiName)
	if err != nil || n != 0 {
		return counts[n], err
	}
	total := 0
	for _, count := range counts {
		total += count
	}
	return total, nil
}

func refuseWaiting(ctx context.Context, tx pgx.Tx, apiName string, n int) error {
	count, err := Waiting(ctx, tx, apiName, n)
	if err == nil && count > 0 {
		err = ErrWaiting
	}
	return err
}

// dropFailedItems deletes the failed scheduled actions of version n, or of
// every version when n is 0. Nothing runs them again, so they go with it.
func dropFailedItems(ctx context.Context, tx pgx.Tx, definitionID string, n int) error {
	_, err := tx.Exec(ctx, `DELETE FROM sc_flow.scheduled_items i USING sc_catalog.flow_versions v
 WHERE v.tenant_id=`+tenant+` AND v.definition_id=$1 AND ($2=0 OR v.version_number=$2)
 AND (i.tenant_id,i.version_id)=(v.tenant_id,v.id) AND i.kind='process' AND i.state='failed'`, definitionID, n)
	return err
}
