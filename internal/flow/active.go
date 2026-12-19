package flow

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// Active returns the currently running version of the named tenant flow.
func Active(ctx context.Context, tx pgx.Tx, apiName string) (Version, bool, error) {
	v, err := scanVersion(tx.QueryRow(ctx, `SELECT `+versionColumns+` FROM sc_catalog.flow_versions
 WHERE tenant_id=`+tenant+` AND (definition_id,version_number) = (SELECT id,active_version FROM sc_catalog.flow_definitions
 WHERE tenant_id=`+tenant+` AND lower(api_name COLLATE "C")=lower($1 COLLATE "C"))`, apiName))
	if errors.Is(err, pgx.ErrNoRows) {
		return Version{}, false, nil
	}
	return v, err == nil, err
}

// ListActive lists tenant flows with an invocable active version.
func ListActive(ctx context.Context, tx pgx.Tx) ([]Definition, error) {
	rows, err := tx.Query(ctx, `SELECT d.id,d.api_name,coalesce(active.label,''),coalesce(active.description,''),d.active_version,
 (SELECT max(v.version_number) FROM sc_catalog.flow_versions v WHERE v.tenant_id=d.tenant_id AND v.definition_id=d.id),
 active.process_type,coalesce(active.trigger_type,''),d.definition_file,d.created_at
 FROM sc_catalog.flow_definitions d
 JOIN sc_catalog.flow_versions active ON active.tenant_id=d.tenant_id AND active.definition_id=d.id AND active.version_number=d.active_version
 WHERE d.tenant_id=`+tenant+` AND active.process_type='AutoLaunchedFlow' AND coalesce(active.trigger_type,'')=''
 ORDER BY lower(d.api_name COLLATE "C") COLLATE "C",d.api_name COLLATE "C"`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Definition, error) { return scanDefinition(row) })
}

// Latest returns the highest numbered version, including inactive versions.
func Latest(ctx context.Context, tx pgx.Tx, apiName string) (Version, bool, error) {
	v, err := scanVersion(tx.QueryRow(ctx, `SELECT `+versionColumns+` FROM sc_catalog.flow_versions
 WHERE tenant_id=`+tenant+` AND definition_id=(SELECT id FROM sc_catalog.flow_definitions
 WHERE tenant_id=`+tenant+` AND lower(api_name COLLATE "C")=lower($1 COLLATE "C")) ORDER BY version_number DESC LIMIT 1`, apiName))
	if errors.Is(err, pgx.ErrNoRows) {
		return Version{}, false, nil
	}
	return v, err == nil, err
}

// ListActiveScreens returns the tenant's active screen flow versions by label.
func ListActiveScreens(ctx context.Context, tx pgx.Tx) ([]Version, error) {
	rows, err := tx.Query(ctx, `SELECT `+versionColumns+` FROM sc_catalog.flow_versions
 WHERE tenant_id=`+tenant+` AND process_type='Flow' AND (definition_id,version_number) IN
 (SELECT id,active_version FROM sc_catalog.flow_definitions WHERE tenant_id=`+tenant+`)
 ORDER BY lower(label COLLATE "C") COLLATE "C", label COLLATE "C", id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Version, error) { return scanVersion(row) })
}
