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
func searchDescendants(ctx context.Context, db database, p Principal, object, id string) ([]string, error) {
	o, e := p.Catalog.Object(object)
	if e != nil {
		return nil, e
	}
	ids, e := search.Descendants(ctx, db, p.Tenant, *p.Catalog, o, id)
	return ids, dbError(e)
}
func removeSearch(ctx context.Context, db database, p Principal, ids []string) error {
	return dbError(search.Remove(ctx, db, p.Tenant, ids))
}
