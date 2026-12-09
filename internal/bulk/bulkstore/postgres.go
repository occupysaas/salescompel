package bulkstore

import (
	"context"
	"errors"
	"io"

	"github.com/jackc/pgx/v5"
)

// Postgres keeps files in sc_bulk.files, under the table's tenant row
// security. Tenant appears in every predicate as well, so a caller naming
// another tenant's key reads nothing even if row security were off.
type Postgres struct{}

var _ Files = Postgres{}

func (Postgres) Put(ctx context.Context, tx pgx.Tx, k Key, seq int, data []byte) error {
	if data == nil {
		data = []byte{}
	}
	_, e := tx.Exec(ctx, "INSERT INTO sc_bulk.files(tenant_id,job_id,name,seq,data) VALUES($1,$2,$3,$4,$5)", k.Tenant, k.Job, k.Name, seq, data)
	return e
}

func (Postgres) Open(ctx context.Context, tx pgx.Tx, k Key) io.Reader {
	return &chunkReader{ctx: ctx, tx: tx, k: k, next: 0}
}

func (Postgres) Size(ctx context.Context, tx pgx.Tx, k Key) (int64, error) {
	var n int64
	e := tx.QueryRow(ctx, "SELECT coalesce(sum(length(data)),0) FROM sc_bulk.files WHERE tenant_id=$1 AND job_id=$2 AND name=$3", k.Tenant, k.Job, k.Name).Scan(&n)
	return n, e
}

func (Postgres) NextSeq(ctx context.Context, tx pgx.Tx, k Key) (int, error) {
	var n int
	e := tx.QueryRow(ctx, "SELECT coalesce(max(seq)+1,0) FROM sc_bulk.files WHERE tenant_id=$1 AND job_id=$2 AND name=$3", k.Tenant, k.Job, k.Name).Scan(&n)
	return n, e
}

func (Postgres) DeleteJob(ctx context.Context, tx pgx.Tx, tenant, job string) error {
	_, e := tx.Exec(ctx, "DELETE FROM sc_bulk.files WHERE tenant_id=$1 AND job_id=$2", tenant, job)
	return e
}

// chunkReader fetches the next chunk at or after seq next when the current
// one is used up, so at most one chunk is in memory.
type chunkReader struct {
	ctx  context.Context
	tx   pgx.Tx
	k    Key
	next int
	buf  []byte
	err  error
}

func (r *chunkReader) Read(p []byte) (int, error) {
	for len(r.buf) == 0 {
		if r.err != nil {
			return 0, r.err
		}
		var seq int
		var data []byte
		e := r.tx.QueryRow(r.ctx, "SELECT seq,data FROM sc_bulk.files WHERE tenant_id=$1 AND job_id=$2 AND name=$3 AND seq>=$4 ORDER BY seq LIMIT 1",
			r.k.Tenant, r.k.Job, r.k.Name, r.next).Scan(&seq, &data)
		switch {
		case errors.Is(e, pgx.ErrNoRows):
			r.err = io.EOF
		case e != nil:
			r.err = e
		default:
			r.next, r.buf = seq+1, data
		}
	}
	n := copy(p, r.buf)
	r.buf = r.buf[n:]
	return n, nil
}
