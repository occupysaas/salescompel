package metadeploy

import (
	"strings"
	"testing"
)

const wfObject = "Ex__c"

// wfObjectFiles is a package that creates Ex__c with one inactive rule.
func wfObjectFiles(rule string) map[string]string {
	return map[string]string{
		"package.xml":              manifestOf("CustomObject", "Workflow"),
		"objects/Ex__c.object":     "<CustomObject><label>Ex</label><pluralLabel>Exs</pluralLabel><nameField><label>Name</label><type>Text</type></nameField><deploymentStatus>Deployed</deploymentStatus><sharingModel>ReadWrite</sharingModel></CustomObject>",
		"workflows/Ex__c.workflow": "<Workflow>" + wfObjectRule(rule) + "</Workflow>",
	}
}

func wfObjectRule(name string) string {
	return "<tasks><fullName>Call" + name + "</fullName><assignedToType>owner</assignedToType><subject>Call</subject></tasks>" +
		wfRule(name, "<actions><type>Task</type><name>Call"+name+"</name></actions>")
}

func (f fixture) wfMustDeploy(files map[string]string) {
	f.t.Helper()
	if r := f.files(files); !r.Success {
		f.t.Fatal(r.ErrorMessage, r.Details)
	}
}

// wfOnlyNew checks that Ex__c has the rule New and nothing of Old, in the
// tables and in the stored file.
func (f fixture) wfOnlyNew() {
	f.t.Helper()
	var rules, actions string
	if err := f.Pool.QueryRow(f.ctx, "select (select coalesce(string_agg(name,',' order by name),'') from sc_setup.workflow_rules where tenant_id=$1 and sobject_type='Ex__c'),(select coalesce(string_agg(name,',' order by name),'') from sc_setup.workflow_actions where tenant_id=$1 and sobject_type='Ex__c')", f.tenant).Scan(&rules, &actions); err != nil {
		f.t.Fatal(err)
	}
	if got := f.wfContent("Workflow", wfObject); rules != "New" || actions != "CallNew" || strings.Contains(got, "Old") {
		f.t.Fatalf("rules %q, actions %q, file %s", rules, actions, got)
	}
}

// TestWorkflowObjectDeleteForgetsRules: the rules of a deleted object don't
// come back when an object of its name is deployed later.
func TestWorkflowObjectDeleteForgetsRules(t *testing.T) {
	f := setup(t)
	f.wfMustDeploy(wfObjectFiles("Old"))
	// A row in another case of the name, as an old version may have left.
	f.seedWorkflowFile("EX__C", "<Workflow>"+wfObjectRule("Old")+"</Workflow>")
	f.seedWorkflowFile("Account", "<Workflow/>")
	f.wfMustDeploy(map[string]string{"destructiveChanges.xml": manifest("CustomObject", wfObject)})
	if n := f.count("select count(*) from sc_setup.metadata_components where tenant_id=$1 and type='Workflow' and lower(full_name)='ex__c'"); n != 0 {
		t.Fatalf("%d stored files after the delete", n)
	}
	if n := f.count("select count(*) from sc_setup.metadata_components where tenant_id=$1 and type='Workflow' and full_name='Account'"); n != 1 {
		t.Fatal("the delete removed another object's file")
	}
	f.wfMustDeploy(wfObjectFiles("New"))
	f.wfOnlyNew()
}

// TestWorkflowObjectReplacedInOneDeploy deletes and recreates the object in
// one package, once with parsed rules and once with only a stored file.
func TestWorkflowObjectReplacedInOneDeploy(t *testing.T) {
	for _, mode := range []string{"parsed", "stored file"} {
		t.Run(mode, func(t *testing.T) {
			f := setup(t)
			first := wfObjectFiles("Old")
			if mode == "stored file" {
				delete(first, "workflows/Ex__c.workflow")
			}
			f.wfMustDeploy(first)
			if mode == "stored file" {
				f.seedWorkflowFile(wfObject, "<Workflow>"+wfObjectRule("Old")+"</Workflow>")
			}
			files := wfObjectFiles("New")
			files["destructiveChangesPre.xml"] = manifest("CustomObject", wfObject)
			f.wfMustDeploy(files)
			f.wfOnlyNew()
		})
	}
}
