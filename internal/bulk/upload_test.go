package bulk

import (
	"context"
	"errors"
	"io"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/bulk/bulkstore"
)

// stalledBody sends one chunk, then waits for go before it ends.
type stalledBody struct {
	sent    bool
	sending chan struct{}
	resume  chan struct{}
}

func (b *stalledBody) Read(p []byte) (int, error) {
	if !b.sent {
		b.sent = true
		close(b.sending)
		return copy(p, strings.Repeat("a", len(p))), nil
	}
	<-b.resume
	return 0, io.EOF
}

// I4: an upload holds no pooled connection while its client is slow. Two
// stalled uploads on a two-connection pool leave room for other requests.
func TestUploadHoldsNoConnectionWhileStalled(t *testing.T) {
	f := setup(t)
	cfg, e := pgxpool.ParseConfig(os.Getenv("TEST_RECORDS_URL"))
	if e != nil {
		t.Fatal(e)
	}
	cfg.MaxConns = 2
	pool, e := pgxpool.NewWithConfig(f.ctx, cfg)
	if e != nil {
		t.Fatal(e)
	}
	defer pool.Close()
	svc := *f.svc
	svc.Pool = pool
	resume := make(chan struct{})
	release := sync.OnceFunc(func() { close(resume) })
	defer release() // a failing check still lets the uploads end
	done := make(chan error, 2)
	var ids []string
	for i := 0; i < 2; i++ {
		j := f.ingest(f.a)
		ids = append(ids, j.ID)
		body := &stalledBody{sending: make(chan struct{}), resume: resume}
		go func() { done <- svc.Upload(f.ctx, f.a, j.ID, body) }()
		<-body.sending
	}
	ctx, cancel := context.WithTimeout(f.ctx, 10*time.Second)
	defer cancel()
	if _, e = svc.Get(ctx, f.a, KindIngest, ids[0]); e != nil {
		t.Fatalf("a request while two uploads stall: %v", e)
	}
	release()
	for range ids {
		if e = <-done; e != nil {
			t.Fatal(e)
		}
	}
	for _, id := range ids {
		if n := len(f.read(id)); n != bulkstore.ChunkBytes {
			t.Fatalf("upload %s stored %d bytes", id, n)
		}
		if got := f.files(id); got != "upload" {
			t.Fatalf("files of %s: %q", id, got)
		}
	}
}

// files lists the distinct file names stored for a job.
func (f fixture) files(id string) string {
	f.t.Helper()
	var names []string
	rows, e := f.owner.Query(f.ctx, "SELECT DISTINCT name FROM sc_bulk.files WHERE tenant_id=$1 AND job_id=$2 ORDER BY name", f.tenant, id)
	if e != nil {
		f.t.Fatal(e)
	}
	defer rows.Close()
	for rows.Next() {
		var n string
		if e = rows.Scan(&n); e != nil {
			f.t.Fatal(e)
		}
		names = append(names, n)
	}
	return strings.Join(names, ",")
}

// failingBody sends n bytes, then fails.
type failingBody struct {
	n   int
	err error // returned once n bytes are sent; default is a plain error
}

func (b *failingBody) Read(p []byte) (int, error) {
	if b.n <= 0 {
		if b.err != nil {
			return 0, b.err
		}
		return 0, errors.New("client went away")
	}
	if len(p) > b.n {
		p = p[:b.n]
	}
	b.n -= len(p)
	return copy(p, strings.Repeat("a", len(p))), nil
}

// A failed or oversized upload keeps no staging chunks, and the job can
// still take its one upload.
func TestUploadFailureLeavesNoStaging(t *testing.T) {
	f := setup(t)
	f.svc.UploadLimit = bulkstore.ChunkBytes + bulkstore.ChunkBytes/2
	for name, body := range map[string]io.Reader{
		"too large":  &zeros{n: 3 * bulkstore.ChunkBytes},
		"read error": &failingBody{n: bulkstore.ChunkBytes + 100},
		"truncated":  &failingBody{n: bulkstore.ChunkBytes + 100, err: io.ErrUnexpectedEOF},
	} {
		j := f.ingest(f.a)
		if e := f.svc.Upload(f.ctx, f.a, j.ID, body); e == nil {
			t.Fatalf("%s: no error", name)
		} else if fe := (*Error)(nil); name == "truncated" && (!errors.As(e, &fe) || fe.Status != 400) {
			t.Fatalf("%s: %v, want a 400", name, e)
		}
		if got := f.files(j.ID); got != "" {
			t.Fatalf("%s: files left %q", name, got)
		}
		f.upload(f.a, j.ID, "Name\nok\n")
		if got := f.read(j.ID); got != "Name\nok\n" {
			t.Fatalf("%s: upload after failure %q", name, got)
		}
	}
}

// stalledWriter blocks its first write until resume closes.
type stalledWriter struct {
	writing chan struct{}
	resume  chan struct{}
	once    sync.Once
}

func (w *stalledWriter) Write(p []byte) (int, error) {
	w.once.Do(func() { close(w.writing); <-w.resume })
	return len(p), nil
}

