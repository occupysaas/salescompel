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
	// A person is searchable through the Account alone. Check the saved
	// row so restores follow the same rule as mirrored writes.
	if o.Name == "Contact" && p.Catalog.PersonAccounts {
		var person bool
		if err := db.QueryRow(ctx, "SELECT is_person_account FROM public.contacts WHERE tenant_id=$1 AND id=$2", p.Tenant, id).Scan(&person); err != nil {
			return err
		}
		if person {
			return search.Remove(ctx, db, p.Tenant, []string{id})
		}
	}
	return search.SyncRecord(ctx, db, p.Tenant, o, id)
}
func removeSearch(ctx context.Context, db database, p Principal, ids []string) error {
	return dbError(search.Remove(ctx, db, p.Tenant, ids))
}
