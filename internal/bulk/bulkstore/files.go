// Package bulkstore holds Bulk API files: uploads and query result pages.
// Code reaches them only through Files, so another store (S3-compatible
// storage, G32-01) can replace the Postgres one without touching callers.
package bulkstore

import (
	"context"
	"io"

	"github.com/jackc/pgx/v5"
)

// ChunkBytes is the size callers cut files into, so no stored value grows large.
const ChunkBytes = 1 << 20

// Key names one file of a job, for example "upload" or "query-page-1".
type Key struct{ Tenant, Job, Name string }

// Files stores a job's files as numbered chunks. Every call runs in the
// caller's tenant transaction tx.
type Files interface {
	// Put stores chunk seq of k. Chunks are read back in seq order.
	Put(ctx context.Context, tx pgx.Tx, k Key, seq int, data []byte) error
	// Open streams k's chunks in seq order, one chunk at a time, and only
	// while tx is open. A missing file reads as empty. Read errors surface
	// from the reader.
	Open(ctx context.Context, tx pgx.Tx, k Key) io.Reader
	// Chunk returns k's first chunk numbered from or above, and the file's
	// highest chunk number; io.EOF when there is none. Callers that read a
	// file one short transaction per chunk use it.
	Chunk(ctx context.Context, tx pgx.Tx, k Key, from int) (seq, last int, data []byte, err error)
	// Rename gives file from the name of to (same tenant and job). to must
	// not exist.
	Rename(ctx context.Context, tx pgx.Tx, from Key, to string) error
	// Delete removes file k.
	Delete(ctx context.Context, tx pgx.Tx, k Key) error
	// Size is the total length of k's chunks, 0 for a missing file.
	Size(ctx context.Context, tx pgx.Tx, k Key) (int64, error)
	// NextSeq is one past k's highest chunk number, 0 for a missing file.
	NextSeq(ctx context.Context, tx pgx.Tx, k Key) (int, error)
	// DeleteJob removes every file of one job.
	DeleteJob(ctx context.Context, tx pgx.Tx, tenant, job string) error
}
