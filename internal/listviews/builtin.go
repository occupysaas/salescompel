package listviews

import (
	"context"
	"github.com/jackc/pgx/v5"
	"salescompel/internal/layout"
	"salescompel/internal/listviewseed"
	"salescompel/internal/metadata"
	"salescompel/internal/search"
)

// EnsureBuiltins resolves the default layout without caller-specific FLS. Reads
// mask its columns for the actual caller. Existing administrator edits survive.
func EnsureBuiltins(ctx context.Context, db search.DB, tenant string, o metadata.Object) error {
	if !o.Searchable {
		return nil
	}
	s := metadata.Snapshot{Objects: []metadata.Object{o}}
	l, e := layout.Resolve(ctx, db, s, tenant, "", o.Name)
	if e != nil {
		return e
	}
	columns := layout.ListColumns(o, l.Body)
	if len(columns) == 0 {
		columns = []string{"Id"}
	}
	_, owner := Field(o, "OwnerId")
	return listviewseed.Ensure(ctx, db, tenant, o.ID, o.Name, o.PluralLabel, owner, columns)
}
func EnsureTenant(ctx context.Context, db pgx.Tx, tenant string) error {
	snap, e := metadata.Load(ctx, db, tenant)
	if e != nil {
		return e
	}
	for _, o := range snap.Objects {
		if e = EnsureBuiltins(ctx, db, tenant, o); e != nil {
			return e
		}
	}
	return nil
}
