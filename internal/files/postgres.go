package files

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type postgres struct{ pool *pgxpool.Pool }

// NewPostgres returns a Store over sc_files.blobs and sc_files.blob_chunks.
func NewPostgres(pool *pgxpool.Pool) Store { return &postgres{pool: pool} }

// tenantTx runs fn in a short transaction scoped to tenant for row security.
func tenantTx(ctx context.Context, pool *pgxpool.Pool, tenant string, fn func(pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
		if _, e := tx.Exec(ctx, "select set_config('salescompel.tenant_id',$1,true)", tenant); e != nil {
			return e
		}
		return fn(tx)
	})
}

func (p *postgres) Put(ctx context.Context, tx pgx.Tx, tenant string, r io.Reader, want string) (string, int64, error) {
	want = strings.ToLower(want)
	// The hash is unknown until the end, but chunks need a blob row, so the
	// chunks go under a random staging key and move to the real one after.
	var rb [32]byte
	if _, e := rand.Read(rb[:]); e != nil {
		return "", 0, e
	}
	staging := hex.EncodeToString(rb[:])
	if _, e := tx.Exec(ctx, "INSERT INTO sc_files.blobs(tenant_id,sha256,size) VALUES($1,$2,0)", tenant, staging); e != nil {
		return "", 0, e
	}
	drop := func() error {
		_, e := tx.Exec(ctx, "DELETE FROM sc_files.blobs WHERE tenant_id=$1 AND sha256=$2", tenant, staging)
		return e
	}
	h := sha256.New()
	src := io.TeeReader(r, h)
	var size int64
	buf := make([]byte, ChunkBytes)
	for n := 0; ; n++ {
		k, e := io.ReadFull(src, buf)
		if k > 0 {
			if _, e2 := tx.Exec(ctx, "INSERT INTO sc_files.blob_chunks(tenant_id,sha256,n,data) VALUES($1,$2,$3,$4)", tenant, staging, n, buf[:k]); e2 != nil {
				return "", 0, e2
			}
			size += int64(k)
		}
		if e == io.EOF || e == io.ErrUnexpectedEOF {
			break
		}
		if e != nil {
			_ = drop()
			return "", 0, e
		}
	}
	sha := hex.EncodeToString(h.Sum(nil))
	if want != "" && want != sha {
		if e := drop(); e != nil {
			return "", 0, e
		}
		return "", 0, ErrHashMismatch
	}
	// Pin the blob until the caller commits: a new row is invisible to Sweep,
	// an existing one is locked so Sweep skips it. If Sweep removed it before
	// the lock, insert it again and move the chunks.
	for {
		tag, e := tx.Exec(ctx, "INSERT INTO sc_files.blobs(tenant_id,sha256,size) VALUES($1,$2,$3) ON CONFLICT DO NOTHING", tenant, sha, size)
		if e != nil {
			return "", 0, e
		}
		if tag.RowsAffected() == 1 {
			if _, e = tx.Exec(ctx, "UPDATE sc_files.blob_chunks SET sha256=$3 WHERE tenant_id=$1 AND sha256=$2", tenant, staging, sha); e != nil {
				return "", 0, e
			}
			break
		}
		var one int
		e = tx.QueryRow(ctx, "SELECT 1 FROM sc_files.blobs WHERE tenant_id=$1 AND sha256=$2 FOR KEY SHARE", tenant, sha).Scan(&one)
		if e == nil {
			break
		}
		if !errors.Is(e, pgx.ErrNoRows) {
			return "", 0, e
		}
	}
	// Chunks of an already stored blob go with the staging row.
	return sha, size, drop()
}

func (p *postgres) Exists(ctx context.Context, tx pgx.Tx, tenant, sha string) (bool, error) {
	var ok bool
	e := tx.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM sc_files.blobs WHERE tenant_id=$1 AND sha256=$2)", tenant, sha).Scan(&ok)
	return ok, e
}

func (p *postgres) Open(ctx context.Context, tenant, sha string) (io.ReadCloser, int64, error) {
	var size int64
	e := tenantTx(ctx, p.pool, tenant, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, "SELECT size FROM sc_files.blobs WHERE tenant_id=$1 AND sha256=$2", tenant, sha).Scan(&size)
	})
	if errors.Is(e, pgx.ErrNoRows) {
		return nil, 0, ErrNotFound
	}
	if e != nil {
		return nil, 0, e
	}
	return &reader{p: p, ctx: ctx, tenant: tenant, sha: sha, size: size}, size, nil
}

// reader fetches one chunk per short transaction, so a slow reader holds no
// pooled connection.
type reader struct {
	p      *postgres
	ctx    context.Context
	tenant string
	sha    string
	size   int64
	next   int
	got    int64
	buf    []byte
	err    error
}

func (r *reader) Read(p []byte) (int, error) {
	for len(r.buf) == 0 {
		if r.err != nil {
			return 0, r.err
		}
		if r.got >= r.size {
			r.err = io.EOF
			continue
		}
		var data []byte
		e := tenantTx(r.ctx, r.p.pool, r.tenant, func(tx pgx.Tx) error {
			return tx.QueryRow(r.ctx, "SELECT data FROM sc_files.blob_chunks WHERE tenant_id=$1 AND sha256=$2 AND n=$3", r.tenant, r.sha, r.next).Scan(&data)
		})
		if errors.Is(e, pgx.ErrNoRows) {
			e = ErrNotFound // swept while it was read
		}
		if e != nil {
			r.err = e
			continue
		}
		r.next++
		r.got += int64(len(data))
		r.buf = data
	}
	n := copy(p, r.buf)
	r.buf = r.buf[n:]
	return n, nil
}

func (r *reader) Close() error {
	r.err = io.ErrClosedPipe
	r.buf = nil
	return nil
}
