package records

import (
	"context"
	"errors"
	"testing"
)

// Direct and cascade deletes must check versions after locking their rows.
// A source edit from a different transaction invalidates the entire batch.
func TestProcessSourceVersionRejectsChangedDelete(t *testing.T) {
	for _, cascade := range []bool{false, true} {
		name := "direct"
		if cascade {
			name = "cascade"
		}
		t.Run(name, func(t *testing.T) {
			b := ruleFixture(t)
			account := b.create("Account", map[string]any{"Name": "parent"})
			id := b.create("Contact", map[string]any{"LastName": "old", "AccountId": account})
			batchFixture(t, b, b.p, func(ctx context.Context, a *Automation) error {
				row, err := a.StoredRecord(ctx, "Contact", id)
				if err != nil {
					return err
				}
				ctx = WithProcessSources(ctx, "Contact", []map[string]any{row})
				b.update("Contact", id, map[string]any{"LastName": "new"})
				object, target := "Contact", id
				if cascade {
					object, target = "Account", account
				}
				result, err := a.DeleteBatch(ctx, ModeSystem, object, []string{target})
				if !errors.Is(err, ErrProcessSourceChanged) || result != nil {
					t.Fatalf("delete result=%v, error=%v", result, err)
				}
				return nil
			})
			if got := b.stored("Contact", "LastName", id); got != "new" {
				t.Fatalf("source after delete: %v", got)
			}
		})
	}
}
