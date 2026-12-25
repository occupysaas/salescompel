package metadeploy

import (
	"slices"
	"strings"
	"testing"

	"salescompel/internal/mdapi"
)

// noMarkerInJobs checks that no job result or zip of the tenant holds the
// marker, and that no finished deploy kept its zip.
func (f fixture) noMarkerInJobs(t *testing.T) {
	t.Helper()
	for _, query := range []string{
		"metadata_jobs where tenant_id=$1 and strpos(coalesce(result::text,''),$2)>0",
		"metadata_jobs where tenant_id=$1 and position(convert_to($2,'UTF8') in coalesce(zip,''::bytea))>0",
	} {
		if f.count("select count(*) from sc_setup."+query, credMarker) != 0 {
			t.Errorf("marker found: %s", query)
		}
	}
	if n := f.count("select count(*) from sc_setup.metadata_jobs where tenant_id=$1 and zip is not null"); n != 0 {
		t.Errorf("%d job zips kept", n)
	}
}

func profileFile(entries ...string) string {
	return xmlHead + `<Profile xmlns="http://soap.sforce.com/2006/04/metadata"><userLicense>Salesforce</userLicense>` + strings.Join(entries, "") + "</Profile>"
}

func destructiveOf(kind, name string) string {
	p := mdapi.Package{Types: []mdapi.PackageType{member(kind, name)}}
	return string(p.Marshal())
}

// TestCredentialProfileAccess: a profile's access entry is stored on the
// profile's own permission set; an entry for an absent External Credential
// is dropped with a warning; a missing principal fails the profile; no entry
// stays in the profile's remainder (D104-08).
func TestCredentialProfileAccess(t *testing.T) {
	f := setup(t)
	f.Keys = credentialRing(t)
	files := map[string]string{"package.xml": manifestOf("ExternalCredential", "Profile"), extPath: extFile("Basic", "P1"),
		"profiles/Example.profile": profileFile(accessEntry("Ext-P1", true), accessEntry("Gone-P1", true))}
	r := f.deploy(archive(t, files), rollbackOnError)
	mustSucceed(t, r)
	const access = `select count(*) from sc_setup.external_credential_principal_access a join sc_setup.profiles p on (p.tenant_id,p.permission_set_id)=(a.tenant_id,a.permission_set_id)
 where a.tenant_id=$1 and p.name=$2`
	if n := f.count(access, "Example"); n != 1 {
		t.Fatalf("%d access rows on the profile's set", n)
	}
	want := accessTag + " Gone-P1 was not applied: no ExternalCredential named Gone"
	if w := problems(messages(r, "Profile", "Example"), "Warning"); !slices.Equal(w, []string{want}) {
		t.Fatal(w)
	}
	if n := f.count("select count(*) from sc_setup.metadata_remainders where tenant_id=$1 and type='Profile' and full_name='Example'"); n != 1 {
		t.Fatalf("%d profile remainders", n)
	}
	if n := f.count("select count(*) from sc_setup.metadata_remainders where tenant_id=$1 and type='Profile' and strpos(xml,'externalCredentialPrincipalAccesses')>0"); n != 0 {
		t.Fatalf("%d profile remainders keep an access entry", n)
	}
	// Retrieve generates entries from the table, in scope with the
	// credential. A remainder stored before this plan may still hold
	// entries (until Task 10 converts it): neither one for another
	// credential nor one without a row comes back.
	if _, err := f.Pool.Exec(f.ctx, "update sc_setup.metadata_remainders set xml=replace(xml,'</Profile>',$2||'</Profile>') where tenant_id=$1 and type='Profile' and full_name='Example'",
		f.tenant, accessEntry("Other-P1", true)+accessEntry("Ext-P9", true)); err != nil {
		t.Fatal(err)
	}
	if n := f.count("select count(*) from sc_setup.metadata_remainders where tenant_id=$1 and type='Profile' and full_name='Example' and strpos(xml,'Ext-P9')>0"); n != 1 {
		t.Fatalf("%d seeded remainders", n)
	}
	retrieveProfile := func(types ...mdapi.PackageType) string {
		a, rr := f.retrieve(types...)
		if len(rr.Messages) != 0 {
			t.Fatalf("messages %+v", rr.Messages)
		}
		return string(a.Files["profiles/Example.profile"])
	}
	with := retrieveProfile(member("Profile", "Example"), member("ExternalCredential", "Ext"))
	if strings.Count(with, "<"+accessTag+">") != 1 || !strings.Contains(with, "<externalCredentialPrincipal>Ext-P1</externalCredentialPrincipal>") {
		t.Errorf("with the credential:\n%s", with)
	}
	if without := retrieveProfile(member("Profile", "Example")); without == "" || strings.Contains(without, accessTag) {
		t.Errorf("without the credential:\n%s", without)
	}

	files = map[string]string{"package.xml": manifestOf("Profile"), "profiles/Example2.profile": profileFile(accessEntry("Ext-Nobody", true))}
	r = f.deploy(archive(t, files), mdapi.DeployOptions{})
	if e := problems(messages(r, "Profile", "Example2"), "Error"); len(e) != 1 || !strings.Contains(e[0], "Nobody") || f.count("select count(*) from sc_setup.profiles where tenant_id=$1 and name='Example2'") != 0 {
		t.Fatal(e)
	}
}

