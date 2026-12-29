package metadeploy

import (
	"slices"
	"testing"

	"salescompel/internal/mdapi"
)

// The flows of the delete tests are Drafts, which a deploy stores without
// compiling (an externalService action compiles only from Task 18 on).
const (
	// callsPets calls an operation of Pets, the registration named in
	// another case.
	callsPets = `<actionCalls><name>Call</name><label>Call</label><locationX>0</locationX><locationY>0</locationY>` +
		`<actionName>pets.getPet</actionName><actionType>externalService</actionType></actionCalls>`
	// typedPets declares a variable of one of Pets' types.
	typedPets = `<variables><name>pet</name><apexClass>ExternalService__Pets_Pet</apexClass><dataType>Apex</dataType>` +
		`<isCollection>false</isCollection><isInput>false</isInput><isOutput>false</isOutput></variables>`
)

func serviceFlow(label, body string) string {
	return xmlHead + `<Flow xmlns="http://soap.sforce.com/2006/04/metadata">` + body + `<label>` + label +
		`</label><processType>AutoLaunchedFlow</processType><start/></Flow>`
}

func (f fixture) serviceFlowDeploy(files map[string]string, opts mdapi.DeployOptions) mdapi.DeployResult {
	f.t.Helper()
	files["package.xml"] = manifestOf("ExternalCredential", "NamedCredential", externalServiceType, "Flow")
	return f.deploy(archive(f.t, files), opts)
}

// destructiveTypes is a destructive manifest with the types in the order
// given.
func destructiveTypes(types ...mdapi.PackageType) string {
	return string(mdapi.Package{Types: types}.Marshal())
}

func TestExternalServiceDestructiveOrder(t *testing.T) {
	t.Parallel()
	in := []mdapi.PackageType{member("WorkflowRule", "W"), member("ExternalCredential", "E"), member("CustomField", "A.F__c"),
		member("NamedCredential", "N"), member(externalServiceType, "R"), member("Flow", "X"), member("FlowDefinition", "X")}
	var got []string
	for _, p := range destructiveOrder(in) {
		got = append(got, p.Name)
	}
	want := []string{"WorkflowRule", "Flow", externalServiceType, "NamedCredential", "ExternalCredential", "CustomField", "FlowDefinition"}
	if !slices.Equal(got, want) {
		t.Fatal(got)
	}
	// Without a credential or registration nothing moves.
	plain := []mdapi.PackageType{member("CustomField", "A.F__c"), member("Flow", "X")}
	if got := destructiveOrder(plain); !slices.Equal(got[0].Members, plain[0].Members) || got[1].Name != "Flow" {
		t.Fatal(got)
	}
}

