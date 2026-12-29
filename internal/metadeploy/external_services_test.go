package metadeploy

import (
	"encoding/xml"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/mdapi"
	"salescompel/internal/metadata"
)

// petsSchema is a 3.0 document: getPet (a path and a required query
// parameter; 200 is a Pet) and listOwners (200 is an Owner). Pet has a
// required name and an age, Owner a city. With getPet active it counts one
// registration, two operations (one active), two objects (one active) and
// three properties.
const petsSchema = `{"openapi":"3.0.3","info":{"title":"Pets","version":"1"},"paths":{` +
	`"/pets/{id}":{"get":{"operationId":"getPet","parameters":[` +
	`{"name":"id","in":"path","required":true,"schema":{"type":"string"}},` +
	`{"name":"fields","in":"query","required":true,"schema":{"type":"string"}}],` +
	`"responses":{"200":{"description":"ok","content":{"application/json":{"schema":{"$ref":"#/components/schemas/Pet"}}}}}}},` +
	`"/owners":{"get":{"operationId":"listOwners","responses":{"200":{"description":"ok","content":{"application/json":{"schema":{"$ref":"#/components/schemas/Owner"}}}}}}}},` +
	`"components":{"schemas":{` +
	`"Pet":{"type":"object","required":["name"],"properties":{"name":{"type":"string"},"age":{"type":"integer","format":"int32"}}},` +
	`"Owner":{"type":"object","properties":{"city":{"type":"string"}}}}}}`

// petsWith returns petsSchema with each pair of old and new text replaced
// once; the test fails when an old text is not in the document.
func petsWith(t *testing.T, pairs ...string) string {
	t.Helper()
	doc := petsSchema
	for i := 0; i+1 < len(pairs); i += 2 {
		if !strings.Contains(doc, pairs[i]) {
			t.Fatalf("petsSchema has no %q", pairs[i])
		}
		doc = strings.Replace(doc, pairs[i], pairs[i+1], 1)
	}
	return doc
}

// esPath is the zip path of the registration name.
func esPath(name string) string {
	return "externalServiceRegistrations/" + name + ".externalServiceRegistration"
}

// registrationFile is a registration with the label, Named Credential and
// schema, and the extra elements after them.
func registrationFile(label, namedCredential, schema string, extra ...string) string {
	var b strings.Builder
	if err := xml.EscapeText(&b, []byte(schema)); err != nil {
		panic(err)
	}
	return xmlHead + `<ExternalServiceRegistration xmlns="http://soap.sforce.com/2006/04/metadata"><label>` + label +
		"</label><namedCredential>" + namedCredential + "</namedCredential><schema>" + b.String() + "</schema>" +
		strings.Join(extra, "") + "</ExternalServiceRegistration>"
}

func operationEntry(name string, active bool) string {
	return fmt.Sprintf("<operations><active>%t</active><name>%s</name></operations>", active, name)
}

func (f fixture) serviceDeploy(files map[string]string, opts mdapi.DeployOptions) mdapi.DeployResult {
	f.t.Helper()
	files["package.xml"] = manifestOf("ExternalCredential", "NamedCredential", externalServiceType)
	return f.deploy(archive(f.t, files), opts)
}

// catalogRevision is the Revision of a catalog snapshot loaded now.
func (f fixture) catalogRevision() int64 {
	f.t.Helper()
	tx, err := f.Pool.BeginTx(f.ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		f.t.Fatal(err)
	}
	defer tx.Rollback(f.ctx)
	if _, err := tx.Exec(f.ctx, "select set_config('salescompel.tenant_id',$1,true)", f.tenant); err != nil {
		f.t.Fatal(err)
	}
	s, err := metadata.LoadSnapshot(f.ctx, tx, f.tenant)
	if err != nil {
		f.t.Fatal(err)
	}
	return s.Revision
}

// serviceRevision is the row revision of the registration name, 0 when
// there is none.
func (f fixture) serviceRevision(name string) int {
	f.t.Helper()
	return f.count("select coalesce(max(revision),0) from sc_setup.external_service_registrations where tenant_id=$1 and name=$2", name)
}

// credentialFiles are an External Credential and the Named Credential Api.
func credentialFiles() map[string]string {
	return map[string]string{extPath: extFile("Basic", "P1"), apiPath: apiFile("Ext")}
}

