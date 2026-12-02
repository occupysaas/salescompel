package apicontract

import (
	"os"
	"strings"
	"testing"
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
		"candidateDescribeLayouts", "candidateDescribeLayoutRecordType", "x-source:\n        - https://developer.salesforce.com/docs/atlas.en-us.api_rest.meta/api_rest/resources_sobject_layouts.htm",
		"DescribeLayouts:", "DescribeLayout:", "LayoutSection:", "LayoutItem:",
		"00h000000000000000", "012000000000000AAA", "buttonLayoutSection", "quickActionList",
	} {
		if !strings.Contains(contract, marker) {
			t.Errorf("missing layout contract marker %s", marker)
		}
	}
}