// TestExternalServiceDelete: on one tenant, a registration's delete is
// refused while a stored flow version calls one of its operations or uses
// one of its types, and a Named Credential's while a registration names it
// (also one this deploy writes). One manifest that lists the Named
// Credential, the registration and both flows in the wrong order deletes
// them all, its operations with it, and raises sc_catalog.revisions and
// sc_setup.revisions (D105-16). A registration that doesn't exist gives the
// missing-component warning.
func TestExternalServiceDelete(t *testing.T) {
	f := setup(t)
	f.Keys = credentialRing(t)
	files := credentialFiles()
	files[esPath("Pets")] = registrationFile("Pets", "Api", petsSchema, operationEntry("getPet", true))
	files["flows/CallsPets.flow"] = serviceFlow("Calls", callsPets)
	files["flows/TypedPets.flow"] = serviceFlow("Typed", typedPets)
	mustSucceed(t, f.serviceFlowDeploy(files, rollbackOnError))
	if f.versions("CallsPets") == "" || f.versions("TypedPets") == "" {
		t.Fatalf("flows %q %q", f.versions("CallsPets"), f.versions("TypedPets"))
	}
	unchanged := func(t *testing.T) {
		t.Helper()
		if f.serviceRevision("Pets") != 1 || f.count("select count(*) from sc_setup.external_service_operations where tenant_id=$1") != 2 ||
			f.count("select count(*) from sc_setup.named_credentials where tenant_id=$1 and name='Api'") != 1 ||
			f.versions("CallsPets") == "" || f.versions("TypedPets") == "" {
			t.Fatal("a refused delete changed the rows")
		}
	}
	refused := func(t *testing.T, r mdapi.DeployResult, kind, name, want string) {
		t.Helper()
		if e := problems(messages(r, kind, name), "Error"); r.Success || !slices.Equal(e, []string{want}) {
			t.Fatalf("%s %s: %q, want %q", kind, name, e, want)
		}
	}

	t.Run("refused while a flow calls it", func(t *testing.T) {
		r := f.serviceFlowDeploy(map[string]string{"destructiveChanges.xml": destructiveOf(externalServiceType, "Pets")}, mdapi.DeployOptions{})
		refused(t, r, externalServiceType, "Pets", serviceInUseText("Pets", "CallsPets"))
		unchanged(t)
	})

	t.Run("refused while a flow uses a type", func(t *testing.T) {
		r := f.serviceFlowDeploy(map[string]string{"destructiveChanges.xml": destructiveTypes(member(externalServiceType, "Pets"), member("Flow", "CallsPets"))}, rollbackOnError)
		refused(t, r, externalServiceType, "Pets", serviceInUseText("Pets", "TypedPets"))
		unchanged(t)
	})

	t.Run("Named Credential refused while a registration names it", func(t *testing.T) {
		r := f.serviceFlowDeploy(map[string]string{"destructiveChanges.xml": destructiveOf("NamedCredential", "Api")}, mdapi.DeployOptions{})
		refused(t, r, "NamedCredential", "Api", namedInUseText("Api", "Pets"))
		unchanged(t)
	})

	all := destructiveTypes(member("NamedCredential", "Api"), member(externalServiceType, "Pets"),
		mdapi.PackageType{Name: "Flow", Members: []string{"CallsPets", "TypedPets"}})

	t.Run("Named Credential refused while this deploy's registration names it", func(t *testing.T) {
		// Validate sees only Pets, which the manifest deletes; the step sees
		// Fresh, which this deploy wrote, and the deploy rolls back.
		r := f.serviceFlowDeploy(map[string]string{esPath("Fresh"): registrationFile("Fresh", "Api", petsSchema), "destructiveChanges.xml": all}, rollbackOnError)
		refused(t, r, "NamedCredential", "Api", namedInUseText("Api", "Fresh"))
		unchanged(t)
		if f.serviceRevision("Fresh") != 0 {
			t.Fatal("the rolled back deploy kept Fresh")
		}
	})

	t.Run("deleted with its flows and its Named Credential", func(t *testing.T) {
		catalog, setupRev := f.catalogRevision(), f.setupRevision()
		r := f.serviceFlowDeploy(map[string]string{"destructiveChanges.xml": all}, rollbackOnError)
		mustSucceed(t, r)
		if ms := messages(r, externalServiceType, "Pets"); len(ms) != 1 || !ms[0].Deleted || !ms[0].Changed {
			t.Fatalf("%+v", ms)
		}
		for _, query := range []string{
			"select count(*) from sc_setup.external_service_registrations where tenant_id=$1",
			"select count(*) from sc_setup.external_service_operations where tenant_id=$1",
			"select count(*) from sc_setup.named_credentials where tenant_id=$1",
		} {
			if n := f.count(query); n != 0 {
				t.Errorf("%d rows: %s", n, query)
			}
		}
		if f.versions("CallsPets") != "" || f.versions("TypedPets") != "" {
			t.Error("a flow was left")
		}
		if f.catalogRevision() <= catalog || f.setupRevision() <= setupRev {
			t.Error("the delete left a revision as it was")
		}
	})

	t.Run("missing", func(t *testing.T) {
		r := f.serviceFlowDeploy(map[string]string{"destructiveChanges.xml": destructiveOf(externalServiceType, "Pets")}, rollbackOnError)
		mustSucceed(t, r)
		if w := problems(messages(r, externalServiceType, "Pets"), "Warning"); !slices.Equal(w, []string{"No " + externalServiceType + " named: Pets found"}) {
			t.Fatal(w)
		}
	})
}
