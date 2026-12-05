package apicontract

import (
	"os"
	"strings"
	"testing"

	"salescompel/internal/metadata"
)

func TestCandidateOpenAPIMatchesSource(t *testing.T) {
	source, err := os.ReadFile("candidate-openapi.yaml")
	if err != nil {
		t.Fatal(err)
	}
	if string(source) != CandidateOpenAPI() {
		t.Fatal("binary contract differs from canonical source")
	}
}

func TestCandidateOAuthContractInventory(t *testing.T) {
	contract := CandidateOpenAPI()
	for _, operation := range []string{"candidateOAuthAuthorizeForm", "candidateOAuthAuthorizeSubmit", "candidateOAuthToken", "candidateOAuthRevoke", "candidateOAuthIntrospect", "candidateOAuthDiscovery", "candidateOAuthIdentity"} {
		if !strings.Contains(contract, "operationId: "+operation) {
			t.Fatalf("missing OAuth operation %s", operation)
		}
	}
	for _, marker := range []string{"openapi: 3.2.1", "authorizationCode:", "clientCredentials:", "OrganizationProjection:", "OAuthError:"} {
		if !strings.Contains(contract, marker) {
			t.Fatalf("missing contract marker %s", marker)
		}
	}
}

func TestCandidateLayoutsOpenAPI(t *testing.T) {
	contract := CandidateOpenAPI()
	for _, marker := range []string{
		"/services/data/v65.0/sobjects/{object}/describe/layouts:",
		"/services/data/v65.0/sobjects/{object}/describe/layouts/{recordTypeId}:",
		"candidateDescribeLayouts", "candidateDescribeLayoutRecordType", "x-source: documented",
		"DescribeLayouts:", "DescribeLayout:", "LayoutSection:", "LayoutItem:",
		"00h000000000000AAA", "012000000000000AAA", "buttonLayoutSection", "quickActionList",
	} {
		if !strings.Contains(contract, marker) {
			t.Errorf("missing layout contract marker %s", marker)
		}
	}
}

// The schemas are closed (additionalProperties: false), so every system
// permission the catalog has on Profile and PermissionSet must be in them.
func TestCandidateSystemPermissionsMatchCatalog(t *testing.T) {
	contract := CandidateOpenAPI()
	has := func(schema, field string) bool {
		_, block, ok := strings.Cut(contract, "\n    "+schema+":\n")
		if !ok {
			t.Fatalf("missing schema %s", schema)
		}
		lines := strings.Split(block, "\n")
		for i, line := range lines {
			if len(line) > 4 && line[4] != ' ' {
				return false // the next schema
			}
			if line == "        "+field+":" {
				return i+1 < len(lines) && lines[i+1] == "          type: boolean"
			}
		}
		return false
	}
	checked := 0
	for _, o := range metadata.SetupObjects() {
		if o.Name != "Profile" && o.Name != "PermissionSet" {
			continue
		}
		for _, f := range o.Fields {
			if !strings.HasPrefix(f.Name, "Permissions") {
				continue
			}
			schemas := []string{o.Name + "Projection", o.Name + "Read"}
			if f.Createable {
				schemas = append(schemas, o.Name+"Create")
			}
			if f.Updateable {
				schemas = append(schemas, o.Name+"Patch")
			}
			for _, schema := range schemas {
				checked++
				if !has(schema, f.Name) {
					t.Errorf("%s: %s is missing or not a boolean", schema, f.Name)
				}
			}
		}
	}
	if checked == 0 {
		t.Fatal("no system permissions in the catalog")
	}
}
