package schedule

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type queueDeleteCounter struct{ deletes int }

func (c *queueDeleteCounter) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	if strings.HasPrefix(strings.ToUpper(strings.TrimSpace(data.SQL)), "DELETE FROM SC_FLOW.SCHEDULED_ITEMS") {
		c.deletes++
	}
	return ctx
}
func (*queueDeleteCounter) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func TestOrdinaryPathRowFailuresRetryWithoutQueueDeletes(t *testing.T) {
	f := probe(t, timed, contactStep)
	f.seed("first", "second")
	groups, did, err := f.w.claim(t.Context(), f.tenant, "worker")
	must(t, err)
	if !did || len(groups) != 1 {
		t.Fatalf("claimed %v", groups)
	}
	counter := &queueDeleteCounter{}
	cfg := f.w.Pool.Config()
	cfg.ConnConfig.Tracer = counter
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	must(t, err)
	t.Cleanup(pool.Close)
	f.w.Pool = pool
	g := groups[0]
	must(t, f.w.processGuarded(t.Context(), f.tenant, "worker", g.key, g.items))
	f.count("pending", 2)
	if counter.deletes != 0 {
		t.Fatalf("queue DELETE statements for two row failures = %d, want 0", counter.deletes)
	}
}
