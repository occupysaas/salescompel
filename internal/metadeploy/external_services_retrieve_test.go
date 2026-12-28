package metadeploy

import (
	"maps"
	"slices"
	"testing"

	"salescompel/internal/extsvc"
	"salescompel/internal/mdapi"
)

// petsYAML is a 3.0 YAML document with a UTF-8 byte order mark and text that
// XML must escape (<, &, quotes): its retrieve must give the same bytes.
const petsYAML = "\ufeffopenapi: 3.0.3\ninfo:\n  title: Pets\n  version: \"1\"\n  description: 'a < b & \"c\" ''d'''\n" +
	"paths:\n  /pets/{id}:\n    get:\n      operationId: getPet\n      parameters:\n        - name: id\n          in: path\n" +
	"          required: true\n          schema:\n            type: string\n      responses:\n        \"200\":\n" +
	"          description: ok\n          content:\n            application/json:\n              schema:\n" +
	"                type: object\n                properties:\n                  name:\n                    type: string\n"

// retrievedService parses a retrieved registration file: its tree, and the
// file as a deploy reads it.
func retrievedService(t *testing.T, name string, raw []byte) (*mdapi.Node, *extsvc.Metadata) {
	t.Helper()
	if raw == nil {
		t.Fatalf("no file for %s", name)
	}
	n, err := mdapi.ParseTree(name, raw)
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	md, err := extsvc.ParseMetadata(name, n)
	if err != nil {
		t.Fatalf("%s: %v\n%s", name, err, raw)
	}
	return n, md
}

