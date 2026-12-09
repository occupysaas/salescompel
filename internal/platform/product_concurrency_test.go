package platform

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"salescompel/internal/records"
)

type productWrite func(context.Context, *records.Tx) error

func raceCreate(object string, data map[string]any) productWrite {
	return func(ctx context.Context, r *records.Tx) error {
		_, e := r.Create(ctx, object, data)
		return e
	}
}

func raceUpdate(object, id string, data map[string]any) productWrite {
	return func(ctx context.Context, r *records.Tx) error { return r.Update(ctx, object, id, data) }
}

// raceUpdateIf is a conditional update whose precondition always holds.
func raceUpdateIf(object, id string, data map[string]any) productWrite {
	return func(ctx context.Context, r *records.Tx) error {
		return r.UpdateIf(ctx, object, id, data, func(records.Stamps) error { return nil })
	}
}

func raceDelete(object, id string) productWrite {
	return func(ctx context.Context, r *records.Tx) error { return r.Delete(ctx, object, id) }
}

// raceOnProduct is raceOnRow on a product. A write that locks a child before
// the product deadlocks here, and one that reads before it has the lock uses an
// old value.
func raceOnProduct(t *testing.T, f writeFixture, product string, first, second productWrite) (firstErr, secondErr error) {
	t.Helper()
	return raceOnRow(t, f, "public.products", product, f.user, first, second)
}

