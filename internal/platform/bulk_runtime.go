package platform

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/bulk"
	"salescompel/internal/bulk/bulkstore"
	"salescompel/internal/files"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"salescompel/internal/records"
	soqleng "salescompel/internal/soql"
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
	svc := &bulk.Service{Pool: s.pool, Files: bulkstore.Postgres{}, Records: bulkRecords{store: &base},
		SweepBlobs: func(ctx context.Context, tenant string) (int, error) { return files.Sweep(ctx, s.pool, tenant) }}
	v, _ := bulkServices.LoadOrStore(s.pool, svc)
	return v.(*bulk.Service)
}

// bulkRecords is the record service as the bulk code uses it: the same
// access resolution, record operations and hooks as REST.
type bulkRecords struct{ store *Store }

var _ bulk.Records = bulkRecords{}

// within is Store.within for a job's creator. A creator whose access cannot
// be resolved because the user was deactivated is bulk.ErrInactiveCreator.
func (r bulkRecords) within(ctx context.Context, p Principal, fn func(*Store, Principal) error) error {
	return inactiveCreator(r.store.within(ctx, p, fn))
}

// inactiveCreator maps resolveAccess's inactive-user answer to the bulk one.
func inactiveCreator(e error) error {
	if errors.Is(e, errInactiveUser) {
		return bulk.ErrInactiveCreator
	}
	return e
}

// Within runs fn in one request transaction acting as p. bind wraps a
// transaction (a savepoint, per row) in the record service.
func (r bulkRecords) Within(ctx context.Context, p Principal, fn func(pgx.Tx, func(pgx.Tx) bulk.RecordOps) error) error {
	return r.within(ctx, p, func(s *Store, p Principal) error {
		execution, e := policy.ForAPI(p, "65.0")
		if e != nil {
			return e
		}
		catalog := *p.Catalog
		return fn(s.tx, func(tx pgx.Tx) bulk.RecordOps {
			return bulkOps{tx: records.Bind(tx, execution, catalog), catalog: catalog}
		})
	})
}

// snapshotTx is the query job read: one snapshot, no writes.
var snapshotTx = pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}

// Snapshot runs fn in one REPEATABLE READ READ ONLY request transaction
// acting as p. The isolation is set as the transaction begins, before the
// tenant setting and the access reads. The catalog lock is let go once the
// query is bound and its cursor declared, so a long export does not hold up
// metadata changes; the snapshot keeps its rows consistent (I3).
func (r bulkRecords) Snapshot(ctx context.Context, p Principal, fn func(bulk.RecordOps) error) error {
	return inactiveCreator(r.store.withinSnapshot(ctx, p, snapshotTx, func(s *Store, p Principal, release func() error) error {
		execution, e := policy.ForAPI(p, "65.0")
		if e != nil {
			return e
		}
		catalog := *p.Catalog
		return fn(bulkOps{tx: records.Bind(s.tx, execution, catalog), catalog: catalog, release: release})
	}))
}

// Describe returns the object as p sees it, or an error wrapping
// bulk.ErrUnknownObject when it does not exist or p may not read it.
func (r bulkRecords) Describe(ctx context.Context, p Principal, object string) (Object, error) {
	var out Object
	e := r.within(ctx, p, func(_ *Store, p Principal) error {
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

// bulkOps is one job row's view of the record service.
type bulkOps struct {
	tx      *records.Tx
	catalog metadata.Snapshot
	release func() error // the catalog lock of a Snapshot, nil otherwise
}

func (o bulkOps) Create(ctx context.Context, object string, data map[string]any) (string, error) {
	return o.tx.Create(ctx, object, data)
}

func (o bulkOps) Update(ctx context.Context, object, id string, data map[string]any) error {
	return o.tx.Update(ctx, object, id, data)
}

func (o bulkOps) Delete(ctx context.Context, object, id string) error {
	return o.tx.Delete(ctx, object, id)
}

func (o bulkOps) UpsertBy(ctx context.Context, object, field, value string, data map[string]any) (string, bool, error) {
	return o.tx.UpsertBy(ctx, object, field, value, data, nil)
}

// HardDelete deletes the record and purges it from the recycle bin in the
// same transaction (Plan 30's purge path). An object without a bin is gone
// after the delete already.
func (o bulkOps) HardDelete(ctx context.Context, object, id string) error {
	if e := o.tx.Delete(ctx, object, id); e != nil {
		return e
	}
	if def, e := o.catalog.Object(object); e != nil || !metadata.Recyclable(def) {
		return nil
	}
	res, e := o.tx.EmptyRecycleBin(ctx, []string{id})
	if e != nil {
		return e
	}
	if len(res) == 1 && res[0].Err != nil {
		return res[0].Err
	}
	return nil
}

// QueryEach streams soql through the REST engine (as the job's creator, with
// REST's field access and sharing) as export cells.
func (o bulkOps) QueryEach(ctx context.Context, soql string, all bool, batch int, fn func([]string, [][]string) error) error {
	return o.tx.QueryEachDeclared(ctx, soql, all, batch, o.release, func(cols []soqleng.BoundColumn, rows []map[string]any) error {
		cells := make([][]string, len(rows))
		for i, r := range rows {
			cells[i] = bulk.QueryCells(cols, r)
		}
		return fn(bulk.QueryHeader(cols), cells)
	})
}

func (o bulkOps) EndChunk(ctx context.Context) error { return o.tx.EndChunk(ctx) }
