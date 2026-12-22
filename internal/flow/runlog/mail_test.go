package runlog

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/migration"
	"salescompel/internal/records"
)

// Record waits for another transaction that queues for the same version, so
// together they keep to the hourly cap.
func TestFlowErrorEmailCapConcurrent(t *testing.T) {
	old := mailLockWait
	mailLockWait = time.Minute // hang guard: the lock is released as soon as the wait is seen
	t.Cleanup(func() { mailLockWait = old })
	ctx := t.Context()
	p, err := pgxpool.New(ctx, os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	if err := migration.Up(ctx, p); err != nil {
		t.Fatal(err)
	}
	tenant := fmt.Sprintf("cap-%d", time.Now().UnixNano())
	t.Cleanup(func() {
		if _, err := p.Exec(context.Background(), "DELETE FROM tenants WHERE id=$1", tenant); err != nil {
			t.Error(err)
		}
	})
	for _, q := range []string{"INSERT INTO tenants(id) VALUES($1)", "INSERT INTO sc_catalog.flow_definitions(tenant_id,id,api_name) VALUES($1,'d','flow')",
		"INSERT INTO sc_flow.settings(tenant_id,error_recipients) VALUES($1,'{ops@example.com}')",
		"INSERT INTO sc_flow.email_settings(tenant_id,access_level,bounce_key) VALUES($1,'all',left(replace(gen_random_uuid()::text,'-',''),12))"} {
		if _, err := p.Exec(ctx, q, tenant); err != nil {
			t.Fatal(err)
		}
	}
	record := func(tx pgx.Tx) error {
		return Record(ctx, tx, tenant, []records.FlowFailure{{DefinitionID: "d", VersionID: "v", Version: 1, FlowName: "flow", Source: "api", At: time.Now()}},
			Mail{Enabled: true, EnvelopeFrom: "relay@example.com"})
	}
	for range 9 {
		if err := pgx.BeginFunc(ctx, p, record); err != nil {
			t.Fatal(err)
		}
	}
	first, err := p.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Rollback(context.Background())
	if err := record(first); err != nil {
		t.Fatal(err)
	}
	second := make(chan error, 1)
	go func() { second <- pgx.BeginFunc(ctx, p, record) }()
	for waiting := false; !waiting; time.Sleep(10 * time.Millisecond) {
		select {
		case err := <-second:
			t.Fatal("the second transaction didn't wait for the first", err)
		default:
		}
		if err := p.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM pg_stat_activity WHERE $1::int=ANY(pg_blocking_pids(pid)))", int32(first.Conn().PgConn().PID())).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
	}
	if err := first.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-second; err != nil {
		t.Fatal(err)
	}
	var queued, capped int
	if err := p.QueryRow(ctx, "SELECT count(*) FILTER(WHERE email_status='queued'),count(*) FILTER(WHERE email_status='capped') FROM sc_flow.interview_failures WHERE tenant_id=$1", tenant).Scan(&queued, &capped); err != nil || queued != 10 || capped != 1 {
		t.Fatal(queued, capped, err)
	}
}
