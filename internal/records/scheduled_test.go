package records

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestQueueScheduledInUnit(t *testing.T) {
	ctx, pool, p := auditTenant(t)
	b := binDB{t, ctx, pool, p}
	rollback := errors.New("rollback save")
	err := b.binTx(p, func(tx *Tx) error {
		ctx, a := tx.Automation(ctx)
		if err := a.QueueScheduled(ctx, []ScheduledItem{{Kind: "async", DefinitionID: "def", VersionID: "ver", PathName: "AsyncAfterCommit", RecordID: "record", DueAt: time.Now()}}); err != nil {
			return err
		}
		var user string
		if err := a.FlowTx().QueryRow(ctx, "SELECT run_as FROM sc_flow.scheduled_items WHERE tenant_id=$1", p.Tenant).Scan(&user); err != nil {
			return err
		}
		if user != p.User {
			t.Fatalf("run_as = %q", user)
		}
		return rollback
	})
	if !errors.Is(err, rollback) {
		t.Fatal(err)
	}
	batchFixture(t, &b, p, func(ctx context.Context, a *Automation) error {
		var n int
		err := a.FlowTx().QueryRow(ctx, "SELECT count(*) FROM sc_flow.scheduled_items WHERE tenant_id=$1", p.Tenant).Scan(&n)
		if n != 0 {
			t.Fatal(n)
		}
		return err
	})
}
