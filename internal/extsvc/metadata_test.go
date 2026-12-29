package extsvc

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"testing"

	"salescompel/internal/mdapi"
)

// metaMarker stands for the schema's text; no refusal may quote it.
const metaMarker = "SCHEMA-MARKER-105-7c2e"

// metaBase is a file with the required fields only.
const metaBase = "<label>Pets</label><namedCredential>Api</namedCredential><schema>" + metaMarker + "</schema>"

// regTree parses an ExternalServiceRegistration file with body.
func regTree(t *testing.T, body string) *mdapi.Node {
	t.Helper()
	n, err := mdapi.ParseTree("externalServiceRegistrations/Pets.externalServiceRegistration",
		[]byte(`<?xml version="1.0" encoding="UTF-8"?><ExternalServiceRegistration xmlns="http://soap.sforce.com/2006/04/metadata">`+body+`</ExternalServiceRegistration>`))
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func opXML(name, active string) string {
	inner := "<name>" + name + "</name>"
	if active != "" {
		inner += "<active>" + active + "</active>"
	}
	return "<operations>" + inner + "</operations>"
}

// TestParseMetadata: each kept field, default and refusal of the spec's
// "Metadata" section; a refusal names its element and never the schema.
func TestParseMetadata(t *testing.T) {
	t.Parallel()
	binding := `<serviceBinding>{"compatibleMediaTypes":{"application/vnd.pets+xml":"Application/JSON","text/csv":"text/plain"}}</serviceBinding>`
	for _, c := range []struct {
		name, file, body string
		// field is the refused element; "-" means accepted.
		field string
		check func(*testing.T, *Metadata)
	}{
		{name: "defaults", body: metaBase, field: "-", check: func(t *testing.T, md *Metadata) {
			if md.Name != "Pets" || md.Label != "Pets" || md.NamedCredential != "Api" || string(md.Schema) != metaMarker ||
				md.Status != StatusComplete || md.ProviderType != ProviderCustom || md.SystemVersion != 9 ||
				md.ServiceBinding != "" || md.Binding != nil || len(md.Operations) != 0 || len(md.Stored) != 0 || len(md.Ignored) != 0 {
				t.Fatalf("%+v", md)
			}
		}},
		{name: "reference wins", body: metaBase + "<namedCredentialReference>Other</namedCredentialReference><description> d </description>", field: "-",
			check: func(t *testing.T, md *Metadata) {
				if md.NamedCredential != "Other" || md.Description != "d" {
					t.Fatalf("%+v", md)
				}
			}},
		{name: "reference alone", body: "<label>Pets</label><namedCredentialReference>Ref</namedCredentialReference><schema>x</schema>", field: "-",
			check: func(t *testing.T, md *Metadata) {
				if md.NamedCredential != "Ref" {
					t.Fatal(md.NamedCredential)
				}
			}},
		{name: "every kept field", body: metaBase + binding + "<schemaType>OpenApi</schemaType><status>incomplete</status>" +
			"<registrationProviderType>schemainferred</registrationProviderType><systemVersion>3</systemVersion>" +
			"<schemaUploadFileName>pets</schemaUploadFileName><schemaUploadFileExtension>json</schemaUploadFileExtension>" +
			"<schemaUrl>https://example.com/pets.json</schemaUrl><schemaAbsoluteUrl></schemaAbsoluteUrl>" +
			"<registrationProvider></registrationProvider><fullName>Pets</fullName>" +
			opXML("getPet", "true") + opXML("listPets", "false") + opXML("addPet", "") + "<someFutureField>x</someFutureField><someFutureField/>",
			field: "-", check: func(t *testing.T, md *Metadata) {
				wantOps := []OperationSetting{{"getPet", true}, {"listPets", false}, {"addPet", false}}
				wantStored := map[string]string{"schemaUploadFileName": "pets", "schemaUploadFileExtension": "json", "schemaUrl": "https://example.com/pets.json"}
				wantBinding := map[string]string{"application/vnd.pets+xml": "application/json", "text/csv": "text/plain"}
				if md.Status != StatusIncomplete || md.ProviderType != ProviderSchemaInferred || md.SystemVersion != 3 ||
					!strings.Contains(md.ServiceBinding, "compatibleMediaTypes") || !maps.Equal(md.Binding, wantBinding) ||
					!slices.Equal(md.Operations, wantOps) || !maps.Equal(md.Stored, wantStored) || !slices.Equal(md.Ignored, []string{"someFutureField"}) {
					t.Fatalf("%+v", md)
				}
			}},
		{name: "status Complete in capitals", body: metaBase + "<status>COMPLETE</status><registrationProviderType>Standard</registrationProviderType>", field: "-",
			check: func(t *testing.T, md *Metadata) {
				if md.Status != StatusComplete || md.ProviderType != ProviderStandard {
					t.Fatalf("%+v", md)
				}
			}},
		{name: "system version 1", body: metaBase + "<systemVersion>1</systemVersion>", field: "-", check: func(t *testing.T, md *Metadata) {
			if md.SystemVersion != 1 {
				t.Fatal(md.SystemVersion)
			}
		}},
		{name: "empty binding object", body: metaBase + `<serviceBinding>{"compatibleMediaTypes":{}}</serviceBinding>`, field: "-",
			check: func(t *testing.T, md *Metadata) {
				if md.Binding == nil || len(md.Binding) != 0 {
					t.Fatal(md.Binding)
				}
			}},
		{name: "root", body: "", field: ""},
		{name: "file name", file: "Bad__Name", body: metaBase, field: "fullName"},
		{name: "file name trailing underscore", file: "Pets_", body: metaBase, field: "fullName"},
		{name: "label missing", body: "<namedCredential>Api</namedCredential><schema>" + metaMarker + "</schema>", field: "label"},
		{name: "label blank", body: "<label> </label>" + metaBase[len("<label>Pets</label>"):], field: "label"},
		{name: "label too long", body: "<label>" + strings.Repeat("é", 256) + "</label>" + metaBase[len("<label>Pets</label>"):], field: "label"},
		{name: "label twice", body: metaBase + "<label>Again</label>", field: "label"},
		{name: "label with children", body: "<label><x>y</x></label>" + metaBase[len("<label>Pets</label>"):], field: "label"},
		{name: "no named credential", body: "<label>Pets</label><schema>" + metaMarker + "</schema>", field: "namedCredential"},
		{name: "schema missing", body: "<label>Pets</label><namedCredential>Api</namedCredential>", field: "schema"},
		{name: "schema blank", body: "<label>Pets</label><namedCredential>Api</namedCredential><schema>  </schema><schemaUrl>https://example.com/s</schemaUrl>", field: "schema"},
		{name: "schema type", body: metaBase + "<schemaType>Wsdl</schemaType>", field: "schemaType"},
		{name: "binding not JSON", body: metaBase + "<serviceBinding>" + metaMarker + "</serviceBinding>", field: "serviceBinding"},
		{name: "binding other member", body: metaBase + `<serviceBinding>{"compatibleMediaTypes":{},"x":1}</serviceBinding>`, field: "serviceBinding"},
		{name: "binding target", body: metaBase + `<serviceBinding>{"compatibleMediaTypes":{"a/b":"application/xml"}}</serviceBinding>`, field: "serviceBinding"},
		{name: "binding value not text", body: metaBase + `<serviceBinding>{"compatibleMediaTypes":{"a/b":1}}</serviceBinding>`, field: "serviceBinding"},
		{name: "binding null", body: metaBase + `<serviceBinding>{"compatibleMediaTypes":null}</serviceBinding>`, field: "serviceBinding"},
		{name: "binding trailing text", body: metaBase + `<serviceBinding>{"compatibleMediaTypes":{}} {}</serviceBinding>`, field: "serviceBinding"},
		{name: "provider type", body: metaBase + "<registrationProviderType>MuleSoft</registrationProviderType>", field: "registrationProviderType"},
		{name: "status", body: metaBase + "<status>Draft</status>", field: "status"},
		{name: "system version 0", body: metaBase + "<systemVersion>0</systemVersion>", field: "systemVersion"},
		{name: "system version 10", body: metaBase + "<systemVersion>10</systemVersion>", field: "systemVersion"},
		{name: "system version text", body: metaBase + "<systemVersion>nine</systemVersion>", field: "systemVersion"},
		{name: "operation twice", body: metaBase + opXML("getPet", "true") + opXML("GETPET", "false"), field: "operations"},
		{name: "operation without name", body: metaBase + opXML(" ", "true"), field: "operations"},
		{name: "operation active", body: metaBase + opXML("getPet", "yes"), field: "operations"},
		{name: "registrationProvider", body: metaBase + "<registrationProvider>x</registrationProvider>", field: "registrationProvider"},
		{name: "registrationProviderAsset", body: metaBase + "<registrationProviderAsset>x</registrationProviderAsset>", field: "registrationProviderAsset"},
		{name: "catalogedApiVersion", body: metaBase + "<catalogedApiVersion>1</catalogedApiVersion>", field: "catalogedApiVersion"},
		{name: "serviceName", body: metaBase + "<serviceName>x</serviceName>", field: "serviceName"},
		{name: "providerAssetEndpoint", body: metaBase + "<providerAssetEndpoint>x</providerAssetEndpoint>", field: "providerAssetEndpoint"},
		{name: "serviceDescriptor", body: metaBase + "<serviceDescriptor><x>y</x></serviceDescriptor>", field: "serviceDescriptor"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			file := c.file
			if file == "" {
				file = "Pets"
			}
			root := regTree(t, c.body)
			if c.name == "root" {
				root = &mdapi.Node{Name: "NamedCredential"}
			}
			md, err := ParseMetadata(file, root)
			if c.field == "-" {
				if err != nil {
					t.Fatal(err)
				}
				c.check(t, md)
				return
			}
			var me *MetadataError
			if !errors.As(err, &me) || md != nil {
				t.Fatalf("got %+v, %v; want a refusal of %q", md, err, c.field)
			}
			if me.Field != c.field || me.Reason == "" {
				t.Fatalf("refused %q (%s), want %q", me.Field, me.Reason, c.field)
			}
			if strings.Contains(err.Error(), metaMarker) {
				t.Fatal("the refusal quotes the schema or the binding")
			}
		})
	}
}

