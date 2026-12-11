package records

import (
	"context"

	"salescompel/internal/metadata"
	"salescompel/internal/recentviews"
)

// touched records that the running user created or changed a record, which
// counts as viewing it (D58-03): LastViewedDate moves and the record joins
// the user's recent items. A data load records nothing: its rows are the
// source's, not the loading user's work.
func touched(ctx context.Context, db database, p Principal, o metadata.Object, id string) error {
	if p.Load || p.User == "" || !metadata.HasViewDates(o) {
		return nil
	}
	if full, err := normalizeID(p, o.Name, id); err == nil {
		id = full
	}
	return dbError(recentviews.RecordViews(ctx, db, p.Tenant, p.User, o.ID, []string{id}))
}
