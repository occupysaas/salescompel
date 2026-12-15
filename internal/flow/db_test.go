package flow

import (
	"context"
	"fmt"
	"os"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/migration"
)

var tenantSeq atomic.Int64

// ownerTx opens a transaction as the owner role, scoped to a new tenant, as
// metadata.OwnerTx does; it is rolled back when the test ends.
func ownerTx(t *testing.T) pgx.Tx {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := t.Context()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err = migration.Up(ctx, pool); err != nil {
		t.Fatal(err)
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
	tenant := fmt.Sprintf("flow-%d-%d", time.Now().UnixNano(), tenantSeq.Add(1))
	for _, q := range []string{"INSERT INTO tenants(id) VALUES($1)", "SET LOCAL ROLE salescompel_owner",
		"SELECT set_config('salescompel.tenant_id',$1,true)"} {
		args := []any{tenant}
		if q == "SET LOCAL ROLE salescompel_owner" {
			args = nil
		}
		if _, err = tx.Exec(ctx, q, args...); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
	return tx
}

func mustGet(t *testing.T, tx pgx.Tx, name string) (Definition, []Version) {
	t.Helper()
	d, vs, found, err := Get(t.Context(), tx, name)
	if err != nil || !found {
		t.Fatalf("Get %s: found %v, err %v", name, found, err)
	}
	return d, vs
}

func flowXML(label string) []byte {
	return []byte(`<Flow xmlns="http://soap.sforce.com/2006/04/metadata"><label>` + label +
		`</label><processType>AutoLaunchedFlow</processType><recordUpdates><name>U</name></recordUpdates></Flow>`)
}
