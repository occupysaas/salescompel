package search

import (
	"context"
	"fmt"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Cursor operations use the same caller transaction as the SOQL record load.
// Each FETCH is fully consumed/closed before the connection is used again.
type rankDB interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

var cursorSequence atomic.Uint64

type rankCursor struct {
	ctx              context.Context
	db               rankDB
	name, sql        string
	args             []any
	declared, closed bool
}

func newRankCursor(ctx context.Context, db rankDB, sql string, args []any) *rankCursor {
	name := fmt.Sprintf("sc_search_%d", cursorSequence.Add(1))
	return &rankCursor{ctx: ctx, db: db, name: pgx.Identifier{name}.Sanitize(), sql: sql, args: args}
}
func (c *rankCursor) fetch() ([]rankedMatch, error) {
	if c.closed || c.args == nil {
		return nil, nil
	}
	if !c.declared {
		// The query is executed once with a cursor snapshot; later FETCHes neither
		// aggregate again nor observe reordered ranks from concurrent commits.
		if _, e := c.db.Exec(c.ctx, "DECLARE "+c.name+" NO SCROLL CURSOR FOR "+c.sql, c.args...); e != nil {
			return nil, storageError()
		}
		c.declared = true
	}
	rows, e := c.db.Query(c.ctx, fmt.Sprintf("FETCH %d FROM %s", rankBatchSize, c.name))
	if e != nil {
		return nil, storageError()
	}
	return collectMatches(rows, true)
}
func (c *rankCursor) close() error {
	if c.closed {
		return nil
	}
	c.closed = true
	if !c.declared {
		return nil
	}
	// Attempt cleanup even after cancellation. Aborted transactions discard all
	// cursors at rollback; do not grant privileges or open a second transaction.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(c.ctx), time.Second)
	defer cancel()
	if _, e := c.db.Exec(ctx, "CLOSE "+c.name); e != nil {
		return storageError()
	}
	return nil
}
