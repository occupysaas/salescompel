package platform

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"salescompel/internal/credkeys"
)

// Tests of the credential Setup endpoints (Plan 104 Task 14). Requests go
// through a runtime store, so the records and identity logins keep their
// own grants. Every answer is kept, and each test checks at its end that
// no answer holds its marker; it prints only whether one did.

const credMarker = "setup-marker-104-"

type credFixture struct {
	t      *testing.T
	f      writeFixture
	rt     *Store
	ring   *credkeys.Ring
	bodies strings.Builder
}

func newCredFixture(t *testing.T) *credFixture {
	t.Helper()
	f := newWriteFixture(t)
	urls := limitedURLs(t)
	rt, err := OpenRuntime(context.Background(), StoreConfig{urls[0], urls[1]})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(rt.Close)
	ring := testCredentialKeys(t)
	rt.SetCredentialKeys(ring)
	f.h = NewHandler(rt, "")
	c := &credFixture{t: t, f: f, rt: rt, ring: ring}
	t.Cleanup(func() {
		if strings.Contains(c.bodies.String(), credMarker) {
			t.Errorf("an answer holds the secret marker: %v", true)
		}
	})
	return c
}

// send sends a request as fx under candidate/ and keeps the answer.
func (c *credFixture) send(fx readFixture, method, path, body string) (int, string) {
	c.t.Helper()
	w := bodyValidationRequest(c.t, fx.h, method, apiBase+"candidate/"+path, body, fx.token)
	c.bodies.WriteString(w.Body.String())
	return w.Code, w.Body.String()
}

// want sends as the administrator and fails unless the status is status.
// It returns the decoded answer.
func (c *credFixture) want(method, path, body string, status int) any {
	c.t.Helper()
	code, out := c.send(c.f.readFixture, method, path, body)
	if code != status {
		c.t.Fatalf("%s %s: %d, want %d: %s", method, path, code, status, safeText(out))
	}
	var v any
	if out != "" {
		if err := json.Unmarshal([]byte(out), &v); err != nil {
			c.t.Fatalf("%s %s: not JSON", method, path)
		}
	}
	return v
}

// wantError sends as the administrator and checks the status and code.
func (c *credFixture) wantError(method, path, body string, status int, code string) string {
	c.t.Helper()
	got, out := c.send(c.f.readFixture, method, path, body)
	var items []map[string]any
	if got != status || json.Unmarshal([]byte(out), &items) != nil || len(items) != 1 || items[0]["errorCode"] != code {
		c.t.Fatalf("%s %s: %d %s, want %d %s", method, path, got, safeText(out), status, code)
	}
	msg, _ := items[0]["message"].(string)
	return msg
}

// safeText is an answer for a failure message, or a note when it would
// show the marker.
func safeText(s string) string {
	if strings.Contains(s, credMarker) {
		return "(answer withheld: it holds the marker)"
	}
	return s
}

