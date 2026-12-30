package flow

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// ErrSavedRuns refuses to delete or replace a version that saved screen flow
// runs still use: a run goes on with the version it started with (D72-07a).
// The check holds against a start or a step for the reason ErrWaiting gives.
var ErrSavedRuns = errors.New("the version has screen flow runs that haven't finished")

// SavedRunVersions counts the running and paused screen flow runs of a flow by
// version number, leaving out versions without any.
func SavedRunVersions(ctx context.Context, tx pgx.Tx, apiName string) (map[int]int, error) {
	rows, err := tx.Query(ctx, `SELECT v.version_number,count(*) FROM sc_catalog.flow_definitions d
 JOIN sc_catalog.flow_versions v ON (v.tenant_id,v.definition_id)=(d.tenant_id,d.id)
 JOIN sc_flow.interviews i ON (i.tenant_id,i.definition_id,i.version_id)=(v.tenant_id,v.definition_id,v.id)
 WHERE d.tenant_id=`+tenant+` AND lower(d.api_name COLLATE "C")=lower($1 COLLATE "C")
 AND i.status IN ('running','paused') GROUP BY 1`, apiName)
	if err != nil {
		return nil, err
	}
	counts := map[int]int{}
	var n, count int
	_, err = pgx.ForEachRow(rows, []any{&n, &count}, func() error { counts[n] = count; return nil })
	return counts, err
}

// refuseUsed refuses to change version n, or every version when n is 0, while
// scheduled actions (ErrWaiting) or saved runs (ErrSavedRuns) need it.
func refuseUsed(ctx context.Context, tx pgx.Tx, apiName string, n int) error {
	if err := refuseWaiting(ctx, tx, apiName, n); err != nil {
		return err
	}
	counts, err := SavedRunVersions(ctx, tx, apiName)
	if err != nil {
		return err
	}
	if counts[n] > 0 || n == 0 && len(counts) > 0 {
		return ErrSavedRuns
	}
	return nil
}
