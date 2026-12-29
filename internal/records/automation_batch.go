package records

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/formula"
	"salescompel/internal/metadata"
	"salescompel/internal/soql"
)

// FormulaQuerier returns the transaction's database handle for formula evaluation only.
// It bypasses records policy and SOQL accounting.
func (t *Tx) FormulaQuerier() formula.Querier { return t.db }

// Automation binds record operations to this transaction and returns a context sharing their governor limits.
func (t *Tx) Automation(ctx context.Context) (context.Context, *Automation) {
	ctx = UnitContext(ctx, t.db)
	return ctx, &Automation{db: t.db, principal: t.principal, unit: unit(ctx), segments: segmentsOf(ctx, t.db)}
}

// FlowTx returns the bound transaction for reading flow definitions only.
func (a *Automation) FlowTx() pgx.Tx {
	tx, _ := a.db.(pgx.Tx)
	return tx
}

// Retry runs a chunk with a transaction bound to each retry attempt.
func (t *Tx) Retry(ctx context.Context, n int, run func(context.Context, *Tx, map[int]error) error) (map[int]error, error) {
	tx := t.db
	if _, ok := tx.(interface{ rootTx() pgx.Tx }); !ok {
		ctx = UnitContext(ctx, tx)
		sink, _ := transactionOutcomes(tx)
		tx = &unitTx{Tx: tx, sink: sink, u: unit(ctx)}
	}
	return RetryChunk(ctx, tx, n, func(ctx context.Context, sp pgx.Tx, failed map[int]error) error {
		attempt := *t
		attempt.db = sp
		return run(ctx, &attempt, failed)
	})
}

// Reserve checks a prospective element without poisoning the unit on failure.
func (a *Automation) Reserve(queries, statements, rows int) error {
	u := a.unit
	if u.limit != nil {
		return u.limit
	}
	if n := u.queries + queries; n > max(maxQueries, u.queryLimit) {
		return &LimitError{fmt.Sprintf("Too many SOQL queries: %d", n)}
	}
	if n := u.dmlStatements + statements; n > maxDMLStatements {
		return &LimitError{fmt.Sprintf("Too many DML statements: %d", n)}
	}
	if n := u.dmlRows + rows; n > maxDMLRows {
		return &LimitError{fmt.Sprintf("Too many DML rows: %d", n)}
	}
	return nil
}

// QueryGroup runs the texts in order, charging one query for a nonempty group and counting all returned rows.
func (a *Automation) QueryGroup(ctx context.Context, mode SaveMode, texts []string) ([]soql.Result, error) {
	return a.queryGroup(ctx, mode, nil, texts)
}

// ReserveQueryGroupOnce checks the prospective charge without changing the unit.
func (a *Automation) ReserveQueryGroupOnce(key string) error {
	if a.unit.charged[chargeKey{depth: a.unit.depth, key: key}] {
		return a.Reserve(0, 0, 0)
	}
	return a.Reserve(1, 0, 0)
}

// QueryGroupOnce charges a nonempty group once per key and save depth in this chunk.
func (a *Automation) QueryGroupOnce(ctx context.Context, mode SaveMode, key string, texts []string) ([]soql.Result, error) {
	return a.queryGroup(ctx, mode, &chargeKey{depth: a.unit.depth, key: key}, texts)
}

func (a *Automation) queryGroup(ctx context.Context, mode SaveMode, key *chargeKey, texts []string) ([]soql.Result, error) {
	p, err := a.caller(mode)
	if err != nil {
		return nil, err
	}
	if len(texts) == 0 {
		return []soql.Result{}, nil
	}
	if a.unit.limit != nil {
		return nil, a.unit.limit
	}
	if key == nil || !a.unit.charged[*key] {
		if err = a.unit.countQuery(0); err != nil {
			return nil, err
		}
		if key != nil {
			if a.unit.charged == nil {
				a.unit.charged = make(map[chargeKey]bool)
			}
			a.unit.charged[*key] = true
		}
	}
	results := make([]soql.Result, len(texts))
	for i, text := range texts {
		results[i], err = a.query(ctx, p, text)
		if err != nil {
			return nil, err
		}
	}
	return results, nil
}

// Object describes the bound catalog for typed automation field values.
func (a *Automation) Object(name string) (metadata.Object, error) {
	return a.principal.Catalog.Object(name)
}

// WithBatchOwners attributes queued master saves to their originating input rows.
func WithBatchOwners(ctx context.Context, owners []int) context.Context {
	return context.WithValue(ctx, batchOwnersKey{}, owners)
}

type batchOwnersKey struct{}

// BatchRow supplies the fields for a save. An empty ID requests creation.
type BatchRow struct {
	ID   string
	Data map[string]any
}

// BatchResult holds the record ID and any row-specific error.
type BatchResult struct {
	ID  string
	Err error
}

// SaveBatch saves rows in order using one DML statement for a nonempty batch. Unit-fatal errors stop the batch.
func (a *Automation) SaveBatch(ctx context.Context, mode SaveMode, object string, rows []BatchRow) ([]BatchResult, error) {
	return a.batch(ctx, mode, nil, object, rows, false)
}

// DeleteBatch deletes IDs in order using one DML statement for a nonempty batch. Unit-fatal errors stop the batch.
func (a *Automation) DeleteBatch(ctx context.Context, mode SaveMode, object string, ids []string) ([]BatchResult, error) {
	return a.batch(ctx, mode, nil, object, deleteRows(ids), true)
}

