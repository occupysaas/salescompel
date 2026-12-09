package platform

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"salescompel/internal/bulk"
	"salescompel/internal/bulk/bulkstore"
	"salescompel/internal/records"
)

// bulkServices holds one bulk.Service per record pool, so every Store copy
// (the request clones made by within) shares it.
var bulkServices sync.Map // *pgxpool.Pool -> *bulk.Service

// Bulk returns the Bulk API job service, built once per record pool with
// Postgres file storage and the platform record service behind Records.
func (s *Store) Bulk() *bulk.Service {
	if v, ok := bulkServices.Load(s.pool); ok {
		return v.(*bulk.Service)
	}
	base := *s
	base.tx = nil
	svc := &bulk.Service{Pool: s.pool, Files: bulkstore.Postgres{}, Records: bulkRecords{store: &base}}
	v, _ := bulkServices.LoadOrStore(s.pool, svc)
	return v.(*bulk.Service)
}

// bulkRecords is the part of the record service the bulk code uses (R1). Task
// 6 extends it with the write and query methods.
type bulkRecords struct{ store *Store }

var _ bulk.Records = bulkRecords{}

// Describe returns the object as p sees it, or an error wrapping
// bulk.ErrUnknownObject when it does not exist or p may not read it.
func (r bulkRecords) Describe(ctx context.Context, p Principal, object string) (Object, error) {
	var out Object
	e := r.store.within(ctx, p, func(_ *Store, p Principal) error {
		def, e := p.Catalog.Object(object)
		if e != nil || !records.Readable(p, def.Name) {
			return fmt.Errorf("%w: %s", bulk.ErrUnknownObject, object)
		}
		out, e = records.Describe(p, def.Name)
		return e
	})
	var api *APIError
	if errors.As(e, &api) && api.Code == "INVALID_TYPE" {
		return Object{}, fmt.Errorf("%w: %s", bulk.ErrUnknownObject, object)
	}
	return out, e
}
