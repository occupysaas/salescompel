package records

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// errNoSegment is what the segment handle answers while no segment is open:
// during a callout, or after the driver has ended.
var errNoSegment = errors.New("records: no transaction segment is open")

// errSegmentOwned refuses a commit or a rollback of the segment handle: the
// driver alone ends a segment.
var errSegmentOwned = errors.New("records: the segment driver owns this transaction")

// segmentTx is the handle the flow's work holds across segments (D105-07).
// Every call goes to the open segment's transaction, the savepoint around the
// flow's work, so a records.Tx or an Automation bound to the handle before a
// callout reads and writes in the next segment after it. Between segments
// every call fails with errNoSegment and nothing touches a connection.
type segmentTx struct {
	cur *unitTx
	// The same in every segment of a run, also between segments.
	u       *saveContext
	sink    *Outcomes
	emailer FlowEmailer
}

func (h *segmentTx) open() (*unitTx, error) {
	if h.cur == nil {
		return nil, errNoSegment
	}
	return h.cur, nil
}

func (h *segmentTx) Begin(ctx context.Context) (pgx.Tx, error) {
	cur, err := h.open()
	if err != nil {
		return nil, err
	}
	return cur.Begin(ctx)
}

func (h *segmentTx) Commit(context.Context) error   { return errSegmentOwned }
func (h *segmentTx) Rollback(context.Context) error { return errSegmentOwned }

func (h *segmentTx) CopyFrom(ctx context.Context, table pgx.Identifier, columns []string, src pgx.CopyFromSource) (int64, error) {
	cur, err := h.open()
	if err != nil {
		return 0, err
	}
	return cur.CopyFrom(ctx, table, columns, src)
}

func (h *segmentTx) SendBatch(ctx context.Context, b *pgx.Batch) pgx.BatchResults {
	cur, err := h.open()
	if err != nil {
		return failedBatch{err}
	}
	return cur.SendBatch(ctx, b)
}

func (h *segmentTx) LargeObjects() pgx.LargeObjects {
	if h.cur == nil {
		return pgx.LargeObjects{}
	}
	return h.cur.LargeObjects()
}

func (h *segmentTx) Prepare(ctx context.Context, name, sql string) (*pgconn.StatementDescription, error) {
	cur, err := h.open()
	if err != nil {
		return nil, err
	}
	return cur.Prepare(ctx, name, sql)
}

func (h *segmentTx) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	cur, err := h.open()
	if err != nil {
		return pgconn.CommandTag{}, err
	}
	return cur.Exec(ctx, sql, args...)
}

func (h *segmentTx) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	cur, err := h.open()
	if err != nil {
		return nil, err
	}
	return cur.Query(ctx, sql, args...)
}

func (h *segmentTx) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	cur, err := h.open()
	if err != nil {
		return failedRow{err}
	}
	return cur.QueryRow(ctx, sql, args...)
}

func (h *segmentTx) Conn() *pgx.Conn {
	if h.cur == nil {
		return nil
	}
	return h.cur.Conn()
}

// The unit, the outcomes sink and the emailer stay the same in every segment;
// the root is the open segment's transaction, so caches keyed by it (flow and
// workflow definitions) are read again after a callout.
func (h *segmentTx) saveUnit() *saveContext { return h.u }

func (h *segmentTx) rootTx() pgx.Tx {
	if h.cur == nil {
		return nil
	}
	return h.cur.rootTx()
}

func (h *segmentTx) boundOutcomes() (*Outcomes, *saveContext) { return h.sink, h.u }
func (h *segmentTx) boundEmailer() FlowEmailer                { return h.emailer }

type failedRow struct{ err error }

func (r failedRow) Scan(...any) error { return r.err }

type failedBatch struct{ err error }

func (b failedBatch) Exec() (pgconn.CommandTag, error) { return pgconn.CommandTag{}, b.err }
func (b failedBatch) Query() (pgx.Rows, error)         { return nil, b.err }
func (b failedBatch) QueryRow() pgx.Row                { return failedRow(b) }
func (b failedBatch) Close() error                     { return b.err }
