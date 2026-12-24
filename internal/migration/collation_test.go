package migration

import (
	"context"
	"strings"
	"testing"

	"salescompel/internal/migration/legacy"
)

// releasedBaseline is migration 1's checksum in every release up to 0.1.1,
// computed before its schema check stopped depending on the database's text
// order (issue #43). Installs recorded it, so it must stay accepted.
const releasedBaseline = "96ec316f4a7a67c7c8707ada9ad93a0d3037a741aaa89fb332f2d7247ab8ecdb"

func TestReleasedBaselineAccepted(t *testing.T) {
	p := testPool(t)
	ctx := context.Background()
	if e := Up(ctx, p); e != nil {
		t.Fatal(e)
	}
	for _, tc := range []struct {
		checksum string
		ok       bool
	}{{releasedBaseline, true}, {"tampered", false}} {
		if _, e := p.Exec(ctx, "UPDATE sc_control.schema_migrations SET checksum=$1 WHERE version=1", tc.checksum); e != nil {
			t.Fatal(e)
		}
		if e := CheckHead(ctx, p); (e == nil) != tc.ok {
			t.Fatalf("CheckHead with %s: %v", tc.checksum, e)
		}
		if e := Up(ctx, p); (e == nil) != tc.ok {
			t.Fatalf("Up with %s: %v", tc.checksum, e)
		}
	}
}

// Every collation migrates; the check of the legacy schema ignores the order
// in which the database lists constraints, but still compares each one.
func TestEveryCollationMigrates(t *testing.T) {
	for _, tc := range []struct{ name, options string }{
		{"libc C", "TEMPLATE template0 ENCODING 'UTF8' LOCALE 'C'"},
		{"libc POSIX", "TEMPLATE template0 ENCODING 'UTF8' LOCALE 'POSIX'"},
		{"builtin C.UTF-8", "TEMPLATE template0 ENCODING 'UTF8' LOCALE_PROVIDER builtin BUILTIN_LOCALE 'C.UTF-8' LOCALE 'C'"},
		{"ICU en-US", "TEMPLATE template0 ENCODING 'UTF8' LOCALE_PROVIDER icu ICU_LOCALE 'en-US' LOCALE 'C'"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := testPoolWith(t, tc.options)
			if e := Up(context.Background(), p); e != nil {
				t.Fatal(e)
			}
			if e := CheckHead(context.Background(), p); e != nil {
				t.Fatal(e)
			}
		})
	}
}

// initdb --locale=C alone creates SQL_ASCII databases. Later migrations need
// UTF-8, so such a database is refused before anything is changed.
func TestOtherEncodingRefused(t *testing.T) {
	p := testPoolWith(t, "TEMPLATE template0 ENCODING 'SQL_ASCII' LOCALE 'C'")
	ctx := context.Background()
	if e := Up(ctx, p); e == nil || !strings.Contains(e.Error(), "UTF8") || !strings.Contains(e.Error(), "no upgrade was applied") {
		t.Fatalf("want an encoding error, got %v", e)
	}
	var tables int
	if e := p.QueryRow(ctx, "SELECT count(*) FROM pg_tables WHERE schemaname IN ('public','sc_control')").Scan(&tables); e != nil || tables != 0 {
		t.Fatalf("refused migration left %d tables (%v)", tables, e)
	}
}

// Ignoring the order must not hide a constraint that really differs.
func TestChangedLegacyConstraintRefused(t *testing.T) {
	p := testPool(t)
	ctx := context.Background()
	tx, e := p.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback(ctx)
	if e = legacy.Install(ctx, tx); e != nil {
		t.Fatal(e)
	}
	if _, e = tx.Exec(ctx, "ALTER TABLE contacts ADD CHECK (id <> '')"); e != nil {
		t.Fatal(e)
	}
	if e = tx.Commit(ctx); e != nil {
		t.Fatal(e)
	}
	if e = Up(ctx, p); e == nil || !strings.Contains(e.Error(), "legacy identity schema mismatch") {
		t.Fatalf("want a schema mismatch, got %v", e)
	}
}