// TestParseMetadataOperations: CheckOperations takes the names of the
// model's operations in any case and refuses any other (the spec, "Rules").
func TestParseMetadataOperations(t *testing.T) {
	t.Parallel()
	m := &Model{Operations: []Operation{{Name: "getPet"}, {Name: "listPets"}}}
	md, err := ParseMetadata("Pets", regTree(t, metaBase+opXML("GETPET", "true")+opXML("listPets", "")))
	if err != nil {
		t.Fatal(err)
	}
	if err := md.CheckOperations(m); err != nil {
		t.Fatal(err)
	}
	if reg := md.Registration("3.0.3"); !reg.Active["GETPET"] || reg.Active["listPets"] || reg.SourceVersion != "3.0.3" || reg.NamedCredential != "Api" {
		t.Fatalf("%+v", reg)
	}
	md.Operations = append(md.Operations, OperationSetting{Name: "deletePet", Active: false})
	var me *MetadataError
	if err := md.CheckOperations(m); !errors.As(err, &me) || me.Field != "operations" || !strings.Contains(me.Reason, "deletePet") {
		t.Fatal(err)
	}
}

// TestParseMetadataNames: the name rule and the fold of the unique index.
func TestParseMetadataNames(t *testing.T) {
	t.Parallel()
	for name, ok := range map[string]bool{"Pets": true, "Pets_v2": true, "a1": true, "1a": false, "_a": false, "a__b": false, "a_": false,
		"a-b": false, "": false, strings.Repeat("a", 255): true, strings.Repeat("a", 256): false, "Ünits": false} {
		if ValidName(name) != ok {
			t.Errorf("ValidName(%q) = %t", name, !ok)
		}
	}
	if got := FoldName("PeTs_Ä"); got != "pets_Ä" {
		t.Fatal(got)
	}
}
