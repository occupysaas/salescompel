package platform

import (
	"bytes"
	"context"
	"encoding/base64"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"salescompel/internal/credkeys"
	"salescompel/internal/metadeploy"
)

// storedPassword stands for a password stored before Plan 104; tests print
// only whether it was found.
const storedPassword = "platform-convert-marker-3K"

// storeLegacyCredential writes a legacy Named Credential with a password as
// deploys before Plan 104 left it in metadata_components.
func storeLegacyCredential(t *testing.T, s *Store, tenant string) {
	t.Helper()
	ctx := context.Background()
	stored := `<?xml version="1.0" encoding="UTF-8"?><NamedCredential xmlns="http://soap.sforce.com/2006/04/metadata"><label>Leg</label>` +
		`<endpoint>https://legacy.example.com</endpoint><principalType>NamedUser</principalType><protocol>Password</protocol><username>svc</username>` +
		`<password>` + storedPassword + `</password></NamedCredential>`
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", tenant); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `INSERT INTO sc_setup.metadata_components(tenant_id,type,full_name,path,content,sha256,modified_by)
			VALUES($1,'NamedCredential','Leg','namedCredentials/Leg.namedCredential',$2,'x','fixture')`, tenant, []byte(stored))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

// legacyConverted reports whether tenant's stored Leg is in named_credentials
// and its stored component is gone.
func legacyConverted(t *testing.T, s *Store, tenant string) bool {
	t.Helper()
	ctx := context.Background()
	var named, stored int
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", tenant); err != nil {
			return err
		}
		return tx.QueryRow(ctx, `SELECT (SELECT count(*) FROM sc_setup.named_credentials WHERE tenant_id=$1 AND name='Leg' AND kind='Legacy'),
			(SELECT count(*) FROM sc_setup.metadata_components WHERE tenant_id=$1 AND type='NamedCredential')`, tenant).Scan(&named, &stored)
	})
	if err != nil {
		t.Fatal(err)
	}
	return named == 1 && stored == 0
}

// testCredentialKeys is a ring with one fixed test key; it seals test
// markers only.
func testCredentialKeys(t *testing.T) *credkeys.Ring {
	t.Helper()
	r, err := credkeys.Parse("k1:"+base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{9}, 32)), "TEST_KEYS")
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// TestMetadataWorkerConvertsFirst: the worker converts the credentials
// stored before Plan 104 before its engine runs (Task 10). It runs on a
// database of its own, as the worker converts every tenant there.
func TestMetadataWorkerConvertsFirst(t *testing.T) {
	url, _ := migrationDB(t)
	ctx := context.Background()
	s, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	p := dryTenant(t, s)
	s.SetCredentialKeys(testCredentialKeys(t))
	storeLegacyCredential(t, s, p.Tenant)
	ran, convertedFirst := false, false
	s.runEngine = func(ctx context.Context, e *metadeploy.Engine) error {
		ran = true
		convertedFirst = e != nil && e.Pool == s.pool && legacyConverted(t, s, p.Tenant)
		return nil
	}
	if err := s.RunMetadataWorker(ctx); err != nil {
		t.Fatal(err)
	}
	if !ran || !convertedFirst {
		t.Fatalf("engine ran: %v, after the conversion: %v", ran, convertedFirst)
	}
}

// TestMetadataWorkerChecksMessagesFirst: the worker checks the outbound
// messages stored before Plan 98 before its engine runs (D98-05).
func TestMetadataWorkerChecksMessagesFirst(t *testing.T) {
	url, _ := migrationDB(t)
	ctx := context.Background()
	s, err := Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	p := dryTenant(t, s)
	for _, q := range []string{
		`INSERT INTO sc_setup.workflow_actions(tenant_id,sobject_type,kind,name,payload,source) VALUES($1,'Account','OutboundMessage','Sent','{"Name":"Sent","Type":"OutboundMessage"}',
 '<outboundMessages><fullName>Sent</fullName><apiVersion>65.0</apiVersion><endpointUrl>https://example.com/hook</endpointUrl><integrationUser>sender@example.com</integrationUser><name>Sent</name></outboundMessages>')`,
		`INSERT INTO sc_flow.outbound_messages(tenant_id,id,sobject_type,name,sending) VALUES($1,'04k000000000001AAA','Account','Sent',false)`,
	} {
		if _, err := s.pool.Exec(ctx, q, p.Tenant); err != nil {
			t.Fatal(err)
		}
	}
	ran := false
	var runs *bool
	s.runEngine = func(ctx context.Context, e *metadeploy.Engine) error {
		ran = true
		return s.pool.QueryRow(ctx, "SELECT runs FROM sc_flow.outbound_messages WHERE tenant_id=$1", p.Tenant).Scan(&runs)
	}
	if err := s.RunMetadataWorker(ctx); err != nil {
		t.Fatal(err)
	}
	if !ran || runs == nil || !*runs {
		t.Fatalf("engine ran: %v, with the result %v", ran, runs)
	}
}

// TestLoadConvertsStoredCredentials: import load converts its own tenant's
// credentials stored before Plan 104 before it deploys (Task 10).
func TestLoadConvertsStoredCredentials(t *testing.T) {
	f := newLoadFixture(t, map[string]string{"Account.csv": "Id,Name\n001000000000001AAA,Acme\n"})
	f.s.SetCredentialKeys(testCredentialKeys(t))
	storeLegacyCredential(t, f.s, f.p.Tenant)
	o := f.opts()
	o.Metadata = accountMetadata(t)
	if res, err := f.s.Load(f.ctx, o); err != nil || res.Exit != 0 {
		t.Fatalf("exit %d err %v", res.Exit, err)
	}
	if !legacyConverted(t, f.s, f.p.Tenant) {
		t.Fatal("the stored credential was not converted")
	}
}

// TestCredentialSetupWaitsForConversion: a credential converted without a key
// keeps its stored row, which the next conversion writes again. Setup refuses
// to change, delete or set the password of such a credential, so that run
// can't undo it (D104-50); after a run with a key it takes all three.
func TestCredentialSetupWaitsForConversion(t *testing.T) {
	c := newCredFixture(t)
	convert := func(keys *credkeys.Ring) {
		t.Helper()
		if err := metadeploy.ConvertTenantCredentials(context.Background(), c.f.s.pool, keys, c.f.tenant, func(string, ...any) {}); err != nil {
			t.Fatal(err)
		}
	}
	const path = "namedCredentials/Leg"
	const edited = `{"label":"Leg","url":"https://new.example.com","principalType":"NamedUser","protocol":"Password","username":"svc2"}`
	password := `{"Password":"` + credMarker + `new"}`
	storeLegacyCredential(t, c.f.s, c.f.tenant)
	convert(nil)
	for _, r := range []struct{ name, method, path, body string }{
		{"edit", "PATCH", path, edited},
		{"edit in another case", "PATCH", "namedCredentials/LEG", edited},
		{"delete", "DELETE", path, ""},
		{"set password", "PATCH", path + "/secrets", password},
		{"clear password", "PATCH", path + "/secrets", `{"Password":null}`},
	} {
		t.Run(r.name, func(t *testing.T) {
			code, out := c.send(c.f.readFixture, r.method, r.path, r.body)
			if code != 400 || !strings.Contains(out, "FIELD_INTEGRITY_EXCEPTION") || !strings.Contains(out, credkeys.EnvKeys) {
				t.Errorf("%d %s, want 400 naming %s", code, safeText(out), credkeys.EnvKeys)
			}
		})
	}
	if t.Failed() {
		return
	}
	convert(c.ring)
	if v := credObj(c.want("GET", path, "", 200)); v["url"] != "https://legacy.example.com" || !secretSet(v["secrets"], "Password") {
		t.Fatalf("after the conversion: url %v, password set %v", v["url"], secretSet(v["secrets"], "Password"))
	}
	c.want("PATCH", path, edited, 200)
	c.want("PATCH", path+"/secrets", password, 200)
	convert(c.ring)
	if v := credObj(c.want("GET", path, "", 200)); v["url"] != "https://new.example.com" || v["username"] != "svc2" {
		t.Errorf("a later conversion undid the edit: url %v, username %v", v["url"], v["username"])
	}
	c.want("DELETE", path, "", 204)
	convert(c.ring)
	c.want("GET", path, "", 404)
}