// TestCredentialDeleteWithRedeploy: an External Credential deleted in the
// bundle that moves its Named Credential away is deleted; one deleted in the
// bundle that points a Named Credential at it is refused. An External
// Credential whose protocol changed after validation rolls the deploy back.
func TestCredentialDeleteWithRedeploy(t *testing.T) {
	f := setup(t)
	f.Keys = credentialRing(t)
	mustSucceed(t, f.credentialDeploy(map[string]string{extPath: extFile("Basic", "P1"), apiPath: apiFile("Ext")}, rollbackOnError))
	mustSucceed(t, f.credentialDeploy(map[string]string{apiPath: legacyFile("Api", ""), "destructiveChanges.xml": destructiveOf("ExternalCredential", "Ext")}, rollbackOnError))
	if f.count("select count(*) from sc_setup.external_credentials where tenant_id=$1") != 0 ||
		f.count("select count(*) from sc_setup.named_credentials where tenant_id=$1 and name='Api' and kind='Legacy'") != 1 {
		t.Fatal("Api is Legacy and Ext is gone")
	}
	mustSucceed(t, f.credentialDeploy(map[string]string{extPath: extFile("Basic", "P1")}, rollbackOnError))
	r := f.credentialDeploy(map[string]string{apiPath: apiFile("Ext"), "destructiveChanges.xml": destructiveOf("ExternalCredential", "Ext")}, rollbackOnError)
	if e := problems(messages(r, "ExternalCredential", "Ext"), "Error"); !slices.Equal(e, []string{inUseText("Ext", "Api")}) {
		t.Fatal(e)
	}
	if f.count("select count(*) from sc_setup.external_credentials where tenant_id=$1") != 1 ||
		f.count("select count(*) from sc_setup.named_credentials where tenant_id=$1 and name='Api' and kind='Legacy'") != 1 {
		t.Fatal("a refused bundle changed the rows")
	}
	t.Run("protocol changed after validation", func(t *testing.T) {
		a, err := mdapi.ReadZip(archive(t, map[string]string{"package.xml": manifestOf("ExternalCredential"), extPath: extFile("Custom", "P1")}), mdapi.DefaultLimits)
		if err != nil {
			t.Fatal(err)
		}
		cs, _, _ := Components(a)
		j := job{tenant: f.tenant, user: "fixture"}
		res := mdapi.DeployResult{Details: details(), NumberComponentErrors: new(int)}
		ops, err := f.Engine.validate(f.ctx, j, a, cs, res.Details)
		if w := problems(res.Details.ComponentSuccesses, "Warning"); err != nil || len(ops) != 1 || !slices.Equal(w, []string{protocolChangedText("Ext")}) {
			t.Fatal(err, len(ops), w)
		}
		// Another deploy changes the protocol between validate and apply.
		if _, err := f.Pool.Exec(f.ctx, "update sc_setup.external_credentials set protocol='Custom' where tenant_id=$1 and name='Ext'", f.tenant); err != nil {
			t.Fatal(err)
		}
		if err := f.Engine.apply(f.ctx, j, ops, &res); err == nil || err.Error() != changedSinceText("Ext") {
			t.Fatal(err)
		}
	})
}

// TestCredentialLockTaken: lockCredentials, which apply calls before its
// first step, takes the tenant's credential lock for a credential and for a
// permission set or profile that carries an access entry, and not for one
// without (the lock order the conversion relies on, Task 10).
func TestCredentialLockTaken(t *testing.T) {
	f := setup(t)
	node := func(body string) *mdapi.Node {
		n, err := mdapi.ParseTree("profiles/Example.profile", []byte(body))
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	cases := []struct {
		name string
		op   operation
		want bool
	}{
		{"profile with access", operation{c: mdapi.Component{Type: "Profile", FullName: "Example", Node: node(profileFile(accessEntry("Ext-P1", true)))}}, true},
		{"permission set with access", operation{c: mdapi.Component{Type: "PermissionSet", FullName: "Example", Node: node(strings.ReplaceAll(profileFile(accessEntry("Ext-P1", true)), "Profile", "PermissionSet"))}}, true},
		{"named credential", operation{c: mdapi.Component{Type: "NamedCredential", FullName: "Api"}}, true},
		{"profile without access", operation{c: mdapi.Component{Type: "Profile", FullName: "Example", Node: node(profileFile())}}, false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			tx, err := f.Pool.Begin(f.ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(f.ctx)
			if err := lockCredentials(f.ctx, tx, f.tenant, []operation{c.op}); err != nil {
				t.Fatal(err)
			}
			var free bool
			// Another connection: the try fails while tx holds the lock.
			if err := f.Pool.QueryRow(f.ctx, "select pg_try_advisory_xact_lock(35104,hashtext($1))", f.tenant).Scan(&free); err != nil {
				t.Fatal(err)
			}
			if free == c.want {
				t.Fatalf("lock held = %v, want %v", !free, c.want)
			}
		})
	}
}
