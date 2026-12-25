package credentials

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"os"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/credkeys"
)

// rotateRing builds a ring from ids; each id's key is 32 bytes of a value
// derived from its first letter, so the same id is the same key in every
// ring.
func rotateRing(t *testing.T, ids ...string) *credkeys.Ring {
	t.Helper()
	list := ""
	for i, id := range ids {
		if i > 0 {
			list += ","
		}
		list += id + ":" + base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{id[0]}, 32))
	}
	r, err := credkeys.Parse(list, "TEST_KEYS")
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// legacySecret commits a legacy Named Credential called name whose password
// is value, sealed with ring's first key, and returns its secret's owner.
func legacySecret(t *testing.T, p *pgxpool.Pool, tenant, name, value string, ring *credkeys.Ring) credkeys.Owner {
	t.Helper()
	cred, secrets, _, err := ParseNamedCredential(name, tree(t, nc(legacyBody+"<password>"+value+"</password>")))
	if err != nil || len(secrets) != 1 {
		t.Fatal(err, len(secrets))
	}
	var id string
	err = scopedTx(context.Background(), p, tenant, func(tx pgx.Tx) error {
		r, err := SaveNamed(context.Background(), tx, NamedInput{Tenant: tenant, Credential: cred, Secrets: secrets, Keys: ring})
		id = r.ID
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return credkeys.Owner{Tenant: tenant, Kind: credkeys.OwnerNamedCredential, ID: id, Name: "Password"}
}

// principalSecret commits an External Credential with one principal whose
// Password is value, sealed with ring's first key, and returns its owner.
func principalSecret(t *testing.T, p *pgxpool.Pool, tenant, value string, ring *credkeys.Ring) credkeys.Owner {
	t.Helper()
	ext, _, err := ParseExternalCredential("Ext", tree(t, ec(`<label>Ext</label><authenticationProtocol>Custom</authenticationProtocol>`+
		eparam("NamedPrincipal", "Main", "", "<sequenceNumber>1</sequenceNumber>"))))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	o := credkeys.Owner{Tenant: tenant, Kind: credkeys.OwnerPrincipal, Name: "Password"}
	err = scopedTx(ctx, p, tenant, func(tx pgx.Tx) error {
		e, err := SaveExternal(ctx, tx, tenant, ext)
		if err != nil {
			return err
		}
		if err = tx.QueryRow(ctx, "select id from sc_setup.external_credential_principals where tenant_id=$1 and credential_id=$2", tenant, e.ID).Scan(&o.ID); err != nil {
			return err
		}
		_, err = PutSecret(ctx, tx, ring, o, "", []byte(value))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return o
}

// ownerPool connects as the test login and drops to salescompel_owner, which
// forced row-level security binds: a rotation that did not scope its
// transactions to the tenant would see no secrets there.
func ownerPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	cfg, err := pgxpool.ParseConfig(os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	cfg.AfterConnect = func(ctx context.Context, c *pgx.Conn) error {
		_, err := c.Exec(ctx, "SET ROLE salescompel_owner")
		return err
	}
	p, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	var bypass bool
	if err := p.QueryRow(context.Background(), "select rolsuper or rolbypassrls from pg_roles where rolname=current_user").Scan(&bypass); err != nil || bypass {
		t.Fatalf("owner pool bypasses row-level security %v, %v", bypass, err)
	}
	return p
}

// opens reports whether o's secret is sealed with key id and opens with ring
// to want. It never prints the value.
func opens(t *testing.T, p *pgxpool.Pool, ring *credkeys.Ring, o credkeys.Owner, keyID, want string) {
	t.Helper()
	err := scopedTx(context.Background(), p, o.Tenant, func(tx pgx.Tx) error {
		_, sealed, found, err := readSealed(context.Background(), tx, o)
		if err != nil || !found {
			t.Errorf("%s: found %v, %v", o.ID, found, err)
			return nil
		}
		if sealed.KeyID != keyID {
			t.Errorf("%s: key %s, want %s", o.ID, sealed.KeyID, keyID)
		}
		got, err := ring.Open(o, sealed)
		if err != nil || string(got) != want {
			t.Errorf("%s: opens to the expected value %v, %v", o.ID, string(got) == want, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// TestRotateKeys: secrets of two tenants under two old keys, of a legacy
// Named Credential and of a principal, end under the first key and open with
// it alone, rotated as salescompel_owner under forced row-level security; batches of one row each re-seal every
// row; the report counts per key id over both tenants; a second run finds
// nothing; a row under a key the ring lacks is left, counted, and makes the
// run incomplete.
func TestRotateKeys(t *testing.T) {
	p, a := storeTenant(t)
	_, b := storeTenant(t)
	ctx := context.Background()
	owners := []credkeys.Owner{
		legacySecret(t, p, a, "One", marker+"1", rotateRing(t, "old1")),
		legacySecret(t, p, a, "Two", marker+"2", rotateRing(t, "old2")),
		legacySecret(t, p, b, "One", marker+"3", rotateRing(t, "old1")),
		principalSecret(t, p, a, marker+"4", rotateRing(t, "old2")),
	}
	ring := rotateRing(t, "new", "old1", "old2")
	owner := ownerPool(t)
	t.Run("listing", func(t *testing.T) {
		all, err := listTenants(ctx, owner)
		if err != nil || !slices.Contains(all, a) || !slices.Contains(all, b) {
			t.Fatalf("both tenants listed: %v, %v", slices.Contains(all, a) && slices.Contains(all, b), err)
		}
	})
	batches := 0
	rep, err := RotateKeys(ctx, owner, ring, Rotation{Batch: 1, only: []string{a, b}, beforeUpdate: func(context.Context, string) { batches++ }})
	if err != nil || !rep.Counted || rep.Resealed != 4 || rep.Changed != 0 || rep.Unreadable != 0 {
		t.Fatal(err, rep.Counted, rep.Resealed, rep.Changed, rep.Unreadable)
	}
	if batches != 4 {
		t.Errorf("%d batches with rows, want 4", batches)
	}
	if len(rep.Keys) != 1 || rep.Keys["new"] != 4 {
		t.Errorf("counts %v", rep.Keys)
	}
	newOnly := rotateRing(t, "new")
	for i, o := range owners {
		opens(t, p, newOnly, o, "new", marker+string(rune('1'+i)))
	}
	again, err := RotateKeys(ctx, owner, ring, Rotation{only: []string{a, b}})
	if err != nil || again.Resealed != 0 || again.Keys["new"] != 4 {
		t.Fatal(err, again.Resealed, again.Keys)
	}

	lost := legacySecret(t, p, b, "Lost", marker+"5", rotateRing(t, "gone"))
	rep, err = RotateKeys(ctx, owner, ring, Rotation{only: []string{a, b}})
	if !errors.Is(err, ErrRotateIncomplete) || rep.Unreadable != 1 || rep.Resealed != 0 || rep.Keys["gone"] != 1 || rep.Keys["new"] != 4 {
		t.Fatal(err, rep.Unreadable, rep.Resealed, rep.Keys)
	}
	opens(t, p, rotateRing(t, "gone"), lost, "gone", marker+"5")
}

// TestRotateKeepsConcurrentWrite (Review Focus 7): a secret written between
// the rotation's read and its update keeps the new value; the other row of
// the batch is re-sealed.
func TestRotateKeepsConcurrentWrite(t *testing.T) {
	p, tenant := storeTenant(t)
	ctx := context.Background()
	old := rotateRing(t, "old1")
	kept := legacySecret(t, p, tenant, "Kept", marker+"k", old)
	moved := legacySecret(t, p, tenant, "Moved", marker+"m", old)
	ring := rotateRing(t, "new", "old1")
	hook := func(ctx context.Context, tenant string) {
		// Another connection, committed before the rotation updates.
		err := scopedTx(ctx, p, tenant, func(tx pgx.Tx) error {
			_, err := PutSecret(ctx, tx, old, kept, "", []byte(marker+"written"))
			return err
		})
		if err != nil {
			t.Error(err)
		}
	}
	rep, err := RotateKeys(ctx, p, ring, Rotation{only: []string{tenant}, beforeUpdate: hook})
	// The concurrent write sealed with old1, so that row is still under it.
	if !errors.Is(err, ErrRotateIncomplete) || rep.Resealed != 1 || rep.Changed != 1 || rep.Keys["old1"] != 1 || rep.Keys["new"] != 1 {
		t.Fatal(err, rep.Resealed, rep.Changed, rep.Keys)
	}
	opens(t, p, ring, kept, "old1", marker+"written")
	opens(t, p, ring, moved, "new", marker+"m")
	rep, err = RotateKeys(ctx, p, ring, Rotation{only: []string{tenant}})
	if err != nil || rep.Resealed != 1 {
		t.Fatal(err, rep.Resealed)
	}
	opens(t, p, ring, kept, "new", marker+"written")
}

// TestRotateNoKey: without a key the rotation is refused before it reads.
func TestRotateNoKey(t *testing.T) {
	t.Parallel()
	if _, err := RotateKeys(context.Background(), nil, nil, Rotation{}); !errors.Is(err, credkeys.ErrNoKey) {
		t.Fatal(err)
	}
}
