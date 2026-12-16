package records

import (
	"context"
	"fmt"
)

// SaveMode identifies whether a save runs as the user or the system.
type SaveMode int

const (
	ModeUser SaveMode = iota
	ModeSystem
)

const (
	maxQueries       = 100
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

type saveContext struct {
	// Registration checks for work scheduled to run after commit.
	postCommitChecks []func() error
	row              int
	masters          map[masterKey]queuedMaster
	queries          int
	queryRows        int
	dmlStatements    int
	dmlRows          int
	depth            int
	entries          map[string]int
}

// BeginUnit starts an independent save unit, including when ctx already carries one.
func BeginUnit(ctx context.Context) context.Context {
	return context.WithValue(ctx, saveContextKey{}, &saveContext{entries: make(map[string]int)})
}

func unit(ctx context.Context) *saveContext {
	u, _ := ctx.Value(saveContextKey{}).(*saveContext)
	return u
}

func (u *saveContext) countQuery(rows int) error {
	u.queries++
	u.queryRows += rows
	if u.queries > maxQueries {
		return &LimitError{Message: fmt.Sprintf("Too many SOQL queries: %d", u.queries)}
	}
	if u.queryRows > maxQueryRows {
		return &LimitError{Message: fmt.Sprintf("Too many query rows: %d", u.queryRows)}
	}
	return nil
}

func (u *saveContext) countDML(rows int) error {
	u.dmlStatements++
	u.dmlRows += rows
	if u.dmlStatements > maxDMLStatements {
		return &LimitError{Message: fmt.Sprintf("Too many DML statements: %d", u.dmlStatements)}
	}
	if u.dmlRows > maxDMLRows {
		return &LimitError{Message: fmt.Sprintf("Too many DML rows: %d", u.dmlRows)}
	}
	return nil
}

func (u *saveContext) enter() (leave func(), err error) {
	if u.depth >= maxSaveDepth {
		return nil, &LimitError{Message: "maximum trigger depth exceeded"}
	}
	u.depth++
	return func() { u.depth-- }, nil
}

func (u *saveContext) entered(id string) int {
	u.entries[id]++
	return u.entries[id]
}

func (u *saveContext) resetChunk() {
	u.row = 0
	u.masters = nil
	u.queries = 0
	u.queryRows = 0
	u.dmlStatements = 0
	u.dmlRows = 0
}
