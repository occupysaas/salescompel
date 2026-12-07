package mdapi

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

func examples() []DeployResult {
	d := time.Date(2000, 1, 2, 3, 4, 5, 0, time.UTC)
	zero, one, two, size := 0, 1, 2, 200
	manifest := DeployMessage{Changed: true, FileName: "package.xml", FullName: "package.xml", CreatedDate: &d, Success: true}
	field := DeployMessage{
		Changed: true, Created: true, CreatedDate: &d, ComponentType: "CustomField",
		FileName: "objects/Compat_P35_Obj__c.object", FullName: "Compat_P35_Obj__c.Compat_P35_Txt__c", Success: true,
	}
	r := DeployResult{
		NumberComponentErrors: &zero, NumberComponentsDeployed: &one, NumberComponentsTotal: &one,
		NumberFiles: &two, NumberTestErrors: &zero, NumberTestsCompleted: &zero, NumberTestsTotal: &zero,
		ZipSize: &size, ID: "Compat_P35_Job", CheckOnly: true, RollbackOnError: true,
		CreatedDate: &d, CompletedDate: &d, LastModifiedDate: &d, StartDate: &d,
		Done: true, Success: true, Status: "Succeeded", Details: &DeployDetails{ComponentSuccesses: []DeployMessage{field, manifest}},
	}
	f := r
	f.NumberComponentErrors = &one
	f.NumberComponentsDeployed = &zero
	f.Success = false
	f.Status = "Failed"
	f.Details = &DeployDetails{ComponentSuccesses: []DeployMessage{manifest}, ComponentFailures: []DeployMessage{{
		ComponentType: "CustomObject", FileName: field.FileName, FullName: "Compat_P35_Obj__c", LineNumber: 6, ColumnNumber: 34,
		CreatedDate: &d, Problem: "Error parsing file: 'NotARealType' is not a valid value for the enum 'FieldType'", ProblemType: "Error",
	}}}
	return []DeployResult{r, f}
}

func TestDeployResultSOAPGolden(t *testing.T) {
	for _, r := range examples() {
		b, e := os.ReadFile("testdata/" + r.Status + ".xml")
		if e != nil || strings.TrimSpace(string(b)) != string(r.SOAP(true)) {
			t.Fatal(r.Status, e, string(r.SOAP(true)))
		}
		if strings.Contains(string(r.SOAP(false)), "<details>") {
			t.Fatal(r.Status)
		}
	}
}

func TestDeployResultRESTGolden(t *testing.T) {
	for _, r := range examples() {
		b, e := os.ReadFile("testdata/" + r.Status + ".json")
		if e != nil {
			t.Fatal(e)
		}
		var want, got any
		if e = json.Unmarshal(b, &want); e != nil {
			t.Fatal(e)
		}
		b, e = json.Marshal(r.REST())
		if e != nil {
			t.Fatal(e)
		}
		if e = json.Unmarshal(b, &got); e != nil || !reflect.DeepEqual(got, want) {
			t.Fatal(string(b), e)
		}
	}
}
