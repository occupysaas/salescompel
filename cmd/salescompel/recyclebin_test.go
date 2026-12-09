package main

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"

	"salescompel/internal/platform"
)

// `salescompel recyclebin purge` removes roots deleted more than 15 days ago
// with their cascaded rows, keeps younger ones, and prints counts only.
func TestRecycleBinPurgeCommand(t *testing.T) {
	pool := adminFixture(t)
	ctx := context.Background()
	var out bytes.Buffer
	if e := dispatch([]string{"user", "create"}, &out); e != nil {
		t.Fatal(e)
	}
	tenant, user := os.Getenv("SALESCOMPEL_TENANT"), strings.TrimSpace(out.String())
	s, e := platform.OpenOperator(ctx, os.Getenv("MIGRATION_DATABASE_URL"))
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	p := platform.Principal{Tenant: tenant, User: user}
	secret := "Purge-Secret-Name"
	var accounts []string
	for _, name := range []string{secret, "Young Co"} {
		id, e := s.Create(ctx, p, "Account", map[string]any{"Name": name})
		if e != nil {
			t.Fatal(e)
		}
		if _, e = s.Create(ctx, p, "Contact", map[string]any{"LastName": name, "AccountId": id}); e != nil {
			t.Fatal(e)
		}
		if e = s.Delete(ctx, p, "Account", id); e != nil {
			t.Fatal(e)
		}
		accounts = append(accounts, id)
	}
	count := func() (n int) {
		if e := pool.QueryRow(ctx, "SELECT (SELECT count(*) FROM sc_bin.accounts WHERE tenant_id=$1)+(SELECT count(*) FROM sc_bin.contacts WHERE tenant_id=$1)", tenant).Scan(&n); e != nil {
			t.Fatal(e)
		}
		return
	}
	if count() != 4 {
		t.Fatal("fixture bin rows", count())
	}
	// Age by SQL, never by waiting: 16 days is purged, 14 stays.
	for table, col := range map[string]string{"accounts": "id", "contacts": "delete_root"} {
		if _, e = pool.Exec(ctx, "UPDATE sc_bin."+table+" SET deleted_date=now()-interval '16 days' WHERE tenant_id=$1 AND "+col+"=$2", tenant, accounts[0]); e != nil {
			t.Fatal(e)
		}
		if _, e = pool.Exec(ctx, "UPDATE sc_bin."+table+" SET deleted_date=now()-interval '14 days' WHERE tenant_id=$1 AND "+col+"=$2", tenant, accounts[1]); e != nil {
			t.Fatal(e)
		}
	}
	out.Reset()
	if e = dispatch([]string{"recyclebin", "purge"}, &out); e != nil {
		t.Fatal(e)
	}
	if count() != 2 {
		t.Fatalf("bin rows after purge %d, want 2 (the 14-day root and its contact)", count())
	}
	text := out.String()
	if !strings.Contains(text, "roots purged:") || strings.Contains(text, secret) || strings.Contains(text, accounts[0]) || strings.Contains(text, tenant) {
		t.Fatalf("output must hold counts only: %q", text)
	}
	if e = dispatch([]string{"recyclebin"}, &out); e == nil {
		t.Fatal("missing subcommand accepted")
	}
}

// A tenant whose purge lock another transaction holds is skipped and
// counted, not waited for.
func TestRecycleBinPurgeSkipsLockedTenant(t *testing.T) {
	pool := adminFixture(t)
	ctx := context.Background()
	var out bytes.Buffer
	if e := dispatch([]string{"user", "create"}, &out); e != nil {
		t.Fatal(e)
	}
	tenant := os.Getenv("SALESCOMPEL_TENANT")
	tx, e := pool.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback(ctx)
	var got bool
	if e = tx.QueryRow(ctx, "SELECT pg_try_advisory_xact_lock(hashtextextended('sc_bin.purge:'||$1,0))", tenant).Scan(&got); e != nil || !got {
		t.Fatal("lock", got, e)
	}
	s, e := platform.OpenOperator(ctx, os.Getenv("MIGRATION_DATABASE_URL"))
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	counts, e := s.PurgeRecycleBins(ctx, 10)
	if e != nil {
		t.Fatal(e)
	}
	if counts.SkippedTenants < 1 {
		t.Fatalf("locked tenant not skipped: %+v", counts)
	}
}
