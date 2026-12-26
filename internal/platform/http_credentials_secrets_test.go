package platform

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"salescompel/internal/credentials"
	"salescompel/internal/credkeys"
)

const p1Secrets = "externalCredentials/SetupExt/principals/P1/secrets"

// principalID is the row id of the principal name of SetupExt.
func (c *credFixture) principalID(name string) string {
	c.t.Helper()
	var id string
	if err := scopedTx(c.f.s.pool, c.f.tenant, func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), `SELECT p.id FROM sc_setup.external_credential_principals p JOIN sc_setup.external_credentials e
 ON (e.tenant_id,e.id)=(p.tenant_id,p.credential_id) WHERE p.tenant_id=$1 AND e.name='SetupExt' AND p.name=$2`, c.f.tenant, name).Scan(&id)
	}); err != nil {
		c.t.Fatal(err)
	}
	return id
}

// TestCredentialSetupSecrets: set, replace and clear a principal's secrets
// and a legacy password; refused names and values write nothing; leaving
// Legacy Password needs the confirmation and clears the password.
func TestCredentialSetupSecrets(t *testing.T) {
	c := newCredFixture(t)
	c.want("POST", "externalCredentials", fmt.Sprintf(setupExtBasic, ""), 201)
	c.want("POST", "namedCredentials", fmt.Sprintf(setupLegacy, "Password", ""), 201)
	t.Run("principal", func(t *testing.T) {
		view := c.want("PATCH", p1Secrets, `{"Username":"u-`+credMarker+`1","Password":"p-`+credMarker+`1"}`, 200)
		p1 := principalOf(view, "P1")
		if !secretSet(p1["secrets"], "Username") || !secretSet(p1["secrets"], "Password") || credObj(view)["revision"] != float64(2) {
			t.Fatalf("after set: Username %v, Password %v, revision %v", secretSet(p1["secrets"], "Username"), secretSet(p1["secrets"], "Password"), credObj(view)["revision"])
		}
		c.want("PATCH", p1Secrets, `{"password":"p-`+credMarker+`2"}`, 200)
		var same bool
		owner := credkeys.Owner{Tenant: c.f.tenant, Kind: credkeys.OwnerPrincipal, ID: c.principalID("P1"), Name: "Password"}
		if err := scopedTx(c.f.s.pool, c.f.tenant, func(tx pgx.Tx) error {
			value, found, err := credentials.ReadSecret(context.Background(), tx, c.ring, owner)
			same = found && bytes.Equal(value, []byte("p-"+credMarker+"2"))
			clear(value)
			return err
		}); err != nil {
			t.Fatal("reading the secret failed")
		}
		if !same {
			t.Errorf("the stored Password is the replacing value: %v", same)
		}
		view = c.want("PATCH", p1Secrets, `{"Password":null}`, 200)
		p1 = principalOf(view, "P1")
		if secretSet(p1["secrets"], "Password") || !secretSet(p1["secrets"], "Username") {
			t.Errorf("after clear: Password %v, Username %v; want false and true", secretSet(p1["secrets"], "Password"), secretSet(p1["secrets"], "Username"))
		}
		revision := credObj(view)["revision"]
		for _, body := range []string{`{"Token":"t-` + credMarker + `3"}`, `{"Username":""}`, `{}`, `{"Password":"a","PASSWORD":"b"}`} {
			c.wantError("PATCH", p1Secrets, body, 400, "FIELD_INTEGRITY_EXCEPTION")
		}
		view = c.want("GET", "externalCredentials/SetupExt", "", 200)
		if credObj(view)["revision"] != revision || len(credList(principalOf(view, "P1")["secrets"])) != 1 {
			t.Errorf("a refused write changed the credential: revision %v, want %v", credObj(view)["revision"], revision)
		}
		c.wantError("PATCH", "externalCredentials/SetupExt/principals/Nobody/secrets", `{"Password":"x"}`, 404, "NOT_FOUND")
	})
	t.Run("legacy password", func(t *testing.T) {
		view := c.want("PATCH", "namedCredentials/SetupLegacy/secrets", `{"Password":"l-`+credMarker+`4"}`, 200)
		if !secretSet(credObj(view)["secrets"], "Password") {
			t.Fatal("the legacy password is not set")
		}
		msg := c.wantError("PATCH", "namedCredentials/SetupLegacy", fmt.Sprintf(setupLegacy, "NoAuthentication", ""), 400, "FIELD_INTEGRITY_EXCEPTION")
		if msg != msgClearPassword {
			t.Errorf("message %q", msg)
		}
		if !secretSet(credObj(c.want("GET", "namedCredentials/SetupLegacy", "", 200))["secrets"], "Password") {
			t.Error("a refused change cleared the password")
		}
		view = c.want("PATCH", "namedCredentials/SetupLegacy", fmt.Sprintf(setupLegacy, "NoAuthentication", `,"confirmProtocolChange":true`), 200)
		if credObj(view)["protocol"] != "NoAuthentication" || len(credList(credObj(view)["secrets"])) != 0 {
			t.Errorf("confirmed change: protocol %v, %d secrets", credObj(view)["protocol"], len(credList(credObj(view)["secrets"])))
		}
		if n := c.count("SELECT count(*) FROM sc_setup.credential_secrets WHERE tenant_id=$1 AND named_credential_id IS NOT NULL"); n != 0 {
			t.Errorf("%d legacy secrets stayed", n)
		}
		// A credential that holds no password takes none.
		c.wantError("PATCH", "namedCredentials/SetupLegacy/secrets", `{"Password":"x"}`, 400, "FIELD_INTEGRITY_EXCEPTION")
	})
}

