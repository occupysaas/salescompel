package records

import (
	"context"
	"salescompel/internal/search"
)

func syncSearch(ctx context.Context, db database, p Principal, object, id string) error {
	o, e := p.Catalog.Object(object)
	if e != nil {
		return e
	}
	return search.SyncRecord(ctx, db, p.Tenant, o, id)
}
func removeSearch(ctx context.Context, db database, p Principal, ids []string) error {
	return dbError(search.Remove(ctx, db, p.Tenant, ids))
}
