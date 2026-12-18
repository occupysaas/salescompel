package metadeploy

import (
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/assignment"
	"salescompel/internal/mdapi"
	"salescompel/internal/metadata"
)

func (f fixture) retrieveLeadRules() string {
	f.t.Helper()
	a, r := f.retrieve(member("AssignmentRules", "Lead"))
	if len(r.Messages) != 0 {
		f.t.Fatalf("retrieve messages %+v", r.Messages)
	}
	b, ok := a.Files[leadRulesFile]
	if !ok {
		f.t.Fatalf("no %s in %v", leadRulesFile, r.FileProperties)
	}
	return string(b)
}

func TestRetrieveAssignmentRulesBytes(t *testing.T) {
	f := setup(t)
	_, owner := f.leadUser("Standard User")
	file := rulesFile(ruleXML("R1", true, userTo(owner)), ruleXML("R2", false, userTo(owner)))
	if r := f.deployRules("Lead", file, rollbackOnError); !r.Success || f.ruleStates() != "R1:true:true R2:false:false" {
		t.Fatalf("deploy: %+v, rules %q", r.Details, f.ruleStates())
	}
	if got := f.retrieveLeadRules(); got != file {
		t.Fatalf("states agree, bytes differ:\n%s\nwant\n%s", got, file)
	}
	// Setup turns R1 off: only R1's <active> text changes.
	if err := metadata.OwnerTx(f.ctx, f.Pool, f.tenant, func(tx pgx.Tx) error {
		return assignment.SetActive(f.ctx, tx, f.ruleID("R1"), false)
	}); err != nil {
		t.Fatal(err)
	}
	const on, off = "<fullName>R1</fullName>\n        <active>true</active>", "<fullName>R1</fullName>\n        <active>false</active>"
	want := strings.Replace(file, on, off, 1)
	if want == file {
		t.Fatal("the test file has no active R1 element")
	}
	if got := f.retrieveLeadRules(); got != want {
		t.Fatalf("after deactivation:\n%s\nwant\n%s", got, want)
	}
	// A refused activation retrieves as inactive.
	queued := rulesFile(ruleXML("R1", true, userTo(owner), queueEntry))
	if r := f.deployRules("Lead", queued, rollbackOnError); !r.Success || f.ruleStates() != "R1:false:true" {
		t.Fatalf("queue deploy: %+v, rules %q", r.Details, f.ruleStates())
	}
	if got := f.retrieveLeadRules(); got != strings.Replace(queued, on, off, 1) {
		t.Fatalf("after a refused activation:\n%s", got)
	}
	if f.storedRules("Lead") != queued {
		t.Fatal("the stored bytes changed")
	}
}

func TestDescribeListsAssignmentRules(t *testing.T) {
	f := setup(t)
	d, err := DescribeMetadata(f.ctx, f.Pool, f.tenant)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, o := range d.MetadataObjects {
		if o.XMLNameValue == "AssignmentRules" {
			found = o.DirectoryName == "assignmentRules" && o.Suffix == "assignmentRules" && len(o.ChildXMLNames) == 0
		}
	}
	if !found {
		t.Fatalf("describe: %+v", d.MetadataObjects)
	}
	_, owner := f.leadUser("Standard User")
	if r := f.deployRules("Lead", rulesFile(ruleXML("R1", false, userTo(owner))), rollbackOnError); !r.Success {
		t.Fatal(r.Details)
	}
	props, err := ListMetadata(f.ctx, f.Pool, f.tenant, []mdapi.ListQuery{{Type: "AssignmentRules"}})
	if err != nil || len(props) != 1 || props[0].FullName != "Lead" || props[0].FileName != leadRulesFile {
		t.Fatal(props, err)
	}
}