// TestExternalServiceRetrieve: a retrieve is generated from the tables. The
// schema comes back byte for byte (a JSON document and a YAML one with a
// BOM), schemaType is OpenApi, every operation is listed by name, the other
// kept fields are as deployed, and the retrieved file deploys again
// unchanged. A Setup change to the row shows in the next retrieve; a
// component stored before Plan 105 is returned as stored.
func TestExternalServiceRetrieve(t *testing.T) {
	f := setup(t)
	f.Keys = credentialRing(t)
	files := credentialFiles()
	files[esPath("Pets")] = registrationFile("Pets", "Api", petsSchema, operationEntry("getPet", true),
		"<description>Pet store</description><systemVersion>7</systemVersion>",
		"<schemaUploadFileName>pets</schemaUploadFileName><schemaUploadFileExtension>json</schemaUploadFileExtension>")
	files[esPath("PetsYaml")] = registrationFile("Pets YAML", "Api", petsYAML, "<status>incomplete</status>")
	mustSucceed(t, f.serviceDeploy(files, rollbackOnError))
	const oldFile = "<ExternalServiceRegistration><label>Old</label></ExternalServiceRegistration>"
	f.storedComponent(externalServiceType, "Old", oldFile)

	a, r := f.retrieve(member(externalServiceType, "*"))
	if len(r.Messages) != 0 {
		t.Fatalf("messages %+v", r.Messages)
	}
	n, md := retrievedService(t, "Pets", a.Files[esPath("Pets")])
	if md.Label != "Pets" || md.Description != "Pet store" || md.NamedCredential != "Api" || md.Status != extsvc.StatusComplete ||
		md.ProviderType != extsvc.ProviderCustom || md.SystemVersion != 7 || len(md.Ignored) != 0 || n.Value("schemaType") != "OpenApi" {
		t.Errorf("Pets: %+v, schemaType %q", md, n.Value("schemaType"))
	}
	if string(md.Schema) != petsSchema {
		t.Error("Pets: the retrieved schema differs from the deployed one")
	}
	if want := []extsvc.OperationSetting{{Name: "getPet", Active: true}, {Name: "listOwners"}}; !slices.Equal(md.Operations, want) {
		t.Errorf("Pets operations %+v", md.Operations)
	}
	if want := map[string]string{"schemaUploadFileName": "pets", "schemaUploadFileExtension": "json"}; !maps.Equal(md.Stored, want) {
		t.Errorf("Pets stored fields %v", md.Stored)
	}
	_, yml := retrievedService(t, "PetsYaml", a.Files[esPath("PetsYaml")])
	if string(yml.Schema) != petsYAML || yml.Label != "Pets YAML" || yml.Status != extsvc.StatusIncomplete || yml.SystemVersion != extsvc.DefaultSystemVersion {
		t.Errorf("PetsYaml: same schema %t, %+v", string(yml.Schema) == petsYAML, yml)
	}
	if want := []extsvc.OperationSetting{{Name: "getPet"}}; !slices.Equal(yml.Operations, want) {
		t.Errorf("PetsYaml operations %+v", yml.Operations)
	}
	if got := string(a.Files["x/Old"]); got != oldFile {
		t.Errorf("the stored component came back as %q", got)
	}

	t.Run("the retrieved file deploys unchanged", func(t *testing.T) {
		rr := f.serviceDeploy(map[string]string{esPath("Pets"): string(a.Files[esPath("Pets")])}, rollbackOnError)
		mustSucceed(t, rr)
		if ms := messages(rr, externalServiceType, "Pets"); len(ms) != 1 || ms[0].Changed || f.serviceRevision("Pets") != 1 {
			t.Fatalf("%+v, revision %d", ms, f.serviceRevision("Pets"))
		}
	})

	t.Run("a Setup change shows", func(t *testing.T) {
		f.credExec("update sc_setup.external_service_registrations set label='Changed' where tenant_id=$1 and name='Pets'", f.tenant)
		f.credExec("update sc_setup.external_service_operations set active=true where tenant_id=$1 and name='listOwners'", f.tenant)
		a, r := f.retrieve(member(externalServiceType, "Pets"))
		if len(r.Messages) != 0 || a.Files[esPath("PetsYaml")] != nil {
			t.Fatalf("messages %+v, files %v", r.Messages, slices.Collect(maps.Keys(a.Files)))
		}
		_, md := retrievedService(t, "Pets", a.Files[esPath("Pets")])
		if want := []extsvc.OperationSetting{{Name: "getPet", Active: true}, {Name: "listOwners", Active: true}}; md.Label != "Changed" || !slices.Equal(md.Operations, want) {
			t.Errorf("after the change: label %q, operations %+v", md.Label, md.Operations)
		}
	})

	t.Run("describe", func(t *testing.T) {
		desc, err := DescribeMetadata(f.ctx, f.Pool, f.tenant)
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(desc.MetadataObjects, func(o mdapi.MetadataObject) bool { return o.XMLNameValue == externalServiceType })
		if i < 0 || desc.MetadataObjects[i].DirectoryName != "externalServiceRegistrations" || desc.MetadataObjects[i].Suffix != "externalServiceRegistration" {
			t.Fatalf("describe has no %s with its folder", externalServiceType)
		}
	})
}

// TestExternalServiceNodeEscapes: the written schema parses back to the
// same text for every character XML escapes, a BOM, CR LF and a tab (no
// database).
func TestExternalServiceNodeEscapes(t *testing.T) {
	t.Parallel()
	source := "\ufeff{\"a\":\"<b> & 'c' \\\"d\\\"\",\r\n\t\"e\":\"]]>\"}\n"
	st := &extsvc.Stored{Name: "Esc", Label: "Esc", NamedCredential: "Api", Status: extsvc.StatusComplete, ProviderType: extsvc.ProviderCustom,
		SystemVersion: 9, Source: []byte(source), Operations: []extsvc.OperationSetting{{Name: "zeta"}, {Name: "Alpha", Active: true}}}
	n, err := mdapi.ParseTree("Esc", serviceNode(st).Marshal())
	if err != nil {
		t.Fatal(err)
	}
	if got := n.Value("schema"); got != source {
		t.Errorf("schema %q, want %q", got, source)
	}
	var names []string
	for _, c := range n.Children {
		names = append(names, c.Name)
	}
	want := []string{"label", "namedCredential", "operations", "operations", "registrationProviderType", "schema", "schemaType", "status", "systemVersion"}
	if !slices.Equal(names, want) {
		t.Errorf("elements %v", names)
	}
	if first := n.Child("operations"); first == nil || first.Value("name") != "Alpha" {
		t.Error("operations are not in name order")
	}
}
