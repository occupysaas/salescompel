package credentials

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/credkeys"
	"salescompel/internal/migration"
)

// TestSecretFormatting: no fmt verb prints a secret's value, alone or inside
// a NamedInput.
func TestSecretFormatting(t *testing.T) {
	t.Parallel()
	s := Secret{Name: "Password", Value: marker}
	in := NamedInput{Tenant: "t", Secrets: []Secret{s}}
	for _, verb := range []string{"%v", "%+v", "%#v", "%s"} {
		if strings.Contains(fmt.Sprintf(verb, s), marker) || strings.Contains(fmt.Sprintf(verb, in), marker) {
			t.Errorf("%s prints the value", verb)
		}
	}
}

// storeRing is a ring with one fixed test key; it seals test markers only.
func storeRing(t *testing.T) *credkeys.Ring {
	t.Helper()
	r, err := credkeys.Parse("t1:"+base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32)), "TEST_KEYS")
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// storeTenant migrates the test database and adds a tenant.
func storeTenant(t *testing.T) (*pgxpool.Pool, string) {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Fatal("TEST_DATABASE_URL required")
	}
	ctx := context.Background()
	p, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	if err = migration.Up(ctx, p); err != nil {
		t.Fatal(err)
	}
	tenant := fmt.Sprintf("cred%d", time.Now().UnixNano())
	if _, err = p.Exec(ctx, "insert into tenants(id) values($1)", tenant); err != nil {
		t.Fatal(err)
	}
	return p, tenant
}

// inTenant runs fn in a transaction scoped to tenant and rolls it back.
func inTenant(t *testing.T, p *pgxpool.Pool, tenant string, fn func(context.Context, pgx.Tx)) {
	t.Helper()
	ctx := context.Background()
	tx, err := p.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "select set_config('salescompel.tenant_id',$1,true)", tenant); err != nil {
		t.Fatal(err)
	}
	fn(ctx, tx)
}

const legacyBody = `<label>L</label><namedCredentialType>Legacy</namedCredentialType><endpoint>https://legacy.example.com</endpoint>` +
	`<principalType>NamedUser</principalType><protocol>Password</protocol><username>svc</username>`

// TestSecretStore: a legacy password is stored sealed and opens to the
// marker; an owner that is not Legacy is refused; a failed write passes on
// neither the database error nor the row it quotes.
func TestSecretStore(t *testing.T) {
	p, tenant := storeTenant(t)
	ring := storeRing(t)
	legacy, secrets, _, err := ParseNamedCredential("Leg", tree(t, nc(legacyBody+"<password>"+marker+"</password>")))
	if err != nil || len(secrets) != 1 {
		t.Fatal(err, len(secrets))
	}
	in := NamedInput{Tenant: tenant, User: "005000000000001AAA", Credential: legacy, Secrets: secrets, Keys: ring}
	t.Run("sealed", func(t *testing.T) {
		inTenant(t, p, tenant, func(ctx context.Context, tx pgx.Tx) {
			r, err := SaveNamed(ctx, tx, in)
			if err != nil || !r.Created || !r.Changed || r.SecretsWritten != 1 {
				t.Fatal(err, r.Created, r.Changed, r.SecretsWritten)
			}
			var ciphertext []byte
			if err := tx.QueryRow(ctx, "select ciphertext from sc_setup.credential_secrets where tenant_id=$1 and named_credential_id=$2", tenant, r.ID).Scan(&ciphertext); err != nil {
				t.Fatal(err)
			}
			if bytes.Contains(ciphertext, []byte(marker)) {
				t.Fatal("marker found in the ciphertext")
			}
			got, found, err := ReadSecret(ctx, tx, ring, credkeys.Owner{Tenant: tenant, Kind: credkeys.OwnerNamedCredential, ID: r.ID, Name: "Password"})
			if err != nil || !found || string(got) != marker {
				t.Fatalf("open: found %v, equal %v, %v", found, string(got) == marker, err)
			}
			// The same value again is no change and no write.
			again, err := SaveNamed(ctx, tx, in)
			if err != nil || again.ID != r.ID || again.Changed || again.SecretsWritten != 0 {
				t.Fatal(err, again.Changed, again.SecretsWritten)
			}
			noKeys := in
			noKeys.Keys = nil
			if _, err := SaveNamed(ctx, tx, noKeys); !errors.Is(err, credkeys.ErrNoKey) {
				t.Fatal(err)
			}
		})
	})
	t.Run("owner", func(t *testing.T) {
		inTenant(t, p, tenant, func(ctx context.Context, tx pgx.Tx) {
			ext, _, err := ParseExternalCredential("Ext", tree(t, ec(`<label>E</label><authenticationProtocol>NoAuthentication</authenticationProtocol>`)))
			if err != nil {
				t.Fatal(err)
			}
			e, err := SaveExternal(ctx, tx, tenant, ext)
			if err != nil {
				t.Fatal(err)
			}
			api, _, _, err := ParseNamedCredential("Api", tree(t, nc(secured+urlAndAuth)))
			if err != nil {
				t.Fatal(err)
			}
			a, err := SaveNamed(ctx, tx, NamedInput{Tenant: tenant, Credential: api, ExternalID: e.ID})
			if err != nil {
				t.Fatal(err)
			}
			for _, o := range []credkeys.Owner{
				{Tenant: tenant, Kind: credkeys.OwnerNamedCredential, ID: a.ID, Name: "Password"},
				{Tenant: tenant, Kind: credkeys.OwnerPrincipal, ID: "0pu000000000000AAA", Name: "Password"},
			} {
				if _, err := PutSecret(ctx, tx, ring, o, "", []byte(marker)); !errors.Is(err, ErrSecretOwner) {
					t.Fatalf("%s owner: %v", o.Kind, err)
				}
			}
		})
	})
	t.Run("failed write", func(t *testing.T) {
		inTenant(t, p, tenant, func(ctx context.Context, tx pgx.Tx) {
			plain := in
			plain.Secrets = nil
			r, err := SaveNamed(ctx, tx, plain)
			if err != nil {
				t.Fatal(err)
			}
			// Too short for the CHECK, so the error's detail would quote the row.
			short := []byte(marker[:15])
			err = writeSealed(ctx, tx, credkeys.Owner{Tenant: tenant, Kind: credkeys.OwnerNamedCredential, ID: r.ID, Name: "Password"}, "", "",
				credkeys.Sealed{KeyID: "t1", Nonce: make([]byte, 12), Ciphertext: short})
			if err == nil {
				t.Fatal("the write passed")
			}
			var pg *pgconn.PgError
			text := err.Error()
			quoted := strings.Contains(text, string(short)) || strings.Contains(text, hex.EncodeToString(short))
			if errors.As(err, &pg) || quoted || !strings.Contains(text, "23514") {
				t.Fatalf("database error passed on %v, row quoted %v, code named %v", errors.As(err, &pg), quoted, strings.Contains(text, "23514"))
			}
		})
	})
}
