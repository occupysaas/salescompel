package platform

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"salescompel/internal/callout"
	"salescompel/internal/credentials"
	"salescompel/internal/credkeys"
	"salescompel/internal/recordid"
)

// Callout credential rows. Primary keys include the tenant, so both tenants
// of a test use the same ids and names: only the tenant keeps them apart.
const (
	callExternalID = "0pt000000000011AAA"
	callFirstID    = "0pu000000000011AAA" // sequence 1
	callSecondID   = "0pu000000000012AAA" // sequence 2
	callNamedID    = "0XA000000000011AAA"
	callLegacyID   = "0XA000000000012AAA"
)

// seedCallout writes, for tenant, a Basic External Credential CallExt with
// two principals granted to the System Administrator profile, the
// SecuredEndpoint CallApi over it, the Legacy CallLegacy, and their sealed
// secrets holding marker. It returns an administrator's and a standard
// user's ids.
func seedCallout(t *testing.T, s *Store, ring *credkeys.Ring, tenant, marker string) (admin, plain string) {
	t.Helper()
	ctx := context.Background()
	err := scopedTx(s.pool, tenant, func(tx pgx.Tx) error {
		for _, u := range []struct {
			id      *string
			profile string
		}{{&admin, "System Administrator"}, {&plain, "Standard User"}} {
			id, err := recordid.New("005")
			if err != nil {
				return err
			}
			*u.id = id
			login := strings.ToLower(id) + "@callout." + tenant + ".example.com"
			if _, err = tx.Exec(ctx, `INSERT INTO public.users(id,tenant_id,username,username_canonical,password_hash,role)
 VALUES($1,$2,$3::text,lower($3::text),'','restricted')`, id, tenant, login); err != nil {
				return err
			}
			if _, err = tx.Exec(ctx, `INSERT INTO sc_setup.users(id,tenant_id,username,username_canonical,last_name,alias,email,profile_id,time_zone_sid_key,
 locale_sid_key,language_locale_key,email_encoding_key) SELECT $1,$2,$3,$3,'Example','example',$3,id,'UTC','en_US','en_US','UTF-8'
 FROM sc_setup.profiles WHERE tenant_id=$2 AND name=$4`, id, tenant, login, u.profile); err != nil {
				return err
			}
		}
		var set string
		if err := tx.QueryRow(ctx, "SELECT permission_set_id FROM sc_setup.profiles WHERE tenant_id=$1 AND name='System Administrator'", tenant).Scan(&set); err != nil {
			return err
		}
		for _, q := range []struct {
			sql  string
			args []any
		}{
			{"INSERT INTO sc_setup.external_credentials(id,tenant_id,name,label,protocol) VALUES($1,$2,'CallExt','CallExt','Basic')", []any{callExternalID, tenant}},
			{"INSERT INTO sc_setup.external_credential_parameters(tenant_id,credential_id,type,name,value) VALUES($1,$2,'AuthParameter','Scope','read')", []any{tenant, callExternalID}},
			{"INSERT INTO sc_setup.external_credential_principals(id,tenant_id,credential_id,name,sequence_number) VALUES($1,$2,$3,'Second',2),($4,$2,$3,'First',1)",
				[]any{callSecondID, tenant, callExternalID, callFirstID}},
			{"INSERT INTO sc_setup.external_credential_principal_access(tenant_id,principal_id,permission_set_id) VALUES($1,$2,$4),($1,$3,$4)",
				[]any{tenant, callFirstID, callSecondID, set}},
			{"INSERT INTO sc_setup.named_credentials(id,tenant_id,name,label,kind,url,external_credential_id) VALUES($1,$2,'CallApi','CallApi','SecuredEndpoint','https://api.example.com/v1',$3)",
				[]any{callNamedID, tenant, callExternalID}},
			{"INSERT INTO sc_setup.named_credential_headers(tenant_id,credential_id,name,value,sequence_number) VALUES($1,$2,'X-A','{!$Credential.CallExt.Scope}',1)",
				[]any{tenant, callNamedID}},
			{"INSERT INTO sc_setup.named_credentials(id,tenant_id,name,label,kind,url,principal_type,protocol,username) VALUES($1,$2,'CallLegacy','CallLegacy','Legacy','https://legacy.example.com','NamedUser','Password','svc')",
				[]any{callLegacyID, tenant}},
		} {
			if _, err := tx.Exec(ctx, q.sql, q.args...); err != nil {
				return err
			}
		}
		for _, sv := range []struct {
			kind     credkeys.OwnerKind
			id, name string
			value    string
		}{
			{credkeys.OwnerPrincipal, callFirstID, "Username", "first-user"},
			{credkeys.OwnerPrincipal, callFirstID, "Password", "first-" + marker},
			{credkeys.OwnerPrincipal, callSecondID, "Password", "second-" + marker},
			{credkeys.OwnerNamedCredential, callLegacyID, "Password", "legacy-" + marker},
		} {
			o := credkeys.Owner{Tenant: tenant, Kind: sv.kind, ID: sv.id, Name: sv.name}
			if _, err := credentials.PutSecret(ctx, tx, ring, o, "", []byte(sv.value)); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return admin, plain
}

// secretHolds reports whether a secret of ld holds marker.
func secretHolds(ld *callout.Loaded, marker string) bool {
	if ld == nil {
		return false
	}
	for _, s := range ld.Secrets {
		if bytes.Contains(s.Value, []byte(marker)) {
			return true
		}
	}
	return false
}

// TestCalloutSource: the source returns the user's lowest-sequence principal
// and its opened secrets, nothing for a user without access, and never a
// row or secret of another tenant; without an identity login or a key it
// fails closed (Plan 104 Task 13, Review Focus 8).
func TestCalloutSource(t *testing.T) {
	owner := testStore(t)
	a, b := principals(t, owner)
	ctx := context.Background()
	urls := limitedURLs(t)
	rt, err := OpenRuntime(ctx, StoreConfig{urls[0], urls[1]})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(rt.Close)
	ring := testCredentialKeys(t)
	rt.SetCredentialKeys(ring)
	markerA, markerB := "callout-marker-A-71", "callout-marker-B-72"
	adminA, plainA := seedCallout(t, owner, ring, a.Tenant, markerA)
	adminB, _ := seedCallout(t, owner, ring, b.Tenant, markerB)
	src := calloutSource{s: rt}

	t.Run("principal and secrets", func(t *testing.T) {
		ld, err := src.Load(ctx, a.Tenant, adminA, "callapi")
		if err != nil || ld == nil {
			t.Fatalf("load: %v", err)
		}
		nc := ld.Named
		if nc.ID != callNamedID || nc.Kind != credentials.SecuredEndpoint || nc.CalloutStatus != "Enabled" || !nc.GenerateAuthorizationHeader ||
			nc.Revision != 1 || len(nc.Headers) != 1 || nc.Headers[0].Name != "X-A" || nc.URL != "https://api.example.com/v1" {
			t.Errorf("named credential %+v", nc)
		}
		if ld.External == nil || ld.External.ID != callExternalID || ld.External.Protocol != "Basic" || len(ld.External.Parameters) != 1 ||
			ld.External.Parameters[0].Name != "Scope" {
			t.Fatalf("external credential %+v", ld.External)
		}
		if ld.Principal == nil || ld.Principal.ID != callFirstID {
			t.Fatalf("principal %+v, want the first", ld.Principal)
		}
		names := map[string]bool{}
		for _, s := range ld.Secrets {
			names[s.Name] = true
			if s.ChangedAt.IsZero() || s.ID == "" {
				t.Errorf("secret %s without its id or change time", s.Name)
			}
		}
		if len(ld.Secrets) != 2 || !names["Username"] || !names["Password"] {
			t.Errorf("secret names %v", names)
		}
		if !secretHolds(ld, "first-"+markerA) || secretHolds(ld, "second-") || secretHolds(ld, markerB) {
			t.Error("the secrets are not exactly the first principal's of tenant a")
		}
		ld.Clear()
		if secretHolds(ld, markerA) || secretHolds(ld, "first-user") {
			t.Error("Clear left a secret")
		}
	})

	t.Run("side pool", func(t *testing.T) {
		// TestCalloutSourceSidePool: the records read runs on the small callout
		// pool; neither the Store's own pool, which requests use, nor the
		// reservations' side pool is acquired.
		before := rt.pool.Stat().AcquireCount()
		ld, err := src.Load(ctx, a.Tenant, adminA, "CallApi")
		if err != nil || ld == nil || ld.Principal == nil {
			t.Fatalf("load: %v", err)
		}
		ld.Clear()
		if n := rt.pool.Stat().AcquireCount() - before; n != 0 {
			t.Errorf("the request pool was acquired %d times, want 0", n)
		}
		rt.sidePool.mu.Lock()
		reserve, own := rt.sidePool.pool, rt.sidePool.callout
		rt.sidePool.mu.Unlock()
		if own == nil || own.Stat().AcquireCount() == 0 {
			t.Error("the callout pool was not used")
		}
		if reserve != nil && reserve.Stat().AcquireCount() != 0 {
			t.Error("the reservations' side pool was used")
		}
	})

	t.Run("no access", func(t *testing.T) {
		ld, err := src.Load(ctx, a.Tenant, plainA, "CallApi")
		if err != nil || ld == nil || ld.External == nil {
			t.Fatalf("load: %v", err)
		}
		if ld.Principal != nil || len(ld.Secrets) != 0 {
			t.Errorf("a user without access got principal %+v and %d secrets", ld.Principal, len(ld.Secrets))
		}
	})

	t.Run("legacy and missing", func(t *testing.T) {
		ld, err := src.Load(ctx, a.Tenant, "", "CallLegacy")
		if err != nil || ld == nil {
			t.Fatalf("load: %v", err)
		}
		if ld.Named.Kind != credentials.Legacy || ld.Named.Username != "svc" || ld.Named.Protocol != "Password" || ld.External != nil || ld.Principal != nil {
			t.Errorf("legacy credential %+v", ld.Named)
		}
		if len(ld.Secrets) != 1 || ld.Secrets[0].Name != "Password" || !secretHolds(ld, "legacy-"+markerA) || secretHolds(ld, markerB) {
			t.Error("the legacy secret is not tenant a's password")
		}
		if ld, err := src.Load(ctx, a.Tenant, adminA, "Missing"); ld != nil || err != nil {
			t.Errorf("missing credential: %v %v", ld != nil, err)
		}
	})

	t.Run("disabled", func(t *testing.T) {
		// A credential that cannot run loads without its secrets.
		setStatus := func(status string) {
			t.Helper()
			if err := scopedTx(owner.pool, a.Tenant, func(tx pgx.Tx) error {
				_, err := tx.Exec(ctx, "UPDATE sc_setup.named_credentials SET callout_status=$3 WHERE tenant_id=$1 AND id=$2", a.Tenant, callLegacyID, status)
				return err
			}); err != nil {
				t.Fatal(err)
			}
		}
		setStatus("Disabled")
		t.Cleanup(func() { setStatus("Enabled") })
		ld, err := src.Load(ctx, a.Tenant, "", "CallLegacy")
		if err != nil || ld == nil {
			t.Fatalf("load: %v", err)
		}
		if ld.Named.CalloutStatus != "Disabled" || len(ld.Secrets) != 0 {
			t.Errorf("disabled credential: status %s, %d secrets; want Disabled and none", ld.Named.CalloutStatus, len(ld.Secrets))
		}
	})

	t.Run("cross tenant", func(t *testing.T) {
		// Tenant a's user under tenant b: b's credential, no principal, no secret.
		ld, err := src.Load(ctx, b.Tenant, adminA, "CallApi")
		if err != nil || ld == nil {
			t.Fatalf("load: %v", err)
		}
		if ld.Principal != nil || len(ld.Secrets) != 0 || secretHolds(ld, markerA) {
			t.Error("tenant a's user found a principal or secret under tenant b")
		}
		// Each tenant's own user sees only its own tenant's secrets.
		for _, c := range []struct{ tenant, user, own, other string }{{a.Tenant, adminA, markerA, markerB}, {b.Tenant, adminB, markerB, markerA}} {
			ld, err := src.Load(ctx, c.tenant, c.user, "CallApi")
			if err != nil || ld == nil || ld.Principal == nil || ld.Principal.ID != callFirstID {
				t.Fatalf("own tenant: %v", err)
			}
			if !secretHolds(ld, c.own) || secretHolds(ld, c.other) {
				t.Error("a tenant's load did not return exactly its own secrets")
			}
			ld.Clear()
		}
		if ld, err := src.Load(ctx, a.Tenant, adminB, "CallApi"); err != nil || ld == nil || ld.Principal != nil || len(ld.Secrets) != 0 {
			t.Errorf("tenant b's user under tenant a: %v", err)
		}
	})

	t.Run("no identity login", func(t *testing.T) {
		// The bulk worker's store holds the records login alone; given the
		// keys, it still opens no secret (the scheduler worker's has an
		// identity login since D105-11).
		recordsOnly, err := OpenBulkWorker(ctx, urls[0], 1)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(recordsOnly.Close)
		recordsOnly.SetCredentialKeys(ring)
		ld, err := calloutSource{s: recordsOnly}.Load(ctx, a.Tenant, adminA, "CallApi")
		if ld != nil || !errors.Is(err, errNoIdentityPool) {
			t.Errorf("store without an identity login: loaded %v, %v", ld != nil, err)
		}
	})

	t.Run("no key", func(t *testing.T) {
		keyless, err := OpenRuntime(ctx, StoreConfig{urls[0], urls[1]})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(keyless.Close)
		for _, name := range []string{"CallApi", "CallLegacy"} {
			ld, err := calloutSource{s: keyless}.Load(ctx, a.Tenant, adminA, name)
			if ld != nil || !errors.Is(err, credkeys.ErrNoKey) || !strings.Contains(err.Error(), credkeys.EnvKeys) {
				t.Errorf("%s without a key: loaded %v, %v", name, ld != nil, err)
			}
			if err != nil && (strings.Contains(err.Error(), markerA) || strings.Contains(err.Error(), markerB)) {
				t.Errorf("%s: a secret is in the error text", name)
			}
		}
		// A user without a principal needs no key.
		if ld, err := (calloutSource{s: keyless}).Load(ctx, a.Tenant, plainA, "CallApi"); err != nil || ld == nil || ld.Principal != nil {
			t.Errorf("no principal without a key: %v", err)
		}
	})
}