// raceOnRow holds a row in one transaction until the second write, made by
// secondUser, waits for a lock, then runs the first write and commits it.
func raceOnRow(t *testing.T, f writeFixture, table, row, secondUser string, first, second productWrite) (firstErr, secondErr error) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	locked, waiting := make(chan struct{}), make(chan struct{})
	backend := make(chan uint32, 1)
	firstDone, secondDone := make(chan error, 1), make(chan error, 1)
	go func() {
		firstDone <- f.s.within(ctx, Principal{Tenant: f.tenant, User: f.user}, func(s *Store, p Principal) error {
			var id string
			if e := s.tx.QueryRow(ctx, "SELECT id FROM "+table+" WHERE tenant_id=$1 AND id=$2 FOR UPDATE", f.tenant, row).Scan(&id); e != nil {
				return e
			}
			close(locked)
			select {
			case <-waiting:
			case <-ctx.Done():
				return ctx.Err()
			}
			return first(ctx, s.recordTx(p))
		})
	}()
	go func() {
		select {
		case <-locked:
		case <-ctx.Done():
			secondDone <- ctx.Err()
			return
		}
		secondDone <- f.s.within(ctx, Principal{Tenant: f.tenant, User: secondUser}, func(s *Store, p Principal) error {
			backend <- s.tx.Conn().PgConn().PID()
			return second(ctx, s.recordTx(p))
		})
	}()
	var pid uint32
	select {
	case pid = <-backend:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	poll := time.NewTicker(5 * time.Millisecond)
	defer poll.Stop()
	for blocked := false; !blocked; {
		select {
		case <-poll.C:
		case <-ctx.Done():
			t.Fatal("the second write never waited for a lock")
		}
		if e := f.s.pool.QueryRow(ctx, "SELECT EXISTS(SELECT FROM pg_locks WHERE pid=$1 AND NOT granted)", int32(pid)).Scan(&blocked); e != nil {
			t.Fatal(e)
		}
	}
	close(waiting)
	for range 2 {
		select {
		case firstErr = <-firstDone:
		case secondErr = <-secondDone:
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	return firstErr, secondErr
}

// The standard entry never goes while a custom one stays.
func TestConcurrentStandardEntryDelete(t *testing.T) {
	f := newWriteFixture(t)
	standard, custom := standardBook(t, f), newPricebook(t, f, "Custom")
	for _, deleteFirst := range []bool{true, false} {
		product := newProduct(t, f, "Widget")
		remove := raceDelete("PricebookEntry", newEntry(t, f, standard, product, "100", false))
		add := raceCreate("PricebookEntry", entryData(custom, product, "90", false))
		var removeErr, addErr error
		if deleteFirst {
			removeErr, addErr = raceOnProduct(t, f, product, remove, add)
			wantCode(t, "create after the delete", addErr, noStandard)
		} else if addErr, removeErr = raceOnProduct(t, f, product, add, remove); addErr != nil {
			t.Fatalf("create before the delete: %v", addErr)
		}
		if removeErr != nil {
			t.Fatalf("delete (first: %v): %v", deleteFirst, removeErr)
		}
		if n := entryCount(f, product); n != 0 {
			t.Fatalf("delete first %v: %d entries left", deleteFirst, n)
		}
	}
}

func TestConcurrentProductWrites(t *testing.T) {
	f := newWriteFixture(t)
	standard, custom := standardBook(t, f), newPricebook(t, f, "Custom")
	create := func(data map[string]any) productWrite {
		return func(ctx context.Context, r *records.Tx) error {
			_, e := r.Create(ctx, "PricebookEntry", data)
			return e
		}
	}
	update := func(object, id string, data map[string]any) productWrite {
		return func(ctx context.Context, r *records.Tx) error { return r.Update(ctx, object, id, data) }
	}
	// Each case returns its two writes for a new product and its standard
	// entry, which is "" unless the case asks for one.
	for _, tc := range []struct {
		name       string
		priced     bool
		writes     func(product, entry string) (first, second productWrite)
		secondCode string // "" when both writes succeed
		want       string // the product's entries as "name price", standard one first
	}{
		{"two creates of one entry", false, func(product, _ string) (productWrite, productWrite) {
			return create(entryData(standard, product, "100", false)), create(entryData(standard, product, "90", false))
		}, "DUPLICATE_VALUE", "Widget 100.00"},
		{"standard price, then create", true, func(product, entry string) (productWrite, productWrite) {
			return update("PricebookEntry", entry, map[string]any{"UnitPrice": json.Number("120.50")}), create(entryData(custom, product, "", true))
		}, "", "Widget 120.50,Widget 120.50"},
		{"create, then standard price", true, func(product, entry string) (productWrite, productWrite) {
			return create(entryData(custom, product, "", true)), update("PricebookEntry", entry, map[string]any{"UnitPrice": json.Number("120.50")})
		}, "", "Widget 120.50,Widget 120.50"},
		{"rename, then create", true, func(product, _ string) (productWrite, productWrite) {
			return update("Product2", product, map[string]any{"Name": "Gadget"}), create(entryData(custom, product, "90", false))
		}, "", "Gadget 100.00,Gadget 90.00"},
		{"create, then rename", true, func(product, _ string) (productWrite, productWrite) {
			return create(entryData(custom, product, "90", false)), update("Product2", product, map[string]any{"Name": "Gadget"})
		}, "", "Gadget 100.00,Gadget 90.00"},
		{"product delete, then create", true, func(product, _ string) (productWrite, productWrite) {
			return func(ctx context.Context, r *records.Tx) error { return r.Delete(ctx, "Product2", product) }, create(entryData(custom, product, "90", false))
		}, "ENTITY_IS_DELETED", ""}, // D30-13
		{"create, then product delete", true, func(product, _ string) (productWrite, productWrite) {
			return create(entryData(custom, product, "90", false)), func(ctx context.Context, r *records.Tx) error { return r.Delete(ctx, "Product2", product) }
		}, "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			product, entry := newProduct(t, f, "Widget"), ""
			if tc.priced {
				entry = newEntry(t, f, standard, product, "100", false)
			}
			first, second := tc.writes(product, entry)
			firstErr, secondErr := raceOnProduct(t, f, product, first, second)
			if firstErr != nil {
				t.Fatalf("first write: %v", firstErr)
			}
			if tc.secondCode != "" {
				wantCode(t, "second write", secondErr, tc.secondCode)
			} else if secondErr != nil {
				t.Fatalf("second write: %v", secondErr)
			}
			got := storedText(t, f, `SELECT coalesce(string_agg(e.name||' '||e.unit_price::text,',' ORDER BY b.is_standard DESC),'')
				FROM pricebook_entries e JOIN pricebooks b ON b.tenant_id=e.tenant_id AND b.id=e.pricebook2_id WHERE e.tenant_id=$1 AND e.product2_id=$2`, product)
			if got != tc.want {
				t.Fatalf("entries %q, want %q", got, tc.want)
			}
			products := 1
			if tc.want == "" {
				products = 0
			}
			if n := f.setupCount("SELECT count(*) FROM public.products WHERE tenant_id=$1 AND id=$2", product); n != products {
				t.Fatalf("%d products, want %d", n, products)
			}
		})
	}
}
