package runlog

import (
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/migration"
)

func TestRunLogPrune(t *testing.T) {
	ctx := t.Context()
	p, err := pgxpool.New(ctx, os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	if err = migration.Up(ctx, p); err != nil {
		t.Fatal(err)
	}
	tx, err := p.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	tenant := "prune-test"
	now := time.Now()
	for _, q := range []string{"INSERT INTO tenants(id) VALUES($1)", "INSERT INTO sc_catalog.flow_definitions(tenant_id,id,api_name) VALUES($1,'d','flow')"} {
		if _, err := tx.Exec(ctx, q, tenant); err != nil {
			t.Fatal(err)
		}
	}
	_, err = tx.Exec(ctx, `INSERT INTO sc_flow.interview_failures(tenant_id,id,definition_id,version_id,version_number,flow_name,element,element_kind,code,message,source,run_as,interview_guid,failed_at)
 SELECT $1,n::text,'d','v',1,'flow','','','error','message','api','','',CASE WHEN n=0 THEN $2::timestamptz-interval '31 days' ELSE $2::timestamptz+n*interval '1 second' END FROM generate_series(0,10001) n`, tenant, now)
	if err != nil {
		t.Fatal(err)
	}
	if err := Prune(ctx, tx, tenant, now); err != nil {
		t.Fatal(err)
	}
	var n, minID int
	if err := tx.QueryRow(ctx, "SELECT count(*),min(id::int) FROM sc_flow.interview_failures WHERE tenant_id=$1", tenant).Scan(&n, &minID); err != nil || n != 10000 || minID != 2 {
		t.Fatal(n, minID, err)
	}
	// Exercise the age cutoff while the tenant is below the count limit.
	if _, err := tx.Exec(ctx, "UPDATE sc_flow.interview_failures SET failed_at=$2 WHERE tenant_id=$1 AND id='2'", tenant, now.Add(-31*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if err := Prune(ctx, tx, tenant, now); err != nil {
		t.Fatal(err)
	}
	if err := tx.QueryRow(ctx, "SELECT count(*),min(id::int) FROM sc_flow.interview_failures WHERE tenant_id=$1", tenant).Scan(&n, &minID); err != nil || n != 9999 || minID != 3 {
		t.Fatal(n, minID, err)
	}
}