func TestExternalServiceRank(t *testing.T) {
	t.Parallel()
	files := map[string]string{"package.xml": manifestOf("NamedCredential", externalServiceType, "PermissionSet", "Profile")}
	files[apiPath] = "<NamedCredential/>"
	files[esPath("Pets")] = "<ExternalServiceRegistration/>"
	files[opsPath] = "<PermissionSet/>"
	files["profiles/Example.profile"] = "<Profile/>"
	a, err := mdapi.ReadZip(archive(t, files), mdapi.DefaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	cs, _, invalid := Components(a)
	var got []string
	for _, c := range cs {
		got = append(got, c.Type)
	}
	if want := []string{"NamedCredential", externalServiceType, "PermissionSet", "Profile"}; invalid != "" || !slices.Equal(got, want) {
		t.Fatal(invalid, got)
	}
}

// TestExternalServiceDeployBumpsCatalog: a Named Credential and a
// registration deploy in one bundle; the registration's rows are written,
// the bytes stored under its name before Plan 105 go, and a snapshot loaded
// after has a higher Revision, with sc_setup.revisions raised too
// (D105-16). An unchanged redeploy changes nothing.
func TestExternalServiceDeployBumpsCatalog(t *testing.T) {
	f := setup(t)
	f.Keys = credentialRing(t)
	f.storedComponent(externalServiceType, "Pets", "<ExternalServiceRegistration/>")
	catalog, setupRev := f.catalogRevision(), f.setupRevision()
	files := credentialFiles()
	files[esPath("Pets")] = registrationFile("Pets", "Api", petsSchema, operationEntry("getPet", true))
	r := f.serviceDeploy(files, rollbackOnError)
	mustSucceed(t, r)
	if ms := messages(r, externalServiceType, "Pets"); len(ms) != 1 || !ms[0].Created || !ms[0].Changed || ms[0].ProblemType != "" {
		t.Fatalf("%+v", ms)
	}
	if f.catalogRevision() <= catalog || f.setupRevision() <= setupRev {
		t.Fatal("the deploy left a revision as it was")
	}
	for _, c := range []struct {
		want  int
		query string
	}{
		{1, `external_service_registrations where tenant_id=$1 and name='Pets' and label='Pets' and named_credential='Api' and status='Complete'
 and provider_type='Custom' and system_version=9 and service_binding is null and description is null and source_version='3.0.3' and source_format='json'
 and properties=3 and revision=1 and strpos(document,'"openapi":"3.2.0"')>0 and created_by='fixture' and stored='{}'::jsonb`},
		{1, "external_service_operations where tenant_id=$1 and name='getPet' and active"},
		// An operation the file does not list is inactive.
		{1, "external_service_operations where tenant_id=$1 and name='listOwners' and not active"},
		{0, "metadata_components where tenant_id=$1 and type='ExternalServiceRegistration'"},
		{0, "metadata_remainders where tenant_id=$1 and type='ExternalServiceRegistration'"},
	} {
		if n := f.count("select count(*) from sc_setup." + c.query); n != c.want {
			t.Errorf("%d, want %d: %s", n, c.want, c.query)
		}
	}
	if n := f.count("select count(*) from sc_setup.external_service_registrations where tenant_id=$1 and source=convert_to($2,'UTF8')", petsSchema); n != 1 {
		t.Fatal("the source is not the schema as deployed")
	}
	setupRev = f.setupRevision()
	r = f.serviceDeploy(map[string]string{esPath("Pets"): files[esPath("Pets")]}, rollbackOnError)
	mustSucceed(t, r)
	if ms := messages(r, externalServiceType, "Pets"); len(ms) != 1 || ms[0].Changed || ms[0].Created {
		t.Fatalf("an unchanged registration: %+v", ms)
	}
	if f.setupRevision() != setupRev || f.serviceRevision("Pets") != 1 {
		t.Fatal("an unchanged redeploy raised a revision")
	}
}

// TestExternalServiceDeploy: a redeploy the update rules allow, one refused
// by each rule (writing and bumping nothing), an Incomplete status and the
// warnings of a successful component, on one tenant.
func TestExternalServiceDeploy(t *testing.T) {
	f := setup(t)
	f.Keys = credentialRing(t)
	files := credentialFiles()
	files[esPath("Pets")] = registrationFile("Pets", "Api", petsSchema, operationEntry("getPet", true))
	mustSucceed(t, f.serviceDeploy(files, rollbackOnError))

	t.Run("redeploy allowed", func(t *testing.T) {
		setupRev := f.setupRevision()
		doc := petsWith(t, `"city":{"type":"string"}`, `"city":{"type":"string"},"zip":{"type":"string"}`)
		r := f.serviceDeploy(map[string]string{esPath("Pets"): registrationFile("Pet Store", "Api", doc,
			operationEntry("getPet", true), operationEntry("listOwners", true))}, rollbackOnError)
		mustSucceed(t, r)
		if ms := messages(r, externalServiceType, "Pets"); len(ms) != 1 || !ms[0].Changed || ms[0].Created {
			t.Fatalf("%+v", ms)
		}
		if f.serviceRevision("Pets") != 2 || f.setupRevision() != setupRev+1 ||
			f.count("select count(*) from sc_setup.external_service_operations where tenant_id=$1 and active") != 2 ||
			f.count("select count(*) from sc_setup.external_service_registrations where tenant_id=$1 and label='Pet Store' and properties=4") != 1 {
			t.Fatal("the redeploy was not stored")
		}
	})

	// Each case breaks one rule against the stored model (getPet and
	// listOwners active, Owner with a zip).
	base := []string{`"city":{"type":"string"}`, `"city":{"type":"string"},"zip":{"type":"string"}`}
	bothActive := []string{operationEntry("getPet", true), operationEntry("listOwners", true)}
	for _, c := range []struct {
		code  string
		pairs []string
		ops   []string
	}{
		{"operation-removed", []string{`"operationId":"getPet"`, `"operationId":"fetchPet"`},
			[]string{operationEntry("fetchPet", true), operationEntry("listOwners", true)}},
		{"operation-deactivated", nil, []string{operationEntry("listOwners", true)}},
		{"parameter-removed", []string{`,{"name":"fields","in":"query","required":true,"schema":{"type":"string"}}`, ""}, bothActive},
		{"property-removed", []string{`"required":["name"],"properties":{"name":{"type":"string"},`, `"properties":{`}, bothActive},
		{"object-removed", []string{`{"$ref":"#/components/schemas/Pet"}`, `{"type":"object","properties":{"name":{"type":"string"}}}`,
			`"Pet":{"type":"object","required":["name"],"properties":{"name":{"type":"string"},"age":{"type":"integer","format":"int32"}}},`, ""}, bothActive},
		{"type-changed", []string{`"name":{"type":"string"},"age"`, `"name":{"type":"boolean"},"age"`}, bothActive},
		{"output-removed", []string{`"responses":{"200":{"description":"ok","content":{"application/json":{"schema":{"$ref":"#/components/schemas/Pet"}}}}}`,
			`"responses":{"201":{"description":"ok","content":{"application/json":{"schema":{"$ref":"#/components/schemas/Pet"}}}}}`}, bothActive},
	} {
		t.Run("refused "+c.code, func(t *testing.T) {
			catalog, setupRev := f.catalogRevision(), f.setupRevision()
			doc := petsWith(t, append(slices.Clone(base), c.pairs...)...)
			r := f.serviceDeploy(map[string]string{esPath("Pets"): registrationFile("Pets", "Api", doc, c.ops...)}, mdapi.DeployOptions{})
			e := problems(messages(r, externalServiceType, "Pets"), "Error")
			if len(e) != 1 || !strings.Contains(e[0], "("+c.code+")") || r.Success {
				t.Fatalf("%q", e)
			}
			if f.serviceRevision("Pets") != 2 || f.catalogRevision() != catalog || f.setupRevision() != setupRev ||
				f.count("select count(*) from sc_setup.external_service_operations where tenant_id=$1 and active") != 2 {
				t.Fatal("a refused redeploy wrote or bumped something")
			}
		})
	}

	t.Run("incomplete", func(t *testing.T) {
		r := f.serviceDeploy(map[string]string{esPath("Draft"): registrationFile("Draft", "Api", petsSchema, "<status>incomplete</status>")}, rollbackOnError)
		mustSucceed(t, r)
		if n := f.count("select count(*) from sc_setup.external_service_registrations where tenant_id=$1 and name='Draft' and status='Incomplete'"); n != 1 {
			t.Fatal("status Incomplete was not stored")
		}
	})

	t.Run("warnings", func(t *testing.T) {
		doc := petsWith(t, `"operationId":"listOwners",`,
			`"operationId":"listOwners","parameters":[{"name":"Authorization","in":"header","schema":{"type":"string"}}],`)
		r := f.serviceDeploy(map[string]string{esPath("Warned"): registrationFile("Warned", "Api", doc, "<someFutureField>x</someFutureField>")}, rollbackOnError)
		mustSucceed(t, r)
		w := problems(messages(r, externalServiceType, "Warned"), "Warning")
		if len(w) != 2 || !strings.Contains(w[0], "reserved-header") || !strings.Contains(w[1], "someFutureField") {
			t.Fatalf("%q", w)
		}
		if f.serviceRevision("Warned") != 1 ||
			f.count("select count(*) from sc_setup.external_service_registrations where tenant_id=$1 and name='Warned' and jsonb_array_length(notes)>0") != 1 {
			t.Fatal("the warned registration was not stored with its notes")
		}
	})
}
