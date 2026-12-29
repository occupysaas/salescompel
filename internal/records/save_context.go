package records

import (
	"context"
	"fmt"
	"time"
)

// SaveMode identifies whether a save runs as the user or the system.
type SaveMode int

const (
	ModeUser SaveMode = iota
	ModeSystem
	ModeSystemWithSharing
)

const (
	maxQueries       = 100
	maxBulkQueries   = 200 // Bulk API takes the asynchronous limit (S2)
	maxQueryRows     = 50000
	maxDMLStatements = 150
	maxDMLRows       = 10000
	maxSaveDepth     = 16
)

// LimitError reports a governor limit exceeded during a save unit.
type LimitError struct{ Message string }

func (e *LimitError) Error() string { return e.Message }

// APIError returns the wire error for a governor limit failure.
func (e *LimitError) APIError() *APIError {
	return &APIError{Status: 400, Code: "LIMIT_EXCEEDED", Message: e.Message}
}

type saveContextKey struct{}

type chargeKey struct {
	depth int
	key   string
}

type recordHistory struct {
	entries   map[string]int
	processes map[processRecord]*processRuns
}

type saveContext struct {
	recordHistory
	workflowDefinitions workflowDefinitionCache
	flowDefinitions     flowDefinitionCache
	charged             map[chargeKey]bool
	// Registration checks for work scheduled to run after commit.
	postCommitChecks []func() error
	sharedLimits     bool
	queryLimit       int
	row              int
	// Rows of the master being saved; masters it queues inherit them.
	savingRows    []int
	masters       map[masterKey]queuedMaster
	limit         *LimitError
	queries       int
	queryRows     int
	dmlStatements int
	dmlRows       int
	depth         int
	// deleting holds the records whose before-delete automation is running.
	deleting map[string]bool
	now      time.Time // see instant
	// written is set by every write of the unit (see written.go). Only a
	// rollback to a savepoint taken before the write clears it again.
	written bool
}

// BeginUnit starts an independent save unit, including when ctx already carries one.
func BeginUnit(ctx context.Context) context.Context {
	return context.WithValue(ctx, saveContextKey{}, &saveContext{recordHistory: recordHistory{entries: make(map[string]int)}})
}

// BeginCompositeUnit shares governor counters across subrequest chunks.
func BeginCompositeUnit(ctx context.Context) context.Context {
	ctx = BeginUnit(ctx)
	unit(ctx).sharedLimits = true
	return ctx
}

// BeginBulkUnit starts a unit for a Bulk API chunk, which may issue 200
// automation queries.
func BeginBulkUnit(ctx context.Context) context.Context {
	ctx = BeginUnit(ctx)
	unit(ctx).queryLimit = maxBulkQueries
	return ctx
}

func unit(ctx context.Context) *saveContext {
	u, _ := ctx.Value(saveContextKey{}).(*saveContext)
	return u
}

func (u *saveContext) countQuery(rows int) error {
	if u.limit != nil {
		return u.limit
	}
	u.queries++
	if limit := u.queryLimit; u.queries > maxQueries && (limit == 0 || u.queries > limit) {
		return u.failLimit(fmt.Sprintf("Too many SOQL queries: %d", u.queries))
	}
	return u.countQueryRows(rows)
}

func (u *saveContext) countQueryRows(rows int) error {
	u.queryRows += rows
	if u.queryRows > maxQueryRows {
		return u.failLimit(fmt.Sprintf("Too many query rows: %d", u.queryRows))
	}
	return nil
}

func (u *saveContext) countDML(rows int) error { return u.countDMLStatements(1, rows) }

func (u *saveContext) countDMLStatements(statements, rows int) error {
	if u.limit != nil {
		return u.limit
	}
	u.dmlStatements += statements
	u.dmlRows += rows
	if u.dmlStatements > maxDMLStatements {
		return u.failLimit(fmt.Sprintf("Too many DML statements: %d", u.dmlStatements))
	}
	if u.dmlRows > maxDMLRows {
		return u.failLimit(fmt.Sprintf("Too many DML rows: %d", u.dmlRows))
	}
	return nil
}

func (u *saveContext) enter() (leave func(), err error) {
	if u.depth >= maxSaveDepth {
		return nil, u.failLimit("maximum trigger depth exceeded")
	}
	u.depth++
	return func() { u.depth-- }, nil
}

func (u *saveContext) entered(id string) int {
	u.entries[id]++
	return u.entries[id]
}

func (u *saveContext) failLimit(msg string) error {
	if u.limit == nil {
		u.limit = &LimitError{Message: msg}
	}
	return u.limit
}

// instant is the time the chunk's saves judge rules at: the request's, or
// outside a request the first one asked for, so that a save and the master
// saves it causes agree.
func (u *saveContext) instant(ctx context.Context) time.Time {
	if u.now.IsZero() {
		u.now = requestTime(ctx)
	}
	return u.now
}

// resetChunk never clears written: the chunk's writes are not committed yet.
func (u *saveContext) resetChunk() {
	u.now = time.Time{}
	u.forgetAssignees() // the next subrequest may change a user
	clear(u.charged)
	u.row = 0
	u.savingRows = nil
	u.masters = nil
	if u.sharedLimits {
		return
	}
	clear(u.entries)
	u.processes = nil
	u.limit = nil
	u.queries = 0
	u.queryRows = 0
	u.dmlStatements = 0
	u.dmlRows = 0
}
