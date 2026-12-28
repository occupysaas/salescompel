package metadeploy

import (
	"fmt"
	"strings"
	"testing"

	"salescompel/internal/extsvc"
	"salescompel/internal/mdapi"
)

// serviceMarker is placed as a value in refused documents; no failure may
// quote it.
const serviceMarker = "VALUE-MARKER-105-a91f"

// lowerServiceLimits sets the counts of D105-10 for one test.
func lowerServiceLimits(t *testing.T, l extsvc.Limits) {
	t.Helper()
	old := externalServiceLimits
	externalServiceLimits = l
	t.Cleanup(func() { externalServiceLimits = old })
}

// TestExternalServiceRefusals: refusals of the file, of conversion and of
// the counts write nothing and bump nothing, and no failure quotes a value
// of the document. The tenant holds Pets (getPet active), which counts one
// registration, two operations (one active), two objects (one active) and
// three properties.
func TestExternalServiceRefusals(t *testing.T) {
	f := setup(t)
	f.Keys = credentialRing(t)
	files := credentialFiles()
	files[esPath("Pets")] = registrationFile("Pets", "Api", petsSchema, operationEntry("getPet", true))
	mustSucceed(t, f.serviceDeploy(files, rollbackOnError))
	catalog, setupRev := f.catalogRevision(), f.setupRevision()
	unchanged := func(t *testing.T, names ...string) {
		t.Helper()
		if f.catalogRevision() != catalog || f.setupRevision() != setupRev || f.serviceRevision("Pets") != 1 ||
			f.count("select count(*) from sc_setup.external_service_registrations where tenant_id=$1") != 1 {
			t.Fatal("a refused deploy wrote or bumped something")
		}
		for _, name := range names {
			if n := f.count("select count(*) from sc_setup.metadata_components where tenant_id=$1 and full_name=$2", name); n != 0 {
				t.Fatalf("%s was stored as a component", name)
			}
		}
	}
	refusal := func(t *testing.T, r mdapi.DeployResult, name, want string) {
		t.Helper()
		e := problems(messages(r, externalServiceType, name), "Error")
		if len(e) != 1 || !strings.Contains(e[0], want) {
			t.Fatalf("%s: %q, want %q", name, e, want)
		}
	}

	t.Run("file", func(t *testing.T) {
		r := f.serviceDeploy(map[string]string{
			esPath("BadCred"):   registrationFile("BadCred", "Missing", petsSchema),
			esPath("BadStatus"): registrationFile("BadStatus", "Api", petsSchema, "<status>Draft</status>"),
			esPath("BadOp"):     registrationFile("BadOp", "Api", petsSchema, operationEntry("deletePet", true)),
			esPath("BadField"):  registrationFile("BadField", "Api", petsSchema, "<serviceName>x</serviceName>"),
		}, mdapi.DeployOptions{})
		refusal(t, r, "BadCred", "In field: namedCredential - no NamedCredential named Missing found")
		refusal(t, r, "BadStatus", "In field: status")
		refusal(t, r, "BadOp", "In field: operations - no operation named deletePet")
		refusal(t, r, "BadField", "In field: serviceName")
		unchanged(t, "BadCred", "BadStatus", "BadOp", "BadField")
	})

	t.Run("no value quoted", func(t *testing.T) {
		docs := map[string][2]string{
			"Blocked": {petsWith(t, `"Owner":{"type":"object",`, `"Owner":{"type":"object","example":"`+serviceMarker+`","not":{"type":"string"},`),
				"not at /components/schemas/Owner/not"},
			"Syntax":  {`{"openapi":"3.0.3","info":{"title":"` + serviceMarker, "In field: schema - syntax"},
			"Version": {petsWith(t, `"openapi":"3.0.3"`, `"openapi":"`+serviceMarker+`"`), "In field: schema - version"},
			"Dup":     {"openapi: 3.0.3\ninfo: {title: " + serviceMarker + ", title: " + serviceMarker + "}\npaths: {}\n", "In field: schema - duplicate-key"},
			"Pets": {petsWith(t, `"name":{"type":"string"},"age"`, `"name":{"type":"boolean","description":"`+serviceMarker+`"},"age"`),
				"(type-changed)"},
		}
		files := map[string]string{}
		for name, d := range docs {
			files[esPath(name)] = registrationFile(name, "Api", d[0], operationEntry("getPet", name == "Pets" || name == "Blocked"))
		}
		r := f.serviceDeploy(files, mdapi.DeployOptions{})
		for name, d := range docs {
			refusal(t, r, name, d[1])
		}
		for _, m := range r.Details.ComponentFailures {
			if strings.Contains(m.Problem, serviceMarker) {
				t.Errorf("%s quotes a value: %s", m.FullName, m.Problem)
			}
		}
		if n := f.count("select count(*) from sc_setup.metadata_jobs where tenant_id=$1 and strpos(coalesce(result::text,''),$2)>0", serviceMarker); n != 0 {
			t.Fatal("a job result quotes a value of the document")
		}
		unchanged(t, "Blocked", "Syntax", "Version", "Dup")
	})

	// extra lists both operations of petsSchema as active: one registration,
	// two operations and two objects (all active), three properties. With
	// Pets the tenant then counts 2, 4 (3 active), 4 (3 active) and 6.
	extra := func(name string) string {
		return registrationFile(name, "Api", petsSchema, operationEntry("getPet", true), operationEntry("listOwners", true))
	}
	total := extsvc.Limits{Registrations: 2, TotalOperations: 4, ActiveOperations: 3, TotalObjects: 4, ActiveObjects: 3, Properties: 6}
	for _, c := range []struct {
		name, what string
		count      int
		lower      func(*extsvc.Limits)
	}{
		{"registrations", "External Service registrations", 2, func(l *extsvc.Limits) { l.Registrations-- }},
		{"total operations", "External Service operations", 4, func(l *extsvc.Limits) { l.TotalOperations-- }},
		{"active operations", "active External Service operations", 3, func(l *extsvc.Limits) { l.ActiveOperations-- }},
		{"total objects", "External Service objects", 4, func(l *extsvc.Limits) { l.TotalObjects-- }},
		{"active objects", "active External Service objects", 3, func(l *extsvc.Limits) { l.ActiveObjects-- }},
		{"properties", "External Service properties", 6, func(l *extsvc.Limits) { l.Properties-- }},
	} {
		t.Run("count of "+c.name, func(t *testing.T) {
			l := total
			c.lower(&l)
			lowerServiceLimits(t, l)
			r := f.serviceDeploy(map[string]string{esPath("Extra"): extra("Extra")}, mdapi.DeployOptions{})
			refusal(t, r, "Extra", fmt.Sprintf("In field: schema - the organization would have %d %s, more than the limit of %d", c.count, c.what, c.count-1))
			unchanged(t, "Extra")
		})
	}

	t.Run("count with this deploy", func(t *testing.T) {
		l := extsvc.DefaultLimits()
		l.Registrations = 2
		lowerServiceLimits(t, l)
		r := f.serviceDeploy(map[string]string{esPath("Extra"): extra("Extra"), esPath("Extra2"): extra("Extra2")}, rollbackOnError)
		refusal(t, r, "Extra2", "the organization would have 3 External Service registrations, more than the limit of 2")
		if len(problems(messages(r, externalServiceType, "Extra"), "Error")) != 0 {
			t.Fatal("the first registration of the bundle was refused")
		}
		unchanged(t, "Extra", "Extra2")
	})

	t.Run("count at the limits", func(t *testing.T) {
		lowerServiceLimits(t, total)
		mustSucceed(t, f.serviceDeploy(map[string]string{esPath("Extra"): extra("Extra")}, rollbackOnError))
		if f.serviceRevision("Extra") != 1 || f.setupRevision() <= setupRev {
			t.Fatal("a registration at the limits was not stored")
		}
	})
}
