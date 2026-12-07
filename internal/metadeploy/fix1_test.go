package metadeploy

import (
	"fmt"
	"strings"
	"testing"
)

func manifest(typ string, members ...string) string {
	var b strings.Builder
	b.WriteString("<Package><types>")
	for _, m := range members {
		b.WriteString("<members>" + m + "</members>")
	}
	return b.String() + "<name>" + typ + "</name></types></Package>"
}

func (f fixture) remainder(typ, name string) (string, bool) {
	var xml string
	err := f.Pool.QueryRow(f.ctx, "select xml from sc_setup.metadata_remainders where tenant_id=$1 and type=$2 and full_name=$3", f.tenant, typ, name).Scan(&xml)
	return xml, err == nil
}

func TestDeployMissingStandardParentsAndTargets(t *testing.T) {
	const rt = "<recordTypes><fullName>R</fullName><label>R</label><active>true</active></recordTypes>"
	cases := []struct {
		name, typ, member, file, xml string
	}{
		{"field", "CustomField", "%s.Foo__c", "objects/%s.object", "<CustomObject>" + fieldXML("Foo__c", "Text", "<length>80</length>") + "</CustomObject>"},
		{"recordType", "RecordType", "%s.R", "objects/%s.object", "<CustomObject>" + rt + "</CustomObject>"},
		{"reference", "CustomField", "Account.Ref__c", "objects/Account.object", "<CustomObject>" + fieldXML("Ref__c", "Lookup", "<referenceTo>%s</referenceTo><relationshipName>Refs</relationshipName>") + "</CustomObject>"},
	}
	for _, c := range cases {
		for _, target := range []string{"Case", "Missing__c"} {
			t.Run(c.name+"/"+target, func(t *testing.T) {
				f := setup(t)
				member, file, xml := c.member, c.file, c.xml
				if c.name == "reference" {
					xml = fmt.Sprintf(xml, target)
				} else {
					member, file = fmt.Sprintf(member, target), fmt.Sprintf(file, target)
				}
				r := f.files(map[string]string{file: xml, "package.xml": manifest(c.typ, member)})
				if target == "Case" {
					if !r.Success || len(r.Details.ComponentFailures) != 0 {
						t.Fatal(r.ErrorMessage, r.Details)
					}
					info := false
					for _, m := range r.Details.ComponentSuccesses {
						info = info || (m.ProblemType == "Info" && m.Problem == storedText && m.FullName == member)
					}
					if !info {
						t.Fatal("no stored Info message", r.Details)
					}
					if x, ok := f.remainder(c.typ, member); !ok || x == "" {
						t.Fatal("not stored", member)
					}
					return
				}
				if r.Status != "Failed" || len(r.Details.ComponentFailures) != 1 {
					t.Fatal(r.Status, r.Details)
				}
				want := "In field: object - no CustomObject named Missing__c found"
				if c.name == "reference" {
					want = "In field: referenceTo - no CustomObject named Missing__c found"
				}
				if got := r.Details.ComponentFailures[0].Problem; got != want {
					t.Fatal(got)
				}
			})
		}
	}
}
