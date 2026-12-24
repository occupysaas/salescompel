package bulk

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/bulk/bulkstore"
	"salescompel/internal/policy"
)

// errFileGone stops a read whose file was removed part way (the job was
// deleted meanwhile).
var errFileGone = errors.New("bulk: the file was removed while it was read")

// readFile streams file k one short tenant transaction per chunk, so a slow
// reader (a download, or a worker between chunks) holds no pooled
// connection. It is for files that no longer change: an upload once it is
// stored, a query page once its job has finished.
func (s *Service) readFile(ctx context.Context, k bulkstore.Key) io.Reader {
	return &shortReader{s: s, ctx: ctx, k: k, last: -1}
}

type shortReader struct {
	s    *Service
	ctx  context.Context
	k    bulkstore.Key
	next int
	last int // highest chunk number when first read, -1 before
	buf  []byte
	err  error
}

func (r *shortReader) Read(p []byte) (int, error) {
	for len(r.buf) == 0 {
		if r.err != nil {
			return 0, r.err
		}
		var seq, last int
		var data []byte
		e := r.s.tenantTx(r.ctx, r.k.Tenant, func(tx pgx.Tx) (e error) {
			seq, last, data, e = r.s.Files.Chunk(r.ctx, tx, r.k, r.next)
			return e
		})
		switch {
		case e == io.EOF && r.last >= r.next:
			r.err = errFileGone
		case e != nil:
			r.err = e
		default:
			if r.last < 0 {
				r.last = last
			}
			r.next, r.buf = seq+1, data
		}
	}
	n := copy(p, r.buf)
	r.buf = r.buf[n:]
	return n, nil
}

// stagingKey names one upload attempt's chunks until it is complete.
func stagingKey(tenant, job string) (bulkstore.Key, error) {
	var b [6]byte
	if _, e := rand.Read(b[:]); e != nil {
		return bulkstore.Key{}, e
	}
	return bulkstore.Key{Tenant: tenant, Job: job, Name: "upload-staging-" + hex.EncodeToString(b[:])}, nil
}

// Upload stores an ingest job's one upload (D32-02). The body is read in
// bulkstore.ChunkBytes chunks, each written in its own short transaction
// under a staging name, so a slow client holds no pooled connection while
// it sends. A final short transaction checks the job is still Open with no
// upload and renames the staging file to the upload. A failed or oversized
// upload keeps nothing. An empty body is an upload too (D32-19).
func (s *Service) Upload(ctx context.Context, p policy.Principal, id string, body io.Reader) error {
	return s.upload(ctx, p, id, body, true)
}

// upload is Upload; v2 false lets the 1.0 facade upload to its batch rows.
func (s *Service) upload(ctx context.Context, p policy.Principal, id string, body io.Reader, v2 bool) error {
	var j Job
	check := func(tx pgx.Tx, lock bool) (e error) {
		if v2 {
			j, e = s.load(ctx, tx, p, KindIngest, id, lock)
		} else {
			j, e = s.loadAny(ctx, tx, p, KindIngest, id, lock)
		}
		if e != nil {
			return e
		}
		if j.State != StateOpen {
			return errUploadNotOpen(j.State)
		}
		if j.Uploaded {
			return errSecondUpload(j.ID)
		}
		return nil
	}
	if e := s.tenantTx(ctx, p.Tenant, func(tx pgx.Tx) error { return check(tx, false) }); e != nil {
		return e
	}
	k, e := stagingKey(j.Tenant, j.ID)
	if e != nil {
		return e
	}
	if e = s.stage(ctx, k, body); e == nil {
		e = s.tenantTx(ctx, p.Tenant, func(tx pgx.Tx) error {
			if e := check(tx, true); e != nil {
				return e
			}
			if e := s.Files.Rename(ctx, tx, k, uploadKey(j.Tenant, j.ID).Name); e != nil {
				return e
			}
			_, e := tx.Exec(ctx, "UPDATE sc_bulk.jobs SET system_modstamp=$3 WHERE tenant_id=$1 AND id=$2", j.Tenant, j.ID, s.now())
			return e
		})
	}
	if e != nil {
		// The request may be gone; the cleanup still runs.
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 30*time.Second)
		defer cancel()
		_ = s.tenantTx(cleanup, j.Tenant, func(tx pgx.Tx) error { return s.Files.Delete(cleanup, tx, k) })
	}
	return e
}

// AbortCreate ends an ingest job whose multipart create failed: an Open job
// becomes Aborted and its upload is deleted in the same transaction, so a
// refused request keeps no bytes. A job that has left Open another way (it
// was closed and may be running, or has finished) is left as it is, so a
// worker never loses the upload it reads; one that is already Aborted only
// loses its upload.
func (s *Service) AbortCreate(ctx context.Context, p policy.Principal, id string) error {
	return s.tenantTx(ctx, p.Tenant, func(tx pgx.Tx) error {
		j, e := s.load(ctx, tx, p, KindIngest, id, true)
		if e != nil {
			return e
		}
		switch j.State {
		case StateOpen:
			if e = transition(ctx, tx, &j, StateAborted, s.now()); e != nil {
				return e
			}
		case StateAborted:
		default:
			return nil
		}
		return s.Files.Delete(ctx, tx, uploadKey(j.Tenant, j.ID))
	})
}

// stage writes body to k a chunk per transaction, up to the upload limit.
func (s *Service) stage(ctx context.Context, k bulkstore.Key, body io.Reader) error {
	limit := s.uploadLimit()
	buf := make([]byte, bulkstore.ChunkBytes)
	var total int64
	src := &eofTracker{r: body}
	for seq := 0; ; seq++ {
		n, e := readChunk(src, buf)
		if e == io.ErrUnexpectedEOF {
			return errUploadCutShort()
		}
		if e != nil && e != io.EOF {
			return e
		}
		if total += int64(n); total > limit {
			return errUploadTooLarge(limit)
		}
		if n > 0 || seq == 0 {
			if pe := s.tenantTx(ctx, k.Tenant, func(tx pgx.Tx) error { return s.Files.Put(ctx, tx, k, seq, buf[:n]) }); pe != nil {
				return pe
			}
		}
		if e != nil {
			return nil
		}
	}
}

// readChunk fills buf from src. It returns io.EOF when src ended cleanly
// (n may be short or zero) and any other error, including a body cut short
// with io.ErrUnexpectedEOF, as a failure.
func readChunk(src *eofTracker, buf []byte) (int, error) {
	n, e := io.ReadFull(src, buf)
	if e == io.ErrUnexpectedEOF && src.eof {
		e = io.EOF
	}
	return n, e
}

// eofTracker records whether the wrapped reader ended with a clean io.EOF,
// which io.ReadFull hides behind io.ErrUnexpectedEOF for a short last chunk.
type eofTracker struct {
	r   io.Reader
	eof bool
}

func (t *eofTracker) Read(p []byte) (int, error) {
	n, e := t.r.Read(p)
	if e == io.EOF {
		t.eof = true
	}
	return n, e
}
