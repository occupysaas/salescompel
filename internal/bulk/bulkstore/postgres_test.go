package bulkstore

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/migration"
)

func TestFilesRoundTrip(t *testing.T) {
	ctx := context.Background()
	owner, e := pgxpool.New(ctx, os.Getenv("TEST_DATABASE_URL"))
	if e != nil {
		t.Fatal(e)
	}
	defer owner.Close()
	if e = migration.Up(ctx, owner); e != nil {
		t.Fatal(e)
	}
	stamp := time.Now().UnixNano()
	mine, theirs := fmt.Sprintf("files%d_a", stamp), fmt.Sprintf("files%d_b", stamp)
	for _, tenant := range []string{mine, theirs} {
		if _, e = owner.Exec(ctx, "INSERT INTO tenants(id) VALUES($1)", tenant); e != nil {
			t.Fatal(e)
		}
		defer owner.Exec(context.Background(), "DELETE FROM tenants WHERE id=$1", tenant)
	}
	pool, e := pgxpool.New(ctx, os.Getenv("TEST_RECORDS_URL"))
	if e != nil {
		t.Fatal(e)
	}
	defer pool.Close()
	scoped := func(tenant string, fn func(pgx.Tx) error) {
		t.Helper()
		e := pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error {
			if _, e := tx.Exec(ctx, "select set_config('salescompel.tenant_id',$1,true)", tenant); e != nil {
				return e
			}
			return fn(tx)
		})
		if e != nil {
			t.Fatal(e)
		}
	}
	var s Files = Postgres{}
	k := Key{Tenant: mine, Job: "750000000000001AAA", Name: "upload"}
	other := Key{Tenant: mine, Job: "750000000000001AAA", Name: "query-page-1"}
	chunks := [][]byte{bytes.Repeat([]byte("a"), 10), bytes.Repeat([]byte("b"), 7), []byte("c")}
	scoped(mine, func(tx pgx.Tx) error {
		if n, e := s.NextSeq(ctx, tx, k); e != nil || n != 0 {
			t.Fatalf("NextSeq of nothing = %d, %v", n, e)
		}
		// Written out of order, read in seq order.
		for _, i := range []int{2, 0, 1} {
			if e := s.Put(ctx, tx, k, i, chunks[i]); e != nil {
				return e
			}
		}
		return s.Put(ctx, tx, other, 0, []byte("other"))
	})
	scoped(mine, func(tx pgx.Tx) error {
		got, e := io.ReadAll(s.Open(ctx, tx, k))
		if e != nil || string(got) != "aaaaaaaaaabbbbbbbc" {
			t.Fatalf("Open = %q, %v", got, e)
		}
		if n, e := s.Size(ctx, tx, k); e != nil || n != 18 {
			t.Fatalf("Size = %d, %v", n, e)
		}
		if n, e := s.NextSeq(ctx, tx, k); e != nil || n != 3 {
			t.Fatalf("NextSeq = %d, %v", n, e)
		}
		// A read of a missing file is empty, not an error.
		got, e = io.ReadAll(s.Open(ctx, tx, Key{Tenant: mine, Job: k.Job, Name: "nothing"}))
		if e != nil || len(got) != 0 {
			t.Fatalf("missing file = %q, %v", got, e)
		}
		return nil
	})
	// Another tenant sees nothing, even naming the same key.
	scoped(theirs, func(tx pgx.Tx) error {
		got, e := io.ReadAll(s.Open(ctx, tx, k))
		if e != nil || len(got) != 0 {
			t.Fatalf("other tenant read %q, %v", got, e)
		}
		if n, e := s.Size(ctx, tx, k); e != nil || n != 0 {
			t.Fatalf("other tenant size %d, %v", n, e)
		}
		if e := s.DeleteJob(ctx, tx, mine, k.Job); e != nil {
			return e
		}
		return nil
	})
	scoped(mine, func(tx pgx.Tx) error {
		if n, _ := s.Size(ctx, tx, k); n != 18 {
			t.Fatalf("other tenant deleted the file: %d", n)
		}
		return s.DeleteJob(ctx, tx, mine, k.Job)
	})
	scoped(mine, func(tx pgx.Tx) error {
		for _, key := range []Key{k, other} {
			if n, e := s.NextSeq(ctx, tx, key); e != nil || n != 0 {
				t.Fatalf("after DeleteJob %s: %d, %v", key.Name, n, e)
			}
		}
		return nil
	})
}