// I4: result downloads read in short transactions, so stalled clients hold
// no pooled connection either.
func TestResultsHoldNoConnectionWhileStalled(t *testing.T) {
	f := setupIngest(t)
	useClock(f.fixture)
	ing := f.job(JobSpec{Operation: "insert"}, "Name\nR1\nR2\n")
	f.process(&ing)
	q, e := f.svc.Create(f.ctx, f.a, JobSpec{Kind: KindQuery, Operation: "query", Query: "SELECT Id FROM Account"})
	if e != nil {
		t.Fatal(e)
	}
	f.move(q.ID, StateInProgress)
	if e = f.svc.tenantTx(f.ctx, f.tenant, func(tx pgx.Tx) error {
		return f.svc.Files.Put(f.ctx, tx, pageKey(f.tenant, q.ID, 1), 0, []byte("\"Id\"\n\"001000000000001AAA\"\n"))
	}); e != nil {
		t.Fatal(e)
	}
	f.move(q.ID, StateJobComplete)

	cfg, e := pgxpool.ParseConfig(os.Getenv("TEST_RECORDS_URL"))
	if e != nil {
		t.Fatal(e)
	}
	cfg.MaxConns = 2
	pool, e := pgxpool.NewWithConfig(f.ctx, cfg)
	if e != nil {
		t.Fatal(e)
	}
	defer pool.Close()
	svc := *f.svc
	svc.Pool = pool
	resume := make(chan struct{})
	release := sync.OnceFunc(func() { close(resume) })
	defer release()
	done := make(chan error, 2)
	w1 := &stalledWriter{writing: make(chan struct{}), resume: resume}
	go func() { done <- svc.IngestResults(f.ctx, f.a, ing.ID, ResultSuccessful, w1) }()
	<-w1.writing
	w2 := &stalledWriter{writing: make(chan struct{}), resume: resume}
	go func() { _, _, e := svc.QueryResults(f.ctx, f.a, q.ID, "", 0, w2); done <- e }()
	<-w2.writing
	ctx, cancel := context.WithTimeout(f.ctx, 10*time.Second)
	defer cancel()
	if _, e = svc.Get(ctx, f.a, KindIngest, ing.ID); e != nil {
		t.Fatalf("a request while two downloads stall: %v", e)
	}
	release()
	for i := 0; i < 2; i++ {
		if e = <-done; e != nil {
			t.Fatal(e)
		}
	}
}

// A file removed part way through a short-transaction read is an error, not
// a silently short file.
func TestReadFileNoticesRemoval(t *testing.T) {
	f := setup(t)
	j := f.ingest(f.a)
	f.svc.UploadLimit = 3 * bulkstore.ChunkBytes
	if e := f.svc.Upload(f.ctx, f.a, j.ID, &zeros{n: 2 * bulkstore.ChunkBytes}); e != nil {
		t.Fatal(e)
	}
	r := f.svc.readFile(f.ctx, uploadKey(f.tenant, j.ID))
	if _, e := r.Read(make([]byte, 10)); e != nil {
		t.Fatal(e)
	}
	if _, e := f.owner.Exec(f.ctx, "DELETE FROM sc_bulk.files WHERE tenant_id=$1 AND job_id=$2", f.tenant, j.ID); e != nil {
		t.Fatal(e)
	}
	if _, e := io.ReadAll(r); !errors.Is(e, errFileGone) {
		t.Fatalf("read after removal: %v", e)
	}
}

// AbortCreate closes an open job and drops its upload; a job that left Open
// another way keeps its state and its files.
func TestAbortCreate(t *testing.T) {
	f := setup(t)
	stored := func(id string) (n int) {
		if e := f.owner.QueryRow(f.ctx, "SELECT count(*)::int FROM sc_bulk.files WHERE tenant_id=$1 AND job_id=$2", f.tenant, id).Scan(&n); e != nil {
			t.Fatal(e)
		}
		return n
	}
	open := f.ingest(f.a)
	f.upload(f.a, open.ID, "Name\nA\n")
	// Another user's job is unknown, and stays as it is.
	if e := f.svc.AbortCreate(f.ctx, f.b, open.ID); e == nil || stored(open.ID) == 0 {
		t.Fatalf("%v, %d file rows", e, stored(open.ID))
	}
	// A second call finds nothing left to do.
	for range 2 {
		if e := f.svc.AbortCreate(f.ctx, f.a, open.ID); e != nil {
			t.Fatal(e)
		}
		if j, e := f.svc.Get(f.ctx, f.a, KindIngest, open.ID); e != nil || j.State != StateAborted || stored(open.ID) != 0 {
			t.Fatalf("%v %s, %d file rows", e, j.State, stored(open.ID))
		}
	}
	// A job that was closed, runs or has finished keeps its state and its upload.
	later := f.ingest(f.a)
	f.upload(f.a, later.ID, "Name\nB\n")
	for _, to := range []State{StateUploadComplete, StateInProgress, StateJobComplete} {
		f.move(later.ID, to)
		if e := f.svc.AbortCreate(f.ctx, f.a, later.ID); e != nil || stored(later.ID) == 0 {
			t.Fatalf("%s: %v, %d file rows", to, e, stored(later.ID))
		}
		if j, e := f.svc.Get(f.ctx, f.a, KindIngest, later.ID); e != nil || j.State != to {
			t.Fatalf("%v %s, want %s", e, j.State, to)
		}
	}
}
