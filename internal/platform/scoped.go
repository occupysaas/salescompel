package platform

import (
	"context"
	"time"

	"salescompel/internal/records"
	soqleng "salescompel/internal/soql"
)

func (s *Store) Create(ctx context.Context, p Principal, object string, data map[string]any) (string, error) {
	var id string
	e := s.within(ctx, p, func(s *Store, p Principal) error {
		var e error
		id, e = s.recordTx(p).Create(ctx, object, data)
		return e
	})
	return id, e
}
func (s *Store) Update(ctx context.Context, p Principal, object, id string, data map[string]any) error {
	return s.within(ctx, p, func(s *Store, p Principal) error { return s.recordTx(p).Update(ctx, object, id, data) })
}
func (s *Store) Delete(ctx context.Context, p Principal, object, id string) error {
	return s.within(ctx, p, func(s *Store, p Principal) error { return s.recordTx(p).Delete(ctx, object, id) })
}
func (s *Store) Read(ctx context.Context, p Principal, object, id string, fields ...string) (map[string]any, error) {
	var out map[string]any
	e := s.within(ctx, p, func(s *Store, p Principal) error {
		if e := refuseRetrieve(p, object); e != nil {
			return e
		}
		var e error
		out, e = s.recordTx(p).Read(ctx, object, id, fields...)
		return e
	})
	return out, e
}

// betweenStampAndRead is a test seam: it runs after the stamps are read and
// before the body is.
var betweenStampAndRead func()

// ReadStamped is Read plus the row's stamps. The stamps are read BEFORE the
// body (READ COMMITTED): a write landing between the two gives an old tag
// with a newer body, which only costs the client a later 200, never a 304
// on stale data. The stamps are dropped if Read fails. ok is false for an
// object without audit columns.
func (s *Store) ReadStamped(ctx context.Context, p Principal, object, id string, fields ...string) (map[string]any, records.Stamps, bool, error) {
	var out map[string]any
	var st records.Stamps
	var ok bool
	e := s.within(ctx, p, func(s *Store, p Principal) error {
		if e := refuseRetrieve(p, object); e != nil {
			return e
		}
		var e error
		tx := s.recordTx(p)
		if st, ok, e = tx.Stamps(ctx, object, id); e != nil {
			return e
		}
		if betweenStampAndRead != nil {
			betweenStampAndRead()
		}
		if out, e = tx.Read(ctx, object, id, fields...); e != nil {
			st, ok = records.Stamps{}, false
		}
		return e
	})
	return out, st, ok, e
}

// UpdateIf is Update under a precondition checked after the row lock.
func (s *Store) UpdateIf(ctx context.Context, p Principal, object, id string, data map[string]any, check records.Precondition) error {
	return s.within(ctx, p, func(s *Store, p Principal) error { return s.recordTx(p).UpdateIf(ctx, object, id, data, check) })
}

// CatalogEpoch is the tenant catalog's creation time, the Last-Modified of
// describe answers (G30-14).
func (s *Store) CatalogEpoch(ctx context.Context, p Principal) (time.Time, error) {
	var t time.Time
	e := s.within(ctx, p, func(s *Store, p Principal) error {
		return s.tx.QueryRow(ctx, "SELECT created_at FROM sc_catalog.settings WHERE tenant_id=$1", p.Tenant).Scan(&t)
	})
	return t, e
}

// Query executes SOQL text through the engine and returns the REST result shape.
func (s *Store) Query(ctx context.Context, p Principal, text string, batch int) (soqleng.Result, error) {
	return s.queryOpt(ctx, p, text, batch, false)
}

// queryOpt is Query, reading live and recycle-bin rows when all is set.
func (s *Store) queryOpt(ctx context.Context, p Principal, text string, batch int, all bool) (soqleng.Result, error) {
	var out soqleng.Result
	e := s.within(ctx, p, func(s *Store, p Principal) error {
		var e error
		out, e = s.recordTx(p).Query(ctx, text, soqleng.Options{BatchSize: batch, IncludeDeleted: all})
		return e
	})
	return out, e
}

// QueryColumns executes SOQL text and returns REST column metadata alongside
// the result. Single engine path for columns=true requests.
func (s *Store) QueryColumns(ctx context.Context, p Principal, text string, batch int) (soqleng.Result, []map[string]any, error) {
	return s.queryColumnsOpt(ctx, p, text, batch, false)
}

func (s *Store) queryColumnsOpt(ctx context.Context, p Principal, text string, batch int, all bool) (soqleng.Result, []map[string]any, error) {
	var out soqleng.Result
	var md []map[string]any
	e := s.within(ctx, p, func(s *Store, p Principal) error {
		var e error
		out, md, e = s.recordTx(p).QueryColumns(ctx, text, soqleng.Options{BatchSize: batch, IncludeDeleted: all})
		return e
	})
	return out, md, e
}

// QueryMore serves one page of a stored query locator.
func (s *Store) QueryMore(ctx context.Context, p Principal, locatorPath string, batch int) (soqleng.Result, error) {
	var out soqleng.Result
	e := s.within(ctx, p, func(s *Store, p Principal) error {
		var e error
		out, e = s.recordTx(p).QueryMore(ctx, locatorPath, batch)
		return e
	})
	return out, e
}
func (s *Store) Upsert(ctx context.Context, p Principal, key string, data map[string]any) (string, bool, error) {
	return s.UpsertIf(ctx, p, key, data, nil)
}

// UpsertIf is Upsert with a precondition on an existing record only.
func (s *Store) UpsertIf(ctx context.Context, p Principal, key string, data map[string]any, check records.Precondition) (string, bool, error) {
	return s.UpsertBy(ctx, p, "Account", "Compat_Key__c", key, data, check)
}

// UpsertBy creates or updates the record of object whose field (Id, or an
// External ID or unique field) equals value. Several matches return
// *records.MultipleMatchError.
func (s *Store) UpsertBy(ctx context.Context, p Principal, object, field, value string, data map[string]any, check records.Precondition) (string, bool, error) {
	if err := records.UpsertBodyError(field, data); err != nil {
		return "", false, err
	}
	var id string
	var created bool
	e := s.within(ctx, p, func(s *Store, p Principal) error {
		var e error
		id, created, e = s.recordTx(p).UpsertBy(ctx, object, field, value, data, check)
		return e
	})
	return id, created, e
}
func (s *Store) Composite(ctx context.Context, p Principal, r CompositeRequest) (CompositeResponse, error) {
	var out CompositeResponse
	e := s.within(ctx, p, func(s *Store, p Principal) error { var e error; out, e = s.scopedComposite(ctx, p, r); return e })
	return out, e
}