// ReserveOnce checks a prospective element charged once per key and save depth, without changing the unit.
// Queries are charged under the query key, statements under the DML key; rows always count.
func (a *Automation) ReserveOnce(key string, queries, statements, rows int) error {
	if queries > 0 && a.unit.charged[chargeKey{depth: a.unit.depth, key: key}] {
		queries = 0
	}
	if statements > 0 && a.unit.charged[chargeKey{depth: a.unit.depth, key: dmlChargeKey(key)}] {
		statements = 0
	}
	return a.Reserve(queries, statements, rows)
}

// dmlChargeKey keeps DML charges apart from query charges of the same key.
func dmlChargeKey(key string) string { return "dml:" + key }

// SaveBatchOnce is SaveBatch charging the DML statement once per key and save depth in this chunk. Rows always count.
func (a *Automation) SaveBatchOnce(ctx context.Context, mode SaveMode, key, object string, rows []BatchRow) ([]BatchResult, error) {
	return a.batch(ctx, mode, &chargeKey{depth: a.unit.depth, key: dmlChargeKey(key)}, object, rows, false)
}

// DeleteBatchOnce is DeleteBatch charging the DML statement once per key and save depth in this chunk. Rows always count.
func (a *Automation) DeleteBatchOnce(ctx context.Context, mode SaveMode, key, object string, ids []string) ([]BatchResult, error) {
	return a.batch(ctx, mode, &chargeKey{depth: a.unit.depth, key: dmlChargeKey(key)}, object, deleteRows(ids), true)
}

func deleteRows(ids []string) []BatchRow {
	rows := make([]BatchRow, len(ids))
	for i, id := range ids {
		rows[i].ID = id
	}
	return rows
}

func (a *Automation) batch(ctx context.Context, mode SaveMode, key *chargeKey, object string, rows []BatchRow, deleting bool) ([]BatchResult, error) {
	p, err := a.caller(mode)
	if err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return []BatchResult{}, nil
	}
	statements := 1
	if key != nil && a.unit.charged[*key] {
		statements = 0
	}
	if err = a.unit.countDMLStatements(statements, len(rows)); err != nil {
		return nil, err
	}
	if statements == 1 && key != nil {
		if a.unit.charged == nil {
			a.unit.charged = make(map[chargeKey]bool)
		}
		a.unit.charged[*key] = true
	}
	tx, ok := a.db.(pgx.Tx)
	if !ok {
		return nil, fmt.Errorf("automation batch requires a record transaction")
	}
	ctx = context.WithValue(ctx, saveContextKey{}, a.unit)
	// Use the same master-queue rollback guard for a plain bound transaction.
	if _, ok := tx.(interface{ saveUnit() *saveContext }); !ok {
		sink, _ := transactionOutcomes(tx)
		tx = &unitTx{Tx: tx, sink: sink, u: a.unit}
	}
	results := make([]BatchResult, len(rows))
	owners, _ := ctx.Value(batchOwnersKey{}).([]int)
	prior := a.unit.row
	defer func() { a.unit.row = prior }()
	for i, row := range rows {
		if len(owners) == len(rows) {
			MarkRow(ctx, owners[i])
		}
		op := "update"
		if deleting {
			op = "delete"
		} else if row.ID == "" {
			op = "create"
		}
		results[i], err = a.batchRow(ctx, tx, p, mode, op, object, row)
		if err != nil {
			return nil, err
		}
	}
	return results, nil
}

func (a *Automation) batchRow(ctx context.Context, tx pgx.Tx, p Principal, mode SaveMode, op, object string, row BatchRow) (BatchResult, error) {
	sp, err := tx.Begin(ctx)
	if err != nil {
		return BatchResult{}, err
	}
	inner := *a
	inner.db = sp
	checks := a.unit.postCommitChecks
	id, err := inner.writeRow(ctx, p, mode, op, object, row.ID, row.Data)
	if err == nil {
		if op == "delete" {
			id = row.ID
		}
		return BatchResult{ID: id}, sp.Commit(ctx)
	}
	if rb := sp.Rollback(context.WithoutCancel(ctx)); rb != nil {
		return BatchResult{}, rb
	}
	a.unit.postCommitChecks = checks
	var api *APIError
	var limit *LimitError
	if ctx.Err() != nil {
		return BatchResult{}, ctx.Err()
	}
	if errors.As(err, &limit) || !errors.As(err, &api) || api.Status >= 500 {
		return BatchResult{}, err
	}
	return BatchResult{ID: row.ID, Err: err}, nil
}

// FlowDefinitions shares the compiled definition listing across saves and
// savepoints in this unit, while the transaction and catalog revision agree.
func (a *Automation) FlowDefinitions(load func(*metadata.Snapshot) (any, error)) (any, error) {
	tx := a.FlowTx()
	if root, ok := tx.(interface{ rootTx() pgx.Tx }); ok {
		tx = root.rootTx()
	}
	catalog := a.principal.Catalog
	c := &a.unit.flowDefinitions
	if c.tx == tx && c.tenant == catalog.Tenant && c.revision == catalog.Revision && c.list != nil {
		return c.list, nil
	}
	list, err := load(catalog)
	if err == nil {
		*c = flowDefinitionCache{tx, catalog.Tenant, catalog.Revision, list}
	}
	return list, err
}

type flowDefinitionCache struct {
	tx       pgx.Tx
	tenant   string
	revision int64
	list     any
}
