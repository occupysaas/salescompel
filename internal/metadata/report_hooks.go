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
func repairReportsObject(ctx context.Context, tx pgx.Tx, tenant string, name string) error {
	if ReportRepairObject == nil {
		return nil
	}
	snap, e := Load(ctx, tx, tenant)
	if e != nil {
		return e
	}
	o, e := snap.Object(name)
	if e != nil {
		return e
	}
	return ReportRepairObject(ctx, tx, tenant, o)
}
