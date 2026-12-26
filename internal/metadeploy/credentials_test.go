package metadeploy

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/credentials"
	"salescompel/internal/credkeys"
	"salescompel/internal/mdapi"
)

// credMarker stands for a password; tests print only whether it was found.
const credMarker = "PW-MARKER-104-d41c"

const (
	extPath = "externalCredentials/Ext.externalCredential"
	apiPath = "namedCredentials/Api.namedCredential"
	legPath = "namedCredentials/Leg.namedCredential"
	opsPath = "permissionsets/Ops.permissionset"
	xmlHead = `<?xml version="1.0" encoding="UTF-8"?>` + "\n"
)

// credentialRing is a ring with one fixed test key; it seals test markers only.
func credentialRing(t *testing.T) *credkeys.Ring {
	t.Helper()
	r, err := credkeys.Parse("k1:"+base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{9}, 32)), "TEST_KEYS")
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func extFile(protocol string, principals ...string) string {
	body := "<label>Ext</label><authenticationProtocol>" + protocol + "</authenticationProtocol>"
	for i, p := range principals {
		body += fmt.Sprintf("<externalCredentialParameters><parameterName>%s</parameterName><parameterType>NamedPrincipal</parameterType><sequenceNumber>%d</sequenceNumber></externalCredentialParameters>", p, i+1)
	}
	return xmlHead + `<ExternalCredential xmlns="http://soap.sforce.com/2006/04/metadata">` + body + "</ExternalCredential>"
}

func apiFile(external string) string {
	param := func(name, typ, inner string) string {
		return "<namedCredentialParameters><parameterName>" + name + "</parameterName><parameterType>" + typ + "</parameterType>" + inner + "</namedCredentialParameters>"
	}
	return xmlHead + `<NamedCredential xmlns="http://soap.sforce.com/2006/04/metadata"><label>Api</label><namedCredentialType>SecuredEndpoint</namedCredentialType>` +
		param("Url", "Url", "<parameterValue>https://api.example.com/v1</parameterValue>") +
		param("Auth", "Authentication", "<externalCredential>"+external+"</externalCredential>") +
		param("X-Trace", "HttpHeader", "<parameterValue>abc</parameterValue><sequenceNumber>1</sequenceNumber>") + "</NamedCredential>"
}

// legacyFile is a Legacy credential with an element SalesCompel doesn't
// know, so it has a remainder; password is left out when "".
func legacyFile(name, password string) string {
	body := "<label>" + name + "</label><namedCredentialType>Legacy</namedCredentialType><endpoint>https://legacy.example.com</endpoint>" +
		"<principalType>NamedUser</principalType><protocol>Password</protocol><username>svc</username><someFutureField>kept</someFutureField>"
	if password != "" {
		body += "<password>" + password + "</password>"
	}
	return xmlHead + `<NamedCredential xmlns="http://soap.sforce.com/2006/04/metadata">` + body + "</NamedCredential>"
}

func setFile(label string, entries ...string) string {
	return xmlHead + `<PermissionSet xmlns="http://soap.sforce.com/2006/04/metadata"><label>` + label + "</label>" + strings.Join(entries, "") + "</PermissionSet>"
}

func accessEntry(value string, enabled bool) string {
	return fmt.Sprintf("<externalCredentialPrincipalAccesses><enabled>%t</enabled><externalCredentialPrincipal>%s</externalCredentialPrincipal></externalCredentialPrincipalAccesses>", enabled, value)
}

func (f fixture) credentialDeploy(files map[string]string, opts mdapi.DeployOptions) mdapi.DeployResult {
	f.t.Helper()
	files["package.xml"] = manifestOf("ExternalCredential", "NamedCredential", "PermissionSet")
	return f.deploy(archive(f.t, files), opts)
}

// storedComponent writes a metadata_components row as deploys before Plan
// 104 did.
func (f fixture) storedComponent(kind, name, content string) {
	f.t.Helper()
	digest := fmt.Sprintf("%x", sha256.Sum256([]byte(content)))
	if _, err := f.Pool.Exec(f.ctx, "insert into sc_setup.metadata_components(tenant_id,type,full_name,path,content,sha256,modified_by) values($1,$2,$3,$4,$5,$6,'fixture')",
		f.tenant, kind, name, "x/"+name, []byte(content), digest); err != nil {
		f.t.Fatal(err)
	}
}

