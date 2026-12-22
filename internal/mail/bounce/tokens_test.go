package bounce

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/migration"
)

// begin is a transaction with the server's own rights, scoped to a new tenant
// whose bounce key is testKey; it is rolled back when the test ends.
func begin(t *testing.T, tenant string) pgx.Tx {
	t.Helper()
	ctx := t.Context()
	p, err := pgxpool.New(ctx, os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	if err := migration.Up(ctx, p); err != nil {
		t.Fatal(err)
	}
	tx, err := p.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
	exec(t, tx, "INSERT INTO public.tenants(id) VALUES($1)", tenant)
	exec(t, tx, "SELECT set_config('salescompel.tenant_id',$1,true)", tenant)
	exec(t, tx, "SET LOCAL ROLE salescompel_records")
	exec(t, tx, "INSERT INTO sc_flow.email_settings(tenant_id,access_level,bounce_key) VALUES($1,'all',$2)", tenant, testKey)
	return tx
}

func exec(t *testing.T, tx pgx.Tx, sql string, args ...any) {
	t.Helper()
	if _, err := tx.Exec(t.Context(), sql, args...); err != nil {
		t.Fatal(sql, err)
	}
}

func TestMintStoresOnlyHash(t *testing.T) {
	const tenant = "bounce-mint"
	tx := begin(t, tenant)
	b := mustBase(t, "bounces@example.com")
	seen := map[string]bool{}
	for range 3 {
		from, err := b.Mint(t.Context(), tx, tenant, Target{Address: "to@example.com", PersonID: "003000000000001AAA", EmailMessageID: "02s000000000001AAA"})
		if err != nil {
			t.Fatal(err)
		}
		key, token, ok := b.Parse(from)
		if !ok || key != testKey || seen[token] {
			t.Fatalf("parsed %v, key %v, seen %v", ok, key == testKey, seen[token])
		}
		seen[token] = true
		sum := sha256.Sum256([]byte(token))
		var row, person, message, address string
		var unused bool
		err = tx.QueryRow(t.Context(), `SELECT row_to_json(x)::text,person_id,email_message_id,address,bounced_at IS NULL
 FROM sc_flow.email_bounce_tokens x WHERE tenant_id=$1 AND token_hash=$2`, tenant, sum[:]).Scan(&row, &person, &message, &address, &unused)
		if err != nil {
			t.Fatal(err)
		}
		if person != "003000000000001AAA" || message != "02s000000000001AAA" || address != "to@example.com" || !unused {
			t.Fatalf("person %q, message %q, right address %v, unused %v", person, message, address == "to@example.com", unused)
		}
		if strings.Contains(row, token) || strings.Contains(row, hex.EncodeToString([]byte(token))) {
			t.Fatal("the row holds the token")
		}
	}
}

func TestMintNothingToTrack(t *testing.T) {
	const tenant = "bounce-mint-none"
	tx := begin(t, tenant)
	b := mustBase(t, "bounces@example.com")
	for name, mint := range map[string]func() (string, error){
		"no bounce address": func() (string, error) {
			return Base{}.Mint(t.Context(), tx, tenant, Target{Address: "to@example.com", PersonID: "p"})
		},
		"no recipient": func() (string, error) { return b.Mint(t.Context(), tx, tenant, Target{PersonID: "p"}) },
		"nothing to mark": func() (string, error) {
			return b.Mint(t.Context(), tx, tenant, Target{Address: "to@example.com"})
		},
	} {
		if from, err := mint(); from != "" || err != nil {
			t.Errorf("%s: tagged %v, %v", name, from != "", err)
		}
	}
	var n int
	if err := tx.QueryRow(t.Context(), "SELECT count(*) FROM sc_flow.email_bounce_tokens").Scan(&n); err != nil || n != 0 {
		t.Fatal(n, err)
	}
	exec(t, tx, "DELETE FROM sc_flow.email_settings WHERE tenant_id=$1", tenant)
	if from, err := b.Mint(t.Context(), tx, tenant, Target{Address: "to@example.com", PersonID: "p"}); from != "" || err == nil {
		t.Fatalf("no settings: tagged %v, %v", from != "", err)
	}
}