// TestCredentialSetupSecretWriteFails: without a key the write is refused
// with the variable's name, and nothing is stored.
func TestCredentialSetupSecretWriteFails(t *testing.T) {
	c := newCredFixture(t)
	c.rt.SetCredentialKeys(nil)
	c.want("POST", "externalCredentials", fmt.Sprintf(setupExtBasic, ""), 201)
	msg := c.wantError("PATCH", p1Secrets, `{"Password":"p-`+credMarker+`5"}`, 400, "FIELD_INTEGRITY_EXCEPTION")
	if !strings.Contains(msg, credkeys.EnvKeys) {
		t.Errorf("the message names %s: %v", credkeys.EnvKeys, false)
	}
	view := c.want("GET", "externalCredentials/SetupExt", "", 200)
	if secretSet(principalOf(view, "P1")["secrets"], "Password") || credObj(view)["revision"] != float64(1) {
		t.Errorf("a failed write left Password set %v or revision %v", secretSet(principalOf(view, "P1")["secrets"], "Password"), credObj(view)["revision"])
	}
	if n := c.count("SELECT count(*) FROM sc_setup.credential_secrets WHERE tenant_id=$1"); n != 0 {
		t.Errorf("%d secrets stored without a key", n)
	}
}

// TestCredentialSetupCustomParameterClash: a Custom principal secret may not
// take an AuthParameter's name, in any case.
func TestCredentialSetupCustomParameterClash(t *testing.T) {
	c := newCredFixture(t)
	c.want("POST", "externalCredentials", `{"name":"SetupExt","label":"x","protocol":"Custom","parameters":[{"type":"AuthParameter","name":"Scope","value":"read"}],"principals":[{"name":"P1"}]}`, 201)
	c.wantError("PATCH", p1Secrets, `{"scope":"s-`+credMarker+`6"}`, 400, "FIELD_INTEGRITY_EXCEPTION")
	view := c.want("PATCH", p1Secrets, `{"Token":"t-`+credMarker+`6"}`, 200)
	if secrets := credList(principalOf(view, "P1")["secrets"]); len(secrets) != 1 || !secretSet(secrets, "Token") {
		t.Errorf("Custom secrets: %d, Token set %v", len(secrets), secretSet(secrets, "Token"))
	}
}