func (f fixture) principalID(name string) string {
	f.t.Helper()
	var id string
	if err := f.Pool.QueryRow(f.ctx, "select id from sc_setup.external_credential_principals where tenant_id=$1 and name=$2", f.tenant, name).Scan(&id); err != nil {
		f.t.Fatal(err)
	}
	return id
}

func (f fixture) putPrincipalSecret(principal string) {
	f.t.Helper()
	err := f.scoped(f.ctx, f.tenant, func(tx pgx.Tx) error {
		_, err := credentials.PutSecret(f.ctx, tx, f.Keys, credkeys.Owner{Tenant: f.tenant, Kind: credkeys.OwnerPrincipal, ID: principal, Name: "Password"}, "", []byte("principal secret"))
		return err
	})
	if err != nil {
		f.t.Fatal(err)
	}
}

func (f fixture) legacyCiphertext(name string) []byte {
	f.t.Helper()
	var out []byte
	if err := f.Pool.QueryRow(f.ctx, `select s.ciphertext from sc_setup.credential_secrets s join sc_setup.named_credentials n on (n.tenant_id,n.id)=(s.tenant_id,s.named_credential_id)
 where s.tenant_id=$1 and n.name=$2`, f.tenant, name).Scan(&out); err != nil {
		f.t.Fatal(err)
	}
	return out
}

func mustSucceed(t *testing.T, r mdapi.DeployResult) {
	t.Helper()
	if !r.Success {
		t.Fatalf("deploy %s: %s %+v", r.Status, r.ErrorMessage, r.Details.ComponentFailures)
	}
}

const (
	accessOf  = "select count(*) from sc_setup.external_credential_principal_access a join sc_setup.permission_sets p on (p.tenant_id,p.id)=(a.tenant_id,a.permission_set_id) where a.tenant_id=$1 and p.name=$2"
	secretsOf = "select count(*) from sc_setup.credential_secrets where tenant_id=$1 and principal_id=$2"
)

