package files

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/migration"
)

type env struct {
	t      *testing.T
	ctx    context.Context
	pool   *pgxpool.Pool
	a, b   string
	store  Store
	nextID int
}

func setup(t *testing.T) *env {
	t.Helper()
	ctx := context.Background()
	owner, e := pgxpool.New(ctx, os.Getenv("TEST_DATABASE_URL"))
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(owner.Close)
	if e = migration.Up(ctx, owner); e != nil {
		t.Fatal(e)
	}
	stamp := time.Now().UnixNano()
	v := &env{t: t, ctx: ctx, a: fmt.Sprintf("blob%d_a", stamp), b: fmt.Sprintf("blob%d_b", stamp)}
	for _, tn := range []string{v.a, v.b} {
		if _, e = owner.Exec(ctx, "INSERT INTO tenants(id) VALUES($1)", tn); e != nil {
			t.Fatal(e)
		}
		tn := tn
		t.Cleanup(func() { owner.Exec(context.Background(), "DELETE FROM tenants WHERE id=$1", tn) })
	}
	v.pool, e = pgxpool.New(ctx, os.Getenv("TEST_RECORDS_URL"))
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(v.pool.Close)
	v.store = NewPostgres(v.pool)
	return v
}

func (v *env) tx(tenant string, fn func(pgx.Tx) error) error {
	return tenantTx(v.ctx, v.pool, tenant, fn)
}

func (v *env) put(tenant string, data []byte, want string) (sha string, size int64, err error) {
	err = v.tx(tenant, func(tx pgx.Tx) (e error) {
		sha, size, e = v.store.Put(v.ctx, tx, tenant, bytes.NewReader(data), want)
		return e
	})
	return
}

func (v *env) count(q string, args ...any) (n int) {
	v.t.Helper()
	tenant := args[0].(string)
	if e := v.tx(tenant, func(tx pgx.Tx) error { return tx.QueryRow(v.ctx, q, args...).Scan(&n) }); e != nil {
		v.t.Fatal(e)
	}
	return n
}

func (v *env) exec(tenant, q string, args ...any) {
	v.t.Helper()
	if e := v.tx(tenant, func(tx pgx.Tx) error { _, e := tx.Exec(v.ctx, q, args...); return e }); e != nil {
		v.t.Fatal(e)
	}
}

func sum(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }

func (v *env) read(tenant, sha string) ([]byte, int64, error) {
	rc, n, e := v.store.Open(v.ctx, tenant, sha)
	if e != nil {
		return nil, 0, e
	}
	defer rc.Close()
	b, e := io.ReadAll(rc)
	return b, n, e
}

func TestPutOpenRoundTrip(t *testing.T) {
	v := setup(t)
	data := make([]byte, 3<<20+17)
	rand.Read(data)
	sha, size, e := v.put(v.a, data, sum(data))
	if e != nil || sha != sum(data) || size != int64(len(data)) {
		t.Fatalf("Put = %s %d %v", sha, size, e)
	}
	got, n, e := v.read(v.a, sha)
	if e != nil || n != size || !bytes.Equal(got, data) {
		t.Fatalf("Open: n=%d len=%d err=%v", n, len(got), e)
	}
	if c := v.count("SELECT count(*) FROM sc_files.blob_chunks WHERE tenant_id=$1", v.a); c != 4 {
		t.Fatalf("chunks = %d", c)
	}
}

func TestPutDedupes(t *testing.T) {
	v := setup(t)
	data := []byte("same bytes")
	s1, _, e1 := v.put(v.a, data, "")
	s2, _, e2 := v.put(v.a, data, "")
	if e1 != nil || e2 != nil || s1 != s2 {
		t.Fatal(s1, s2, e1, e2)
	}
	if c := v.count("SELECT count(*) FROM sc_files.blobs WHERE tenant_id=$1", v.a); c != 1 {
		t.Fatalf("blobs = %d", c)
	}
	if c := v.count("SELECT count(*) FROM sc_files.blob_chunks WHERE tenant_id=$1", v.a); c != 1 {
		t.Fatalf("chunks = %d", c)
	}
}

func TestPutHashMismatch(t *testing.T) {
	v := setup(t)
	_, _, e := v.put(v.a, []byte("hello"), sum([]byte("other")))
	if !errors.Is(e, ErrHashMismatch) {
		t.Fatalf("err = %v", e)
	}
	if c := v.count("SELECT count(*) FROM sc_files.blobs WHERE tenant_id=$1", v.a); c != 0 {
		t.Fatalf("blobs = %d", c)
	}
}

func TestPutEmpty(t *testing.T) {
	v := setup(t)
	sha, size, e := v.put(v.a, nil, "")
	if e != nil || size != 0 || sha != sum(nil) {
		t.Fatalf("Put = %s %d %v", sha, size, e)
	}
	got, n, e := v.read(v.a, sha)
	if e != nil || n != 0 || len(got) != 0 {
		t.Fatalf("Open = %q %d %v", got, n, e)
	}
}

func (v *env) attach(tenant, sha string) {
	v.nextID++
	v.exec(tenant, "INSERT INTO public.attachments(tenant_id,id,parent_id,name,blob_sha256) VALUES($1,$2,'001000000000001AAA','a.txt',$3)",
		tenant, fmt.Sprintf("00P%015d", v.nextID), sha)
}

