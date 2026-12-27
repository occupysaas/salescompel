package records

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/callout"
	"salescompel/internal/policy"
)

// probeSource runs probe where the credential would be read, inside the
// callout, then fails the callout.
type probeSource struct{ probe func(ctx context.Context) }

var errProbe = errors.New("probe: no credential")

func (s probeSource) Load(ctx context.Context, _, _, _ string) (*callout.Loaded, error) {
	s.probe(ctx)
	return nil, errProbe
}

type segmentFixture struct {
	t         *testing.T
	ctx       context.Context
	admin     *pgxpool.Pool // superuser: seeds, and watches the records role's backends
	pool      *pgxpool.Pool // the records role, as the driver uses it
	app       string        // application_name of pool's connections
	p         Principal
	execution policy.ExecutionContext
	calls     int // probe runs
}

func newSegmentFixture(t *testing.T) *segmentFixture {
	ctx, admin, p := auditTenant(t)
	url := os.Getenv("TEST_RECORDS_URL")
	if url == "" {
		t.Fatal("TEST_RECORDS_URL is not set")
	}
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	app := fmt.Sprintf("segments-%d", time.Now().UnixNano())
	cfg.ConnConfig.RuntimeParams["application_name"] = app
	cfg.MaxConns = 2
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	execution, err := policy.ForAPI(p, "65.0")
	if err != nil {
		t.Fatal(err)
	}
	return &segmentFixture{t: t, ctx: ctx, admin: admin, pool: pool, app: app, p: p, execution: execution}
}

// held counts the records connections of this test that hold the catalog
// lock, and those idle in a transaction.
func (f *segmentFixture) held() (locks, idle int) {
	f.t.Helper()
	err := f.admin.QueryRow(f.ctx, `SELECT
		(SELECT count(*) FROM pg_locks l JOIN pg_stat_activity a ON a.pid=l.pid
		  WHERE a.application_name=$1 AND l.locktype='advisory' AND l.classid=0 AND l.objid::bigint=$2 AND l.objsubid=1),
		(SELECT count(*) FROM pg_stat_activity WHERE application_name=$1 AND state LIKE 'idle in transaction%')`,
		f.app, CatalogLock).Scan(&locks, &idle)
	if err != nil {
		f.t.Fatal(err)
	}
	return locks, idle
}

func (f *segmentFixture) runtime(probe func(ctx context.Context)) *callout.Runtime {
	return &callout.Runtime{Client: &callout.Client{Limits: callout.DefaultLimits()}, Source: probeSource{func(ctx context.Context) {
		f.calls++
		if probe != nil {
			probe(ctx)
		}
	}}}
}

func (f *segmentFixture) call() callout.Call {
	return callout.Call{Tenant: f.p.Tenant, User: f.p.User, Credential: "Svc", Method: http.MethodGet, Path: "/x"}
}

// accounts returns how many accounts of the tenant have the name.
func (f *segmentFixture) accounts(name string) int {
	f.t.Helper()
	var n int
	inTx(f.t, f.ctx, f.admin, f.p, func(db database) {
		if err := db.QueryRow(f.ctx, "SELECT count(*) FROM "+table(f.p, "Account")+" WHERE name=$1", name).Scan(&n); err != nil {
			f.t.Fatal(err)
		}
	})
	return n
}

func (f *segmentFixture) create(ctx context.Context, tx *Tx, name string) {
	f.t.Helper()
	if _, err := tx.Create(ctx, "Account", map[string]any{"Name": name}); err != nil {
		f.t.Fatal(err)
	}
}

func (f *segmentFixture) segments(opts SegmentOptions) *Segments {
	return NewSegments(f.pool, f.execution, func(context.Context, pgx.Tx) error { return nil }, opts)
}
