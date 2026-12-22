package records

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/contract"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"salescompel/internal/recentviews"
	"salescompel/internal/soql"
)

type Service struct{ Pool *pgxpool.Pool }
type Tx struct {
	db        pgx.Tx
	principal Principal
	catalog   metadata.Snapshot
	execution policy.ExecutionContext
	touches   *touchSet // load mode: deferred derived work (load_derived.go)
	stamps    *stampSet // load mode: rows restamped besides the one written (load_stamps.go)
}

func (s Service) Within(ctx context.Context, execution policy.ExecutionContext, fn func(*Tx) error) error {
	if unit(ctx) == nil {
		ctx = BeginUnit(ctx)
	}
	return WithTenantTx(ctx, s.Pool, execution, func(db pgx.Tx) error {
		catalog, e := metadata.Load(ctx, db, execution.Principal.Tenant)
		if e != nil {
			return e
		}
		tx := Bind(db, execution, catalog)
		if err := fn(tx); err != nil {
			return err
		}
		return tx.EndUnit(ctx)
	})
}
func Bind(db pgx.Tx, e policy.ExecutionContext, c metadata.Snapshot) *Tx {
	p := e.Principal
	p.Catalog = &c
	return &Tx{db: db, principal: p, catalog: c, execution: e}
}
func (t *Tx) Create(ctx context.Context, object string, data map[string]any) (string, error) {
	return create(t.loadContext(ctx), t.db, t.principal, object, data)
}
func (t *Tx) Update(ctx context.Context, object, id string, data map[string]any) error {
	return update(t.loadContext(ctx), t.db, t.principal, object, id, data)
}
func (t *Tx) Delete(ctx context.Context, object, id string) error {
	return deleteRecord(t.loadContext(ctx), t.db, t.principal, object, id)
}

// Query executes SOQL text through the engine.
func (t *Tx) Query(ctx context.Context, text string, opt soql.Options) (soql.Result, error) {
	q, err := soql.Parse(text)
	if err != nil {
		return soql.Result{}, err
	}
	return t.QueryAST(ctx, q, opt)
}

// QueryAST executes a parsed SOQL AST through the engine.
func (t *Tx) QueryAST(ctx context.Context, q *soql.Query, opt soql.Options) (soql.Result, error) {
	res, err := soql.RunAST(ctx, t.db, t.execution, t.catalog, q, opt)
	return t.recordViews(ctx, res, err)
}

// QueryColumns executes SOQL text and returns REST column metadata alongside
// the result. Used by the columns=true HTTP path.
func (t *Tx) QueryColumns(ctx context.Context, text string, opt soql.Options) (soql.Result, []map[string]any, error) {
	q, err := soql.Parse(text)
	if err != nil {
		return soql.Result{}, nil, err
	}
	now := opt.Now
	if now == nil {
		now = time.Now
	}
	bound, err := soql.Bind(q, t.catalog, t.execution.Principal, now)
	if err != nil {
		return soql.Result{}, nil, err
	}
	md := soql.ColumnMetadata(bound)
	if opt.User == "" {
		opt.User = t.execution.Principal.User
	}
	res, err := soql.RunBound(ctx, t.db, bound, opt)
	res, err = t.recordViews(ctx, res, err)
	return res, md, err
}

// QueryEach binds text as the transaction's principal and streams its rows
// to fn in batches of up to batch rows, in the query's order, with no locator
// and no locator cap (Bulk query jobs). fn is called once first with the
// bound columns and no rows, so an empty result still has its columns. all
// reads recycle-bin rows too (queryAll). Streamed rows are not recorded as
// viewed.
func (t *Tx) QueryEach(ctx context.Context, text string, all bool, batch int, fn func(cols []soql.BoundColumn, rows []map[string]any) error) error {
	return t.QueryEachDeclared(ctx, text, all, batch, nil, fn)
}

// QueryEachDeclared is QueryEach that calls declared (when set) once the
// query is bound and its cursor declared.
func (t *Tx) QueryEachDeclared(ctx context.Context, text string, all bool, batch int, declared func() error, fn func(cols []soql.BoundColumn, rows []map[string]any) error) error {
	q, err := soql.Parse(text)
	if err != nil {
		return err
	}
	bound, err := soql.Bind(q, t.catalog, t.execution.Principal, time.Now)
	if err != nil {
		return err
	}
	if err = fn(bound.Columns, nil); err != nil {
		return err
	}
	_, err = soql.RunBound(ctx, t.db, bound, soql.Options{IncludeDeleted: all, EachBatch: batch, Declared: declared,
		Each: func(rows []map[string]any) error { return fn(bound.Columns, rows) }})
	return err
}

// QueryMore serves one page of a stored query locator.
func (t *Tx) QueryMore(ctx context.Context, locatorPath string, batch int) (soql.Result, error) {
	locator, offset, err := soql.ParseLocatorPath(locatorPath)
	if err != nil {
		return soql.Result{}, badLocator(err, locatorPath)
	}
	res, err := soql.NextPage(ctx, t.db, t.execution, t.catalog, locator, offset, batch)
	return t.recordViews(ctx, res, badLocator(err, locatorPath))
}

// badLocator names the rejected locator path in the message, as Salesforce
// does: "bad id <locator>". Other errors pass through. D30-15
func badLocator(err error, path string) error {
	var api *contract.APIError
	if errors.As(err, &api) && api.Code == "INVALID_QUERY_LOCATOR" {
		return contract.Invalid("INVALID_QUERY_LOCATOR", "bad id "+path)
	}
	return err
}
func DBError(err error) error { return dbError(err) }
func CanonicalFields(p Principal, object string, data map[string]any) (map[string]any, error) {
	return canonicalFields(p, object, data)
}

func (t *Tx) recordViews(ctx context.Context, res soql.Result, err error) (soql.Result, error) {
	if err != nil {
		return soql.Result{}, err
	}
	if err = recentviews.RecordViews(ctx, t.db, t.principal.Tenant, t.principal.User, res.ViewedObjectID, res.ViewedIDs); err != nil {
		return soql.Result{}, dbError(err)
	}
	return res, nil
}