// TestCredentialSetupProtocolChange: a protocol change needs the
// confirmation, and then clears every principal's secrets (D104-13).
func TestCredentialSetupProtocolChange(t *testing.T) {
	c := newCredFixture(t)
	basic := `{"name":"SetupExt","label":"x","protocol":"Basic","principals":[{"name":"P1","sequence":1},{"name":"P2","sequence":2}]}`
	c.want("POST", "externalCredentials", basic, 201)
	for _, p := range []string{"P1", "P2"} {
		c.want("PATCH", "externalCredentials/SetupExt/principals/"+p+"/secrets", `{"Username":"u","Password":"p-`+credMarker+p+`"}`, 200)
	}
	oauth := `{"name":"SetupExt","label":"x","protocol":"Oauth","parameters":[{"type":"AuthProtocolVariant","name":"AuthProtocolVariant","value":"ClientCredentialsClientSecret"},` +
		`{"type":"AuthProviderUrl","name":"AuthProviderUrl","value":"https://login.example.com/token"}],"principals":[{"name":"P1","sequence":1},{"name":"P2","sequence":2}]%s}`
	msg := c.wantError("PATCH", "externalCredentials/SetupExt", fmt.Sprintf(oauth, ""), 400, "FIELD_INTEGRITY_EXCEPTION")
	if msg != msgClearPrincipals {
		t.Errorf("message %q", msg)
	}
	before := c.want("GET", "externalCredentials/SetupExt", "", 200)
	for _, p := range []string{"P1", "P2"} {
		if !secretSet(principalOf(before, p)["secrets"], "Password") {
			t.Errorf("%s lost its secrets without the confirmation", p)
		}
	}
	view := c.want("PATCH", "externalCredentials/SetupExt", fmt.Sprintf(oauth, `,"confirmProtocolChange":true`), 200)
	if credObj(view)["protocol"] != "Oauth" || credObj(view)["revision"] != credObj(before)["revision"].(float64)+1 {
		t.Errorf("protocol %v, revision %v", credObj(view)["protocol"], credObj(view)["revision"])
	}
	for _, p := range []string{"P1", "P2"} {
		if n := len(credList(principalOf(view, p)["secrets"])); n != 0 {
			t.Errorf("%s kept %d secrets", p, n)
		}
	}
	if n := c.count("SELECT count(*) FROM sc_setup.credential_secrets WHERE tenant_id=$1"); n != 0 {
		t.Errorf("%d secrets stayed after the protocol change", n)
	}
}

// TestCredentialSetupDropPrincipal: dropping a principal that holds
// secrets deletes them, so it needs the confirmation (D104-13); a principal
// without secrets goes without one, and a kept name in other case is not
// dropped.
func TestCredentialSetupDropPrincipal(t *testing.T) {
	c := newCredFixture(t)
	body := func(principals, extra string) string {
		return `{"name":"SetupExt","label":"x","protocol":"Basic","principals":[` + principals + `]` + extra + `}`
	}
	c.want("POST", "externalCredentials", body(`{"name":"P1","sequence":1},{"name":"P2","sequence":2}`, ""), 201)
	c.want("PATCH", p1Secrets, `{"Username":"u","Password":"p-`+credMarker+`7"}`, 200)
	view := c.want("PATCH", "externalCredentials/SetupExt", body(`{"name":"p1","sequence":1}`, ""), 200)
	if !secretSet(principalOf(view, "p1")["secrets"], "Password") || principalOf(view, "P2") != nil {
		t.Errorf("a principal without secrets is dropped without the confirmation, and p1 keeps P1's: %v", principalOf(view, "p1"))
	}
	c.want("PATCH", "externalCredentials/SetupExt", body(`{"name":"p1","sequence":1},{"name":"P3","sequence":2}`, ""), 200)
	msg := c.wantError("PATCH", "externalCredentials/SetupExt", body(`{"name":"P3","sequence":1}`, ""), 400, "FIELD_INTEGRITY_EXCEPTION")
	if msg != msgClearDropped {
		t.Errorf("message %q", msg)
	}
	before := c.want("GET", "externalCredentials/SetupExt", "", 200)
	if !secretSet(principalOf(before, "p1")["secrets"], "Password") {
		t.Error("p1 lost its secrets without the confirmation")
	}
	view = c.want("PATCH", "externalCredentials/SetupExt", body(`{"name":"P3","sequence":1}`, `,"confirmProtocolChange":true`), 200)
	if principalOf(view, "p1") != nil || credObj(view)["revision"] != credObj(before)["revision"].(float64)+1 {
		t.Errorf("p1 %v, revision %v", principalOf(view, "p1"), credObj(view)["revision"])
	}
	if n := c.count("SELECT count(*) FROM sc_setup.credential_secrets WHERE tenant_id=$1"); n != 0 {
		t.Errorf("%d secrets stayed after the principal was dropped", n)
	}
}
