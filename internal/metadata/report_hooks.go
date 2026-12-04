package metadata

import (
	"context"
	"github.com/jackc/pgx/v5"
)

// ReportRepairField and ReportRepairObject are wired by platform at startup.
// Registration avoids metadata importing reports, which uses the catalog.
var ReportRepairField func(context.Context, pgx.Tx, string, Object, string) error
var ReportRepairObject func(context.Context, pgx.Tx, string, Object) error

func repairReportsField(ctx context.Context, tx pgx.Tx, tenant string, o Object, field string) error {
	if ReportRepairField != nil {
		return ReportRepairField(ctx, tx, tenant, o, field)
	}
	return nil
}
func repairReportsObject(ctx context.Context, tx pgx.Tx, tenant string, o Object) error {
	if ReportRepairObject != nil {
		return ReportRepairObject(ctx, tx, tenant, o)
	}
	return nil
}