func TestSweepKeepsReferenced(t *testing.T) {
	v := setup(t)
	data := []byte("shared body")
	sha, _, e := v.put(v.a, data, "")
	if e != nil {
		t.Fatal(e)
	}
	v.attach(v.a, sha)
	v.attach(v.a, sha)
	v.exec(v.a, "INSERT INTO public.content_documents(tenant_id,id,title) VALUES($1,'069000000000001AAA','d')", v.a)
	v.exec(v.a, "INSERT INTO public.content_versions(tenant_id,id,content_document_id,title,blob_sha256) VALUES($1,'068000000000001AAA','069000000000001AAA','d',$2)", v.a, sha)

	v.exec(v.a, "DELETE FROM public.attachments WHERE tenant_id=$1 AND id=$2", v.a, "00P000000000000001")
	if n, e := Sweep(v.ctx, v.pool, v.a); e != nil || n != 0 {
		t.Fatalf("Sweep = %d %v", n, e)
	}
	if got, _, e := v.read(v.a, sha); e != nil || !bytes.Equal(got, data) {
		t.Fatalf("read after sweep: %v", e)
	}

	// Move the remaining attachment to the bin: it still references the blob.
	v.exec(v.a, "DELETE FROM public.content_versions WHERE tenant_id=$1", v.a)
	v.exec(v.a, "INSERT INTO sc_bin.attachments(tenant_id,id,blob_sha256,deleted_date,deleted_by_id,delete_root) SELECT tenant_id,id,blob_sha256,now(),'005000000000001AAA',id FROM public.attachments WHERE tenant_id=$1", v.a)
	v.exec(v.a, "DELETE FROM public.attachments WHERE tenant_id=$1", v.a)
	if n, e := Sweep(v.ctx, v.pool, v.a); e != nil || n != 0 {
		t.Fatalf("Sweep with binned row = %d %v", n, e)
	}

	// A binned version also holds it; remove the binned attachment first.
	v.exec(v.a, "DELETE FROM sc_bin.attachments WHERE tenant_id=$1", v.a)
	v.exec(v.a, "INSERT INTO sc_bin.content_versions(tenant_id,id,blob_sha256,deleted_date,deleted_by_id,delete_root) VALUES($1,'068000000000002AAA',$2,now(),'005000000000001AAA','068000000000002AAA')", v.a, sha)
	if n, e := Sweep(v.ctx, v.pool, v.a); e != nil || n != 0 {
		t.Fatalf("Sweep with binned version = %d %v", n, e)
	}

	v.exec(v.a, "DELETE FROM sc_bin.content_versions WHERE tenant_id=$1", v.a)
	if n, e := Sweep(v.ctx, v.pool, v.a); e != nil || n != 1 {
		t.Fatalf("final Sweep = %d %v", n, e)
	}
	if _, _, e := v.read(v.a, sha); !errors.Is(e, ErrNotFound) {
		t.Fatalf("read after delete: %v", e)
	}
	if c := v.count("SELECT count(*) FROM sc_files.blob_chunks WHERE tenant_id=$1", v.a); c != 0 {
		t.Fatalf("chunks left = %d", c)
	}
}

func TestTenantIsolation(t *testing.T) {
	v := setup(t)
	sha, _, e := v.put(v.a, []byte("secret"), "")
	if e != nil {
		t.Fatal(e)
	}
	if _, _, e := v.store.Open(v.ctx, v.b, sha); !errors.Is(e, ErrNotFound) {
		t.Fatalf("tenant B Open: %v", e)
	}
	var ok bool
	v.tx(v.b, func(tx pgx.Tx) (e error) { ok, e = v.store.Exists(v.ctx, tx, v.b, sha); return e })
	if ok {
		t.Fatal("tenant B sees tenant A's blob")
	}
	// Tenant B may store the same bytes independently.
	if _, _, e := v.put(v.b, []byte("secret"), ""); e != nil {
		t.Fatal(e)
	}
	if n, _ := Sweep(v.ctx, v.pool, v.b); n != 1 {
		t.Fatalf("B sweep = %d", n)
	}
	if _, _, e := v.read(v.a, sha); e != nil {
		t.Fatalf("A lost its blob: %v", e)
	}
}

func TestSweepSkipsBlobPinnedByOpenPut(t *testing.T) {
	v := setup(t)
	data := []byte("pinned body")
	sha, _, e := v.put(v.a, data, "")
	if e != nil {
		t.Fatal(e)
	}
	// A dedupe hit in a transaction that stays open pins the blob.
	e = v.tx(v.a, func(tx pgx.Tx) error {
		if _, _, e := v.store.Put(v.ctx, tx, v.a, bytes.NewReader(data), ""); e != nil {
			return e
		}
		n, e := Sweep(v.ctx, v.pool, v.a)
		if e != nil || n != 0 {
			t.Fatalf("Sweep during open Put = %d %v", n, e)
		}
		return nil
	})
	if e != nil {
		t.Fatal(e)
	}
	if got, _, e := v.read(v.a, sha); e != nil || !bytes.Equal(got, data) {
		t.Fatalf("blob lost: %v", e)
	}
	// Once committed and unreferenced it is swept.
	if n, e := Sweep(v.ctx, v.pool, v.a); e != nil || n != 1 {
		t.Fatalf("Sweep after commit = %d %v", n, e)
	}
}