func credObj(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func credList(v any) []any {
	l, _ := v.([]any)
	return l
}

// secretSet reports whether a view's secrets list names name as set.
func secretSet(secrets any, name string) bool {
	for _, s := range credList(secrets) {
		if credObj(s)["name"] == name && credObj(s)["set"] == true {
			return true
		}
	}
	return false
}

func principalOf(view any, name string) map[string]any {
	for _, p := range credList(credObj(view)["principals"]) {
		if credObj(p)["name"] == name {
			return credObj(p)
		}
	}
	return nil
}

// permissionSetName is the name of a permission set of the tenant.
func (c *credFixture) permissionSetName() string {
	c.t.Helper()
	var name string
	if err := scopedTx(c.f.s.pool, c.f.tenant, func(tx pgx.Tx) error {
		return tx.QueryRow(context.Background(), "SELECT name FROM sc_setup.permission_sets WHERE tenant_id=$1 ORDER BY is_owned_by_profile,name LIMIT 1", c.f.tenant).Scan(&name)
	}); err != nil {
		c.t.Fatal(err)
	}
	return name
}

func (c *credFixture) count(query string, args ...any) int {
	c.t.Helper()
	return scopedCount(c.t, c.f.s.pool, c.f.tenant, query, append([]any{c.f.tenant}, args...)...)
}

const (
	setupExtBasic = `{"name":"SetupExt","label":"Setup Ext","protocol":"Basic","principals":[{"name":"P1","sequence":1%s}]}`
	setupAPI      = `{"name":"SetupApi","label":"%s","kind":"SecuredEndpoint","url":"https://api.example.com/v1","externalCredential":"SetupExt","headers":[{"name":"X-Trace","value":"abc","sequence":1}]}`
	setupLegacy   = `{"name":"SetupLegacy","label":"Legacy","url":"https://legacy.example.com","principalType":"NamedUser","protocol":"%s","username":"svc"%s}`
)

func TestCredentialSetupCRUD(t *testing.T) {
	c := newCredFixture(t)
	set := c.permissionSetName()
	ext := credObj(c.want("POST", "externalCredentials", fmt.Sprintf(setupExtBasic, `,"permissionSet":"`+set+`"`), 201))
	if ext["name"] != "SetupExt" || ext["protocol"] != "Basic" || ext["revision"] != float64(1) || principalOf(ext, "P1")["permissionSet"] != set {
		t.Fatalf("created External Credential %v", ext)
	}
	named := credObj(c.want("POST", "namedCredentials", fmt.Sprintf(setupAPI, "Setup Api"), 201))
	if named["kind"] != "SecuredEndpoint" || named["externalCredential"] != "SetupExt" || named["revision"] != float64(1) ||
		len(credList(named["headers"])) != 1 || len(credList(named["secrets"])) != 0 || named["url"] != "https://api.example.com/v1" {
		t.Fatalf("created Named Credential %v", named)
	}
	t.Run("reads", func(t *testing.T) {
		if got := credObj(c.want("GET", "namedCredentials/setupapi", "", 200)); got["name"] != "SetupApi" || got["calloutStatus"] != "Enabled" || got["generateAuthorizationHeader"] != true {
			t.Errorf("Named Credential %v", got)
		}
		if got := credObj(c.want("GET", "externalCredentials/SETUPEXT", "", 200)); got["name"] != "SetupExt" || len(credList(got["usedBy"])) != 1 {
			t.Errorf("External Credential %v", got)
		}
		if l := credList(c.want("GET", "namedCredentials", "", 200)); len(l) != 1 || credObj(l[0])["name"] != "SetupApi" {
			t.Errorf("Named Credential list %v", l)
		}
		if l := credList(c.want("GET", "externalCredentials", "", 200)); len(l) != 1 || credObj(l[0])["name"] != "SetupExt" {
			t.Errorf("External Credential list %v", l)
		}
		c.wantError("GET", "namedCredentials/Missing", "", 404, "NOT_FOUND")
		c.wantError("GET", "namedCredentials/SetupApi/other", "", 404, "NOT_FOUND")
	})
	t.Run("revision", func(t *testing.T) {
		for i := 0; i < 2; i++ {
			if got := credObj(c.want("PATCH", "namedCredentials/SetupApi", fmt.Sprintf(setupAPI, "Setup Api 2"), 200)); got["label"] != "Setup Api 2" || got["revision"] != float64(2) {
				t.Errorf("PATCH %d: label %v revision %v, want revision 2", i+1, got["label"], got["revision"])
			}
		}
	})
	t.Run("delete", func(t *testing.T) {
		msg := c.wantError("DELETE", "externalCredentials/SetupExt", "", 400, "DELETE_FAILED")
		if !strings.Contains(msg, "SetupApi") {
			t.Errorf("DELETE_FAILED message %q does not name the Named Credential", msg)
		}
		c.want("DELETE", "namedCredentials/SetupApi", "", 204)
		c.wantError("GET", "namedCredentials/SetupApi", "", 404, "NOT_FOUND")
		c.want("DELETE", "externalCredentials/SetupExt", "", 204)
		c.wantError("DELETE", "externalCredentials/SetupExt", "", 404, "NOT_FOUND")
	})
	t.Run("legacy and other tenant", func(t *testing.T) {
		legacy := credObj(c.want("POST", "namedCredentials", fmt.Sprintf(setupLegacy, "Password", ""), 201))
		secrets := credList(legacy["secrets"])
		if legacy["kind"] != "Legacy" || len(secrets) != 1 || credObj(secrets[0])["name"] != "Password" || credObj(secrets[0])["set"] != false {
			t.Fatalf("legacy credential %v", legacy)
		}
		other := newWriteFixture(t)
		other.h = NewHandler(c.rt, "")
		if code, _ := c.send(other.readFixture, "GET", "namedCredentials/SetupLegacy", ""); code != 404 {
			t.Errorf("another tenant's administrator read the credential: %d", code)
		}
	})
}

// TestCredentialSetupNeedsModifyAll: without Modify All Data every route
// and method answers 403 and nothing changes.
func TestCredentialSetupNeedsModifyAll(t *testing.T) {
	c := newCredFixture(t)
	c.want("POST", "externalCredentials", fmt.Sprintf(setupExtBasic, ""), 201)
	c.want("POST", "namedCredentials", fmt.Sprintf(setupLegacy, "Password", ""), 201)
	c.want("PATCH", "externalCredentials/SetupExt/principals/P1/secrets", `{"Password":"p-`+credMarker+`a"}`, 200)
	state := func() string {
		return fmt.Sprint(
			c.count("SELECT count(*) FROM sc_setup.external_credentials WHERE tenant_id=$1"),
			c.count("SELECT count(*) FROM sc_setup.named_credentials WHERE tenant_id=$1"),
			c.count("SELECT coalesce(sum(revision),0)::int FROM sc_setup.external_credentials WHERE tenant_id=$1"),
			c.count("SELECT coalesce(sum(revision),0)::int FROM sc_setup.named_credentials WHERE tenant_id=$1"),
			c.count("SELECT count(*) FROM sc_setup.credential_secrets WHERE tenant_id=$1"),
			c.count("SELECT revision::int FROM sc_setup.revisions WHERE tenant_id=$1"))
	}
	before := state()
	plain := c.f.newUser("plain", "Standard User")
	body := `{"name":"Other","label":"Other","protocol":"Basic"}`
	secret := `{"Password":"x-` + credMarker + `b"}`
	for _, r := range []struct{ method, path, body string }{
		{"GET", "namedCredentials", ""},
		{"POST", "namedCredentials", body},
		{"GET", "namedCredentials/SetupLegacy", ""},
		{"PATCH", "namedCredentials/SetupLegacy", body},
		{"DELETE", "namedCredentials/SetupLegacy", ""},
		{"PATCH", "namedCredentials/SetupLegacy/secrets", secret},
		{"GET", "externalCredentials", ""},
		{"POST", "externalCredentials", body},
		{"GET", "externalCredentials/SetupExt", ""},
		{"PATCH", "externalCredentials/SetupExt", body},
		{"DELETE", "externalCredentials/SetupExt", ""},
		{"PATCH", "externalCredentials/SetupExt/principals/P1/secrets", secret},
	} {
		if code, _ := c.send(plain, r.method, r.path, r.body); code != 403 {
			t.Errorf("%s %s without Modify All Data: %d, want 403", r.method, r.path, code)
		}
	}
	if after := state(); after != before {
		t.Errorf("rows, revisions or secrets changed: %s, want %s", after, before)
	}
}

// TestCredentialSetupNames: names are unique in any case, a name waiting
// for conversion is taken, there is no rename, and a Custom secret name
// follows the parser's rule.
func TestCredentialSetupNames(t *testing.T) {
	c := newCredFixture(t)
	c.want("POST", "externalCredentials", fmt.Sprintf(setupExtBasic, ""), 201)
	msg := c.wantError("POST", "externalCredentials", `{"name":"SETUPEXT","label":"x","protocol":"Basic"}`, 400, "DUPLICATE_VALUE")
	if msg != "An External Credential named SetupExt already exists." {
		t.Errorf("duplicate message %q", msg)
	}
	content := "<ExternalCredential/>"
	if err := scopedExec(c.f.s.pool, c.f.tenant, "INSERT INTO sc_setup.metadata_components(tenant_id,type,full_name,path,content,sha256,modified_by) VALUES($1,'ExternalCredential','Old','externalCredentials/Old.externalCredential',$2,$3,'fixture')",
		c.f.tenant, []byte(content), fmt.Sprintf("%x", sha256.Sum256([]byte(content)))); err != nil {
		t.Fatal(err)
	}
	msg = c.wantError("POST", "externalCredentials", `{"name":"old","label":"x","protocol":"Basic"}`, 400, "DUPLICATE_VALUE")
	if !strings.Contains(msg, "waits for conversion") {
		t.Errorf("pending message %q", msg)
	}
	c.wantError("PATCH", "externalCredentials/SetupExt", `{"name":"Renamed","label":"x","protocol":"Basic"}`, 400, "FIELD_INTEGRITY_EXCEPTION")
	c.wantError("POST", "externalCredentials", `{"name":"WithPrincipal","label":"x","protocol":"Basic","parameters":[{"type":"NamedPrincipal","name":"P"}]}`, 400, "FIELD_INTEGRITY_EXCEPTION")
	c.want("POST", "externalCredentials", `{"name":"CustomExt","label":"x","protocol":"Custom","principals":[{"name":"P1"}]}`, 201)
	c.wantError("PATCH", "externalCredentials/CustomExt/principals/P1/secrets", `{"1bad":"v"}`, 400, "FIELD_INTEGRITY_EXCEPTION")
	if n := c.count("SELECT count(*) FROM sc_setup.metadata_components WHERE tenant_id=$1 AND type='ExternalCredential'"); n != 1 {
		t.Errorf("Setup changed the stored components: %d rows, want 1", n)
	}
}
