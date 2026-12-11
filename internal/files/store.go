// Package files is a content-addressed blob store in Postgres for
// Attachment and ContentVersion bodies. A body is kept once per tenant,
// keyed by its SHA-256, in 1 MiB chunks.
package files

import (
	"context"
	"errors"
	"io"

	"github.com/jackc/pgx/v5"
)

// ChunkBytes is the size of one stored chunk.
const ChunkBytes = 1 << 20

// ErrHashMismatch means the bytes read do not match the hash the caller
// expected.
var ErrHashMismatch = errors.New("files: content does not match its hash")

// ErrNotFound means the tenant has no blob with that hash.
var ErrNotFound = errors.New("files: blob not found")

// Store keeps blobs.
type Store interface {
	// Put streams r into the caller's transaction tx (which must already
	// carry the tenant setting) and returns the content's hash and size. A
	// non-empty wantSHA256 must match, else ErrHashMismatch and nothing is
	// stored. Content already stored is not stored again.
	Put(ctx context.Context, tx pgx.Tx, tenant string, r io.Reader, wantSHA256 string) (sha string, size int64, err error)
	// Open reads a blob, one short transaction per chunk. It returns
	// ErrNotFound when the tenant has no such blob.
	Open(ctx context.Context, tenant, sha string) (io.ReadCloser, int64, error)
	Exists(ctx context.Context, tx pgx.Tx, tenant, sha string) (bool, error)
}
