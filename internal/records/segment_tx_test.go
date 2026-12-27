package records

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/callout"
)

func TestSegmentHandleWithoutSegment(t *testing.T) {
	t.Parallel()
	h := &segmentTx{}
	ctx := t.Context()
	if _, err := h.Exec(ctx, "SELECT 1"); !errors.Is(err, errNoSegment) {
		t.Fatalf("Exec: %v", err)
	}
	if _, err := h.Query(ctx, "SELECT 1"); !errors.Is(err, errNoSegment) {
		t.Fatalf("Query: %v", err)
	}
	var n int
	if err := h.QueryRow(ctx, "SELECT 1").Scan(&n); !errors.Is(err, errNoSegment) {
		t.Fatalf("QueryRow: %v", err)
	}
	if _, err := h.Begin(ctx); !errors.Is(err, errNoSegment) {
		t.Fatalf("Begin: %v", err)
	}
	if err := h.SendBatch(ctx, &pgx.Batch{}).Close(); !errors.Is(err, errNoSegment) {
		t.Fatalf("SendBatch: %v", err)
	}
	if h.Conn() != nil || h.saveUnit() != nil || h.rootTx() != nil || h.boundEmailer() != nil {
		t.Fatal("a closed handle exposes a transaction")
	}
	if !errors.Is(h.Commit(ctx), errSegmentOwned) || !errors.Is(h.Rollback(ctx), errSegmentOwned) {
		t.Fatal("the handle may be ended by its holder")
	}
	var a *Automation
	if _, err := a.Callout(ctx, callout.Call{}); !errors.Is(err, ErrCalloutNotAvailableHere) {
		t.Fatalf("nil automation: %v", err)
	}
}
