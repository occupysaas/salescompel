package platform

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Notify the competing writer when the child insert is about to lock the root.
type campaignAncestorBarrier struct {
	pgx.Tx
	low     string
	reached chan struct{}
}

func (b *campaignAncestorBarrier) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	if strings.Contains(sql, "FROM public.campaigns") && strings.Contains(sql, "FOR SHARE") && len(args) == 2 && args[1] == b.low {
		close(b.reached)
	}
	return b.Tx.QueryRow(ctx, sql, args...)
}
func (b *campaignAncestorBarrier) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	if strings.Contains(sql, "FROM public.campaigns") && strings.Contains(sql, "FOR SHARE") {
		close(b.reached)
	}
	return b.Tx.Exec(ctx, sql, args...)
}

func TestCampaignAncestorLocksFollowRecountOrder(t *testing.T) {
	f := newWriteFixture(t)
	root, parent := ruleCampaign(t, f, ""), ruleCampaign(t, f, "")
	var swap bool
	if err := f.s.pool.QueryRow(t.Context(), "SELECT $1::varchar < $2::varchar", parent, root).Scan(&swap); err != nil {
		t.Fatal(err)
	}
	if swap {
		root, parent = parent, root
	}
	mustChange(t, f, "Campaign", parent, map[string]any{"ParentId": root})
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	writer, err := f.s.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer writer.Rollback(ctx)
	const lock = "SELECT id FROM public.campaigns WHERE tenant_id=$1 AND id=$2 FOR NO KEY UPDATE"
	if _, err = writer.Exec(ctx, lock, f.tenant, root); err != nil {
		t.Fatal(err)
	}
	reached := make(chan struct{})
	result := make(chan error, 1)
	go func() {
		result <- f.s.within(ctx, Principal{Tenant: f.tenant, User: f.user}, func(s *Store, p Principal) error {
			s.tx = &campaignAncestorBarrier{Tx: s.tx, low: root, reached: reached}
			_, err := s.recordTx(p).Create(ctx, "Campaign", map[string]any{"ParentId": parent, "Name": "Child"})
			return err
		})
	}()
	select {
	case <-reached:
	case err := <-result:
		t.Fatalf("insert ended before root lock: %v", err)
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if _, err := writer.Exec(ctx, lock+" NOWAIT", f.tenant, parent); err != nil {
		t.Errorf("higher ancestor locked before root: %v", err)
	}
	if err := writer.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-result; err != nil {
		t.Fatal(err)
	}
}