func TestCredentialRanks(t *testing.T) {
	t.Parallel()
	files := map[string]string{"package.xml": manifestOf("Layout", "ExternalCredential", "NamedCredential", "PermissionSet", "Profile", "RemoteSiteSetting")}
	files["layouts/Account-Example.layout"] = "<Layout/>"
	files[extPath] = "<ExternalCredential/>"
	files[apiPath] = "<NamedCredential/>"
	files[opsPath] = "<PermissionSet/>"
	files["profiles/Example.profile"] = "<Profile/>"
	files["remoteSiteSettings/S.remoteSite"] = "<RemoteSiteSetting/>"
	a, err := mdapi.ReadZip(archive(t, files), mdapi.DefaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	cs, _, invalid := Components(a)
	var got []string
	for _, c := range cs {
		got = append(got, c.Type)
	}
	if want := []string{"Layout", "ExternalCredential", "NamedCredential", "PermissionSet", "Profile", "RemoteSiteSetting"}; invalid != "" || !slices.Equal(got, want) {
		t.Fatal(invalid, got)
	}
}

func TestNamedBeforeExternal(t *testing.T) {
	t.Parallel()
	in := []mdapi.PackageType{member("WorkflowRule", "A"), member("ExternalCredential", "E"), member("CustomField", "F"), member("NamedCredential", "N")}
	var got []string
	for _, p := range namedBeforeExternal(in) {
		got = append(got, p.Name)
	}
	if want := []string{"WorkflowRule", "NamedCredential", "ExternalCredential", "CustomField"}; !slices.Equal(got, want) {
		t.Fatal(got)
	}
}

// TestCredentialDeploy deploys, redeploys and deletes credentials on one
// tenant (Plan 104 Task 7).
func TestCredentialDeploy(t *testing.T) {
	f := setup(t)
	ring := credentialRing(t)
	f.Keys = ring
	t.Run("one bundle", func(t *testing.T) {
		// Bytes stored before Plan 104 under the legacy name go on deploy.
		f.storedComponent("NamedCredential", "Leg", "<NamedCredential/>")
		r := f.credentialDeploy(map[string]string{extPath: extFile("Basic", "P1", "P2"), apiPath: apiFile("Ext"), legPath: legacyFile("Leg", credMarker),
			opsPath: setFile("Ops", accessEntry("Ext-P1", true))}, rollbackOnError)
		mustSucceed(t, r)
		for _, c := range [][2]string{{"ExternalCredential", "Ext"}, {"NamedCredential", "Api"}, {"NamedCredential", "Leg"}} {
			if ms := messages(r, c[0], c[1]); len(ms) != 1 || !ms[0].Created || !ms[0].Changed {
				t.Fatalf("%s: %+v", c[1], ms)
			}
		}
		for _, c := range []struct {
			want  int
			query string
		}{
			{1, "external_credentials where tenant_id=$1 and protocol='Basic'"},
			{2, "external_credential_principals where tenant_id=$1"},
			{1, "named_credentials where tenant_id=$1 and name='Api' and external_credential_id is not null and principal_type is null and protocol is null and username is null"},
			{1, "named_credentials where tenant_id=$1 and name='Leg' and kind='Legacy' and protocol='Password' and username='svc' and external_credential_id is null"},
			{1, "named_credential_headers where tenant_id=$1 and name='X-Trace' and value='abc' and sequence_number=1"},
			{1, "credential_secrets where tenant_id=$1 and named_credential_id is not null"},
			{0, "metadata_components where tenant_id=$1 and type in ('NamedCredential','ExternalCredential')"},
			{1, "metadata_remainders where tenant_id=$1 and type='NamedCredential' and full_name='Leg' and strpos(xml,'someFutureField')>0"},
			{0, "metadata_remainders where tenant_id=$1 and type in ('NamedCredential','ExternalCredential') and full_name<>'Leg'"},
			{0, "metadata_remainders where tenant_id=$1 and type='PermissionSet' and strpos(xml,'externalCredentialPrincipalAccesses')>0"},
		} {
			if n := f.count("select count(*) from sc_setup." + c.query); n != c.want {
				t.Errorf("%d, want %d: %s", n, c.want, c.query)
			}
		}
		if n := f.count(accessOf, "Ops"); n != 1 {
			t.Fatalf("%d access rows", n)
		}
	})
	t.Run("redeploy", func(t *testing.T) {
		before := f.legacyCiphertext("Leg")
		p1, p2 := f.principalID("P1"), f.principalID("P2")
		f.putPrincipalSecret(p1)
		f.putPrincipalSecret(p2)
		if _, err := f.Pool.Exec(f.ctx, "insert into sc_setup.external_credential_principal_access select $1::text,$2::text,id from sc_setup.permission_sets where tenant_id=$1 and name='Ops'", f.tenant, p2); err != nil {
			t.Fatal(err)
		}
		// A retrieve sent back: no password, P2 dropped.
		r := f.credentialDeploy(map[string]string{extPath: extFile("Basic", "P1"), legPath: legacyFile("Leg", "")}, rollbackOnError)
		mustSucceed(t, r)
		if ms := messages(r, "NamedCredential", "Leg"); len(ms) != 1 || ms[0].Changed {
			t.Fatalf("an unchanged credential: %+v", ms)
		}
		if !bytes.Equal(f.legacyCiphertext("Leg"), before) {
			t.Fatal("the stored password changed")
		}
		if p1 != f.principalID("P1") || f.count(secretsOf, p1) != 1 || f.count(secretsOf, p2) != 0 || f.count(accessOf, "Ops") != 1 ||
			f.count("select count(*) from sc_setup.external_credential_principals where tenant_id=$1") != 1 {
			t.Fatal("P1 kept with its secret and access, P2 gone with its own")
		}
		r = f.credentialDeploy(map[string]string{extPath: extFile("Custom", "P1")}, rollbackOnError)
		mustSucceed(t, r)
		if w := problems(messages(r, "ExternalCredential", "Ext"), "Warning"); !slices.Equal(w, []string{protocolChangedText("Ext")}) {
			t.Fatal(w)
		}
		if p1 != f.principalID("P1") || f.count(secretsOf, p1) != 0 || f.count(accessOf, "Ops") != 1 {
			t.Fatal("a changed protocol clears the secrets and keeps the principal")
		}
	})
	t.Run("access entries", func(t *testing.T) {
		account := "<objectPermissions><allowRead>true</allowRead><object>Account</object></objectPermissions>"
		r := f.credentialDeploy(map[string]string{opsPath: setFile("Ops", accessEntry("Ext-P1", false)),
			"permissionsets/Ops2.permissionset": setFile("Ops2", accessEntry("Gone-P1", true), account)}, rollbackOnError)
		mustSucceed(t, r)
		if n := f.count(accessOf, "Ops"); n != 0 {
			t.Fatalf("enabled false left %d rows", n)
		}
		want := accessTag + " Gone-P1 was not applied: no ExternalCredential named Gone"
		if w := problems(messages(r, "PermissionSet", "Ops2"), "Warning"); !slices.Equal(w, []string{want}) {
			t.Fatal(w)
		}
		if n := f.count("select count(*) from sc_setup.object_permissions o join sc_setup.permission_sets p on (p.tenant_id,p.id)=(o.tenant_id,o.parent_id) where o.tenant_id=$1 and p.name='Ops2' and o.sobject_type='Account' and o.permissions_read"); n != 1 {
			t.Fatalf("the rest of the set: %d", n)
		}
		if n := f.count("select count(*) from sc_setup.metadata_remainders where tenant_id=$1 and type='PermissionSet' and strpos(xml,'externalCredentialPrincipalAccesses')>0"); n != 0 {
			t.Fatalf("%d remainders keep an access entry", n)
		}
		r = f.credentialDeploy(map[string]string{"permissionsets/Ops3.permissionset": setFile("Ops3", accessEntry("Ext-Nobody", true))}, mdapi.DeployOptions{})
		if e := problems(messages(r, "PermissionSet", "Ops3"), "Error"); len(e) != 1 || !strings.Contains(e[0], "Nobody") || f.count("select count(*) from sc_setup.permission_sets where tenant_id=$1 and name='Ops3'") != 0 {
			t.Fatal(e)
		}
	})
	t.Run("no key", func(t *testing.T) {
		raw := archive(t, map[string]string{"namedCredentials/Leg2.namedCredential": legacyFile("Leg2", credMarker), "package.xml": manifestOf("NamedCredential")})
		with := checked(t, f.check(raw), "NamedCredential", "Leg2")
		f.Keys = nil
		defer func() { f.Keys = ring }()
		without := checked(t, f.check(raw), "NamedCredential", "Leg2")
		if with.Outcome != OutcomeApplied || without.Outcome != with.Outcome || len(without.Messages) != len(with.Messages) {
			t.Fatal(with.Outcome, without.Outcome)
		}
		r := f.deploy(raw, mdapi.DeployOptions{})
		if e := problems(messages(r, "NamedCredential", "Leg2"), "Error"); len(e) != 1 || !strings.Contains(e[0], credkeys.EnvKeys) || r.Success {
			t.Fatal(e)
		}
		if n := f.count("select count(*) from sc_setup.named_credentials where tenant_id=$1 and name='Leg2'"); n != 0 {
			t.Fatal("a refused deploy wrote the credential")
		}
		f.noMarkerInJobs(t)
	})
	t.Run("refused part", func(t *testing.T) {
		priv := xmlHead + `<NamedCredential xmlns="http://soap.sforce.com/2006/04/metadata"><label>Priv</label><namedCredentialType>PrivateEndpoint</namedCredentialType><someFutureField>x</someFutureField></NamedCredential>`
		r := f.deploy(archive(t, map[string]string{"namedCredentials/Priv.namedCredential": priv, "package.xml": manifestOf("NamedCredential")}), mdapi.DeployOptions{})
		if e := problems(messages(r, "NamedCredential", "Priv"), "Error"); !slices.Equal(e, []string{"Unsupported namedCredentialType: PrivateEndpoint"}) {
			t.Fatal(e)
		}
		for _, table := range []string{"named_credentials where tenant_id=$1 and name='Priv'", "metadata_remainders where tenant_id=$1 and full_name='Priv'", "metadata_components where tenant_id=$1 and full_name='Priv'"} {
			if n := f.count("select count(*) from sc_setup." + table); n != 0 {
				t.Fatalf("%s: %d", table, n)
			}
		}
	})
	t.Run("delete", func(t *testing.T) {
		r := f.destroy("ExternalCredential", "Ext")
		if e := problems(messages(r, "ExternalCredential", "Ext"), "Error"); !slices.Equal(e, []string{inUseText("Ext", "Api")}) {
			t.Fatal(e)
		}
		// Both in one manifest, the External Credential listed first.
		p := mdapi.Package{Types: []mdapi.PackageType{member("ExternalCredential", "Ext"), member("NamedCredential", "Api")}}
		mustSucceed(t, f.files(map[string]string{"destructiveChanges.xml": string(p.Marshal())}))
		for _, table := range []string{"external_credentials", "external_credential_principals", "external_credential_principal_access", "named_credential_headers"} {
			if n := f.count("select count(*) from sc_setup." + table + " where tenant_id=$1"); n != 0 {
				t.Fatalf("%s: %d", table, n)
			}
		}
		mustSucceed(t, f.destroy("NamedCredential", "Leg"))
		for _, query := range []string{"select count(*) from sc_setup.named_credentials where tenant_id=$1", "select count(*) from sc_setup.credential_secrets where tenant_id=$1",
			"select count(*) from sc_setup.metadata_remainders where tenant_id=$1 and type='NamedCredential'"} {
			if n := f.count(query); n != 0 {
				t.Fatalf("%d: %s", n, query)
			}
		}
		// A name stored only before Plan 104.
		f.storedComponent("NamedCredential", "Old", "<NamedCredential/>")
		mustSucceed(t, f.destroy("NamedCredential", "Old"))
		if n := f.count("select count(*) from sc_setup.metadata_components where tenant_id=$1 and type='NamedCredential'"); n != 0 {
			t.Fatalf("%d components", n)
		}
		r = f.destroy("NamedCredential", "Nothing")
		if w := problems(messages(r, "NamedCredential", "Nothing"), "Warning"); !slices.Equal(w, []string{"No NamedCredential named: Nothing found"}) {
			t.Fatal(w)
		}
	})
}

// TestSecretNeverStored: a legacy password deployed with a marker is found
// only sealed in credential_secrets (Review Focus 4; retrieve joins in Task 8).
func TestSecretNeverStored(t *testing.T) {
	f := setup(t)
	f.Keys = credentialRing(t)
	// Bytes stored before Plan 104 may hold the password; the deploy drops them.
	f.storedComponent("NamedCredential", "Leg", legacyFile("Leg", credMarker))
	r := f.credentialDeploy(map[string]string{legPath: legacyFile("Leg", credMarker)}, rollbackOnError)
	if !r.Success {
		t.Fatalf("deploy %s", r.Status)
	}
	if f.count("select count(*) from sc_setup.credential_secrets where tenant_id=$1") != 1 ||
		f.count("select count(*) from sc_setup.metadata_remainders where tenant_id=$1 and type='NamedCredential'") != 1 {
		t.Fatal("expected one secret and one remainder")
	}
	for _, query := range []string{
		"metadata_components where tenant_id=$1 and position(convert_to($2,'UTF8') in content)>0",
		"metadata_remainders where tenant_id=$1 and strpos(xml,$2)>0",
		"metadata_jobs where tenant_id=$1 and strpos(coalesce(result::text,''),$2)>0",
		"metadata_jobs where tenant_id=$1 and position(convert_to($2,'UTF8') in coalesce(zip,''::bytea))>0",
		"credential_secrets where tenant_id=$1 and position(convert_to($2,'UTF8') in ciphertext)>0",
	} {
		if f.count("select count(*) from sc_setup."+query, credMarker) != 0 {
			t.Errorf("marker found: %s", query)
		}
	}
	if f.count("select count(*) from sc_setup.metadata_remainders where tenant_id=$1 and type in ('NamedCredential','ExternalCredential') and strpos(xml,'<password>')>0") != 0 {
		t.Error("a credential remainder holds a password element")
	}
}
