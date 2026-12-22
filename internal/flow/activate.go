package flow

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
)

// Activate makes version n the running one, but only when the support check
// passes at this moment. When it does not, nothing changes and the report
// says why. This and Deactivate are the only writers of active_version. A
// missing flow is ErrNoSuchFlow, a missing version ErrNoSuchVersion. A deploy
// names the flows it is writing, which subflows may call unchecked. It checks
// the launches of its processes with CheckActiveLaunches after its last write.
func Activate(ctx context.Context, tx pgx.Tx, apiName string, n int, deploying ...string) (Report, error) {
	d, found, err := definition(ctx, tx, apiName, " FOR UPDATE")
	if err != nil {
		return Report{}, err
	}
	if !found {
		return Report{}, ErrNoSuchFlow
	}
	var content []byte
	err = tx.QueryRow(ctx, `SELECT content FROM sc_catalog.flow_versions WHERE tenant_id=`+tenant+`
 AND definition_id=$1 AND version_number=$2`, d.ID, n).Scan(&content)
	if errors.Is(err, pgx.ErrNoRows) {
		return Report{}, ErrNoSuchVersion
	}
	if err != nil {
		return Report{}, err
	}
	// Refuse what the runtime can't run before loading the catalog: the
	// catalog only adds reasons, and a tenant may have none yet.
	if _, report := Compile(nil, content); !report.Supported {
		return report, nil
	}
	var tenantID string
	if err := tx.QueryRow(ctx, "SELECT "+tenant).Scan(&tenantID); err != nil {
		return Report{}, err
	}
	snap, err := metadata.Load(ctx, tx, tenantID)
	if err != nil {
		return Report{}, err
	}
	g, report := Compile(&snap, content)
	if !report.Supported {
		return report, nil
	}
	if !g.IsProcess() || len(deploying) == 0 {
		names := make(map[string]bool, len(deploying))
		for _, name := range deploying {
			names[strings.ToLower(name)] = true
		}
		reasons, err := checkStoredTargets(ctx, tx, &snap, g, apiName, names)
		if err != nil || len(reasons) > 0 {
			return Report{Reasons: reasons}, err
		}
	}
	_, err = tx.Exec(ctx, `UPDATE sc_catalog.flow_definitions SET active_version=$2 WHERE tenant_id=`+tenant+` AND id=$1`, d.ID, n)
	return report, err
}

// Deactivate stops the flow: no version runs afterwards.
func Deactivate(ctx context.Context, tx pgx.Tx, apiName string) error {
	tag, err := tx.Exec(ctx, `UPDATE sc_catalog.flow_definitions SET active_version=NULL
 WHERE tenant_id=`+tenant+` AND lower(api_name COLLATE "C")=lower($1 COLLATE "C")`, apiName)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNoSuchFlow
	}
	return nil
}