// Open reads lazily: a large file comes back whole across chunk reads.
func TestFilesOpenStreamsChunks(t *testing.T) {
	ctx := context.Background()
	owner, e := pgxpool.New(ctx, os.Getenv("TEST_DATABASE_URL"))
	if e != nil {
		t.Fatal(e)
	}
	defer owner.Close()
	if e = migration.Up(ctx, owner); e != nil {
		t.Fatal(e)
	}
	tenant := fmt.Sprintf("files%d_c", time.Now().UnixNano())
	if _, e = owner.Exec(ctx, "INSERT INTO tenants(id) VALUES($1)", tenant); e != nil {
		t.Fatal(e)
	}
	defer owner.Exec(context.Background(), "DELETE FROM tenants WHERE id=$1", tenant)
	tx, e := owner.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback(ctx)
	if _, e = tx.Exec(ctx, "select set_config('salescompel.tenant_id',$1,true)", tenant); e != nil {
		t.Fatal(e)
	}
	k := Key{Tenant: tenant, Job: "750000000000002AAA", Name: "upload"}
	var want bytes.Buffer
	for i := 0; i < 5; i++ {
		chunk := bytes.Repeat([]byte{byte('0' + i)}, ChunkBytes/4+i)
		want.Write(chunk)
		if e = (Postgres{}).Put(ctx, tx, k, i, chunk); e != nil {
			t.Fatal(e)
		}
	}
	r := Postgres{}.Open(ctx, tx, k)
	small := make([]byte, 1000)
	var got bytes.Buffer
	for {
		n, e := r.Read(small)
		got.Write(small[:n])
		if e == io.EOF {
			break
		}
		if e != nil {
			t.Fatal(e)
		}
	}
	if !bytes.Equal(got.Bytes(), want.Bytes()) {
		t.Fatalf("read %d bytes, want %d", got.Len(), want.Len())
	}
}

// Chunk, Rename and Delete: what reading in short transactions and staged
// uploads use.
func TestFilesChunkRenameDelete(t *testing.T) {
	ctx := context.Background()
	owner, e := pgxpool.New(ctx, os.Getenv("TEST_DATABASE_URL"))
	if e != nil {
		t.Fatal(e)
	}
	defer owner.Close()
	if e = migration.Up(ctx, owner); e != nil {
		t.Fatal(e)
	}
	tenant := fmt.Sprintf("files%d_d", time.Now().UnixNano())
	if _, e = owner.Exec(ctx, "INSERT INTO tenants(id) VALUES($1)", tenant); e != nil {
		t.Fatal(e)
	}
	defer owner.Exec(context.Background(), "DELETE FROM tenants WHERE id=$1", tenant)
	tx, e := owner.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback(ctx)
	if _, e = tx.Exec(ctx, "select set_config('salescompel.tenant_id',$1,true)", tenant); e != nil {
		t.Fatal(e)
	}
	var s Files = Postgres{}
	staging := Key{Tenant: tenant, Job: "750000000000003AAA", Name: "upload-staging-x"}
	for i, c := range []string{"ab", "cd", "e"} {
		if e = s.Put(ctx, tx, staging, i, []byte(c)); e != nil {
			t.Fatal(e)
		}
	}
	if seq, last, data, e := s.Chunk(ctx, tx, staging, 1); e != nil || seq != 1 || last != 2 || string(data) != "cd" {
		t.Fatalf("Chunk = %d %d %q %v", seq, last, data, e)
	}
	if _, _, _, e := s.Chunk(ctx, tx, staging, 3); e != io.EOF {
		t.Fatalf("Chunk past the end: %v", e)
	}
	if e = s.Rename(ctx, tx, staging, "upload"); e != nil {
		t.Fatal(e)
	}
	upload := Key{Tenant: tenant, Job: staging.Job, Name: "upload"}
	if got, _ := io.ReadAll(s.Open(ctx, tx, upload)); string(got) != "abcde" {
		t.Fatalf("renamed file %q", got)
	}
	if n, _ := s.NextSeq(ctx, tx, staging); n != 0 {
		t.Fatalf("staging still has %d chunks", n)
	}
	if e = s.Delete(ctx, tx, upload); e != nil {
		t.Fatal(e)
	}
	if n, _ := s.NextSeq(ctx, tx, upload); n != 0 {
		t.Fatalf("deleted file has %d chunks", n)
	}
}
