package records

import (
	"slices"
	"testing"
	"time"
)

func (b *binDB) stamp(table, id string) time.Time {
	b.t.Helper()
	var at time.Time
	if err := b.pool.QueryRow(b.ctx, "SELECT system_modstamp FROM "+table+" WHERE tenant_id=$1 AND id=$2", b.p.Tenant, id).Scan(&at); err != nil {
		b.t.Fatal(err)
	}
	return at
}

func stampedBefore(stamps []Stamped, id string) (time.Time, bool) {
	i := slices.IndexFunc(stamps, func(s Stamped) bool { return s.ID == id })
	if i < 0 {
		return time.Time{}, false
	}
	return stamps[i].Before, true
}

// A load-mode undelete defers its totals like a write, and reports the
// restored rows with their stamps from before the restore.
func TestLoadUndeleteDefersTotals(t *testing.T) {
	b := newBinDB(t)
	opp, entry := pricedOpportunity(b, "0")
	line := func(qty string) string {
		return b.create("OpportunityLineItem", with(numbers("Quantity", qty, "UnitPrice", "50"), "OpportunityId", opp, "PricebookEntryId", entry))
	}
	line("2")
	gone := line("1")
	if err := b.binTx(b.p, func(tx *Tx) error { return tx.Delete(b.ctx, "OpportunityLineItem", gone) }); err != nil {
		t.Fatal(err)
	}
	binned := b.stamp("sc_bin.opportunity_line_items", gone)
	const amount = "SELECT amount::text FROM public.opportunities WHERE tenant_id=$1 AND id=$2"
	err := b.binTx(b.loader(), func(tx *Tx) error {
		results, err := tx.Undelete(b.ctx, []string{gone})
		if err != nil || !results[0].Success {
			t.Fatal(results, err)
		}
		var got string
		if err := tx.db.QueryRow(b.ctx, amount, b.p.Tenant, opp).Scan(&got); err != nil {
			return err
		}
		if got != "100.00" || !slices.Equal(tx.DeferredTouches(), []DerivedTouch{{"Opportunity", opp}}) {
			t.Fatal("total before derived phase", got, tx.DeferredTouches())
		}
		if before, ok := stampedBefore(tx.TakeStamped(), gone); !ok || !before.Equal(binned) {
			t.Fatal("restored row stamp", before, binned)
		}
		if left := tx.TakeStamped(); len(left) != 0 {
			t.Fatal("stamps not drained", left)
		}
		return tx.RecomputeDerived(b.ctx, "Opportunity", []string{opp})
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := b.text(amount, opp); got != "150.00" {
		t.Fatal("after derived phase", got)
	}
}

// A load-mode rename restamps line items; the load learns which, and what
// their stamps were before.
func TestLoadStampsSideWrites(t *testing.T) {
	b := newBinDB(t)
	opp, entry := pricedOpportunity(b, "0")
	line := b.create("OpportunityLineItem", with(numbers("Quantity", "1", "UnitPrice", "50"), "OpportunityId", opp, "PricebookEntryId", entry))
	before := b.stamp("public.opportunity_line_items", line)
	err := b.binTx(b.loader(), func(tx *Tx) error {
		if err := tx.Update(b.ctx, "Opportunity", opp, map[string]any{"Name": "Renamed"}); err != nil {
			return err
		}
		got, ok := stampedBefore(tx.TakeStamped(), line)
		if !ok || !got.Equal(before) {
			t.Fatal("line stamp", got, before)
		}
		// A second derived recompute notes its parents too.
		if err := tx.RecomputeDerived(b.ctx, "Opportunity", []string{opp}); err != nil {
			return err
		}
		if _, ok := stampedBefore(tx.TakeStamped(), opp); !ok {
			t.Fatal("recompute did not note its parent")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	// Outside load mode nothing is collected.
	if err := b.binTx(b.p, func(tx *Tx) error {
		if err := tx.Update(b.ctx, "Opportunity", opp, map[string]any{"Name": "Again"}); err != nil {
			return err
		}
		if s := tx.TakeStamped(); len(s) != 0 {
			t.Fatal(s)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
}
