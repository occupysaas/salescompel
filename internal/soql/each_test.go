package soql

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/contract"
	"salescompel/internal/fieldtype"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
)

// setLocatorCapForTest lowers the locator cap for one test.
func setLocatorCapForTest(t *testing.T, n int) {
	t.Helper()
	old := maxLocatorIDs
	maxLocatorIDs = n
	t.Cleanup(func() { maxLocatorIDs = old })
}

// eachFixture is a temporary table read as Item__c, in one transaction.
func eachFixture(t *testing.T, rows int) (pgx.Tx, *Bound, func(text string) *Bound) {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close(context.Background()) })
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { tx.Rollback(context.Background()) })
	if _, err = tx.Exec(ctx, "CREATE TEMP TABLE each_items(tenant_id text, id text, col_name text) ON COMMIT DROP"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < rows; i++ {
		// Names sort in the reverse of id order, so ORDER BY is visible.
		if _, err = tx.Exec(ctx, "INSERT INTO each_items VALUES('t1',$1,$2)", fmt.Sprintf("a11%015d", i), fmt.Sprintf("n%03d", 100-i)); err != nil {
			t.Fatal(err)
		}
	}
	id := bField("Id", fieldtype.Id)
	id.Column = "id"
	name := bField("Name", fieldtype.Text)
	name.Column = "col_name"
	item := metadata.Object{Name: "Item__c", Label: "Item", PluralLabel: "Items", Prefix: "a11", Schema: "pg_temp", Table: "each_items",
		Tenant: "t1", Fields: []metadata.Field{id, name}}
	snap := metadata.Snapshot{Tenant: "t1", Objects: []metadata.Object{item}}
	p := policy.Principal{Tenant: "t1", Role: "admin", Perms: adminPerms()}
	fixed := time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC)
	bind := func(text string) *Bound {
		q, err := Parse(text)
		if err != nil {
			t.Fatal(err)
		}
		b, err := Bind(q, snap, p, func() time.Time { return fixed })
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	return tx, bind("SELECT Id, Name FROM Item__c ORDER BY Name"), bind
}

func TestEachPastLocatorCap(t *testing.T) {
	setLocatorCapForTest(t, 10)
	tx, bound, bind := eachFixture(t, 25)
	ctx := context.Background()
	var sizes []int
	var names []string
	res, err := RunBound(ctx, tx, bound, Options{User: "005000000000001AAA", EachBatch: 7, Each: func(rows []map[string]any) error {
		sizes = append(sizes, len(rows))
		for _, r := range rows {
			names = append(names, r["Name"].(string))
		}
		return nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	if fmt.Sprint(sizes) != "[7 7 7 4]" || res.NextLocator != "" || len(res.Records) != 0 {
		t.Fatalf("batches %v, locator %q, %d records", sizes, res.NextLocator, len(res.Records))
	}
	for i := 1; i < len(names); i++ {
		if names[i-1] >= names[i] {
			t.Fatalf("not in ORDER BY order: %v", names)
		}
	}
	var stored int
	if err = tx.QueryRow(ctx, "SELECT count(*) FROM pg_cursors WHERE name=$1", eachCursor).Scan(&stored); err != nil || stored != 0 {
		t.Fatalf("%d cursors left open (%v)", stored, err)
	}
	// A LIMIT still applies, and a second streamed query in the same
	// transaction works (the cursor was closed).
	sizes = nil
	if _, err = RunBound(ctx, tx, bind("SELECT Id FROM Item__c LIMIT 9"), Options{EachBatch: 7, Each: func(rows []map[string]any) error {
		sizes = append(sizes, len(rows))
		return nil
	}}); err != nil || fmt.Sprint(sizes) != "[7 2]" {
		t.Fatalf("limit: %v %v", sizes, err)
	}
	// A failing callback stops the stream with its error.
	stop := errors.New("stop")
	if _, err = RunBound(ctx, tx, bound, Options{EachBatch: 7, Each: func([]map[string]any) error { return stop }}); !errors.Is(err, stop) {
		t.Fatalf("callback error: %v", err)
	}
	// Without Each the same query still fails over the cap.
	_, err = RunBound(ctx, tx, bound, Options{User: "005000000000001AAA"})
	var api *contract.APIError
	if !errors.As(err, &api) || api.Code != "QUERY_TOO_COMPLICATED" {
		t.Fatalf("paged query over the cap: %v", err)
	}
}

// Each refuses the query shapes Bulk query jobs refuse at creation.
func TestEachRefusesAggregates(t *testing.T) {
	tx, _, bind := eachFixture(t, 1)
	for _, q := range []string{"SELECT COUNT() FROM Item__c", "SELECT Id FROM Item__c LIMIT 5 OFFSET 1"} {
		_, err := RunBound(context.Background(), tx, bind(q), Options{Each: func([]map[string]any) error { return nil }})
		var api *contract.APIError
		if !errors.As(err, &api) || api.Code != "QUERY_TOO_COMPLICATED" {
			t.Fatalf("%s: %v", q, err)
		}
	}
}
