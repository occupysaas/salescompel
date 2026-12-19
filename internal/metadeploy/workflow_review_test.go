package metadeploy

import (
	"os"
	"strings"
	"testing"
)

func TestWorkflowPostState(t *testing.T) {
	for _, mode := range []string{"repoint", "pre", "deactivate", "still used", "new reference"} {
		t.Run(mode, func(t *testing.T) {
			f := setup(t)
			rule := wfRule("R", wfRef)
			inactive := strings.Replace(rule, "<active>true", "<active>false", 1)
			initial := rule
			if mode == "pre" || mode == "still used" {
				initial = inactive
			}
			if mode == "new reference" {
				initial = ""
			}
			if r := f.workflowDeploy(wfUpdate + initial); !r.Success {
				t.Fatal(r.Details)
			}
			files := map[string]string{"destructiveChangesPost.xml": manifest("WorkflowFieldUpdate", "Opportunity.Next")}
			switch mode {
			case "new reference":
				files[wfPath] = "<Workflow>" + rule + "</Workflow>"
			case "repoint":
				files[wfPath] = "<Workflow>" + strings.Replace(wfUpdate, "Next</", "New</", 1) + strings.Replace(rule, "Next</", "New</", 1) + "</Workflow>"
			case "pre":
				files["destructiveChangesPre.xml"] = manifest("WorkflowRule", "Opportunity.R")
			case "deactivate":
				files[wfPath] = "<Workflow>" + inactive + "</Workflow>"
				files["destructiveChangesPost.xml"] = manifest("WorkflowRule", "Opportunity.R")
			}
			if files[wfPath] != "" {
				files["package.xml"] = manifestOf("Workflow")
			}
			r := f.files(files)
			if mode == "still used" || mode == "new reference" {
				if r.Success || !strings.Contains(r.Details.ComponentFailures[0].Problem, "Opportunity.R") {
					t.Fatal(r.Details)
				}
			} else if !r.Success {
				t.Fatal(r.Details)
			}
		})
	}
}

func (f fixture) seedWorkflowFile(obj, raw string) {
	f.t.Helper()
	_, err := f.Pool.Exec(f.ctx, `insert into sc_setup.metadata_components(tenant_id,type,full_name,path,content,sha256,modified_by) values($1,'Workflow',$2,'workflows/'||$2||'.workflow',$3,'seed','actor')`, f.tenant, obj, []byte(raw))
	if err != nil {
		f.t.Fatal(err)
	}
}

func TestWorkflowRecoverStoredParent(t *testing.T) {
	for _, mode := range []string{"valid", "broken", "missing reference"} {
		t.Run(mode, func(t *testing.T) {
			f := setup(t)
			raw := "<Workflow>" + wfUpdate + wfRule("Earlier", wfRef) + "</Workflow>"
			if mode == "broken" {
				raw = "<Workflow>"
			} else if mode == "missing reference" {
				raw = strings.Replace(raw, "<name>Next", "<name>Absent", 1)
			}
			f.seedWorkflowFile("Opportunity", raw)
			r := f.files(map[string]string{"package.xml": manifest("WorkflowAlert", "Opportunity.A"), wfPath: "<Workflow>" + wfAlert + "</Workflow>"})
			if !r.Success {
				t.Fatal(r.Details)
			}
			got := f.wfContent("Workflow", "Opportunity")
			if mode == "valid" {
				if !strings.Contains(got, "Earlier") || !strings.Contains(got, "<active>false</active>") {
					t.Fatal(got)
				}
			} else if !strings.Contains(strings.Join(problems(messages(r, "Workflow", "Opportunity"), "Warning"), " "), "earlier Workflow file could not be read and is replaced") || strings.Contains(got, "Earlier") {
				t.Fatal(got, r.Details)
			}
		})
	}
}

func TestWorkflowBackfillRetrieveParents(t *testing.T) {
	f := setup(t)
	rule := wfRule("Earlier", wfRef)
	raw := "<Workflow>" + wfAlert + wfUpdate + rule + "</Workflow>"
	f.seedWorkflowFile("opportunity", raw)
	f.seedWorkflowFile("Missing__c", raw)
	b, err := os.ReadFile("../migration/migrations/0037_workflow_rules.sql")
	if err != nil {
		t.Fatal(err)
	}
	_, sql, _ := strings.Cut(string(b), "-- Backfill stored Workflow files.")
	// Replay the migration for this test tenant only.
	tx, err := f.Pool.Begin(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(f.ctx)
	if _, err = tx.Exec(f.ctx, "select set_config('salescompel.tenant_id',$1,true)", f.tenant); err != nil {
		t.Fatal(err)
	}
	sql = strings.Replace(sql, "SELECT id FROM public.tenants LOOP", "SELECT id FROM public.tenants WHERE id=current_setting('salescompel.tenant_id') LOOP", 1)
	if _, err = tx.Exec(f.ctx, sql); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(f.ctx); err != nil {
		t.Fatal(err)
	}
	if got := f.wfContent("Workflow", "Opportunity"); got != workflowRoot+wfAlert+wfUpdate+strings.Replace(rule, "<active>true", "<active>false", 1)+"</Workflow>" {
		t.Errorf("known: %s", got)
	}
	path := "workflows/Missing__c.workflow"
	for i := 0; i < 2; i++ {
		a, r := f.retrieve(member("Workflow", "Missing__c"))
		if string(a.Files[path]) != raw {
			t.Errorf("unknown: %s %v", a.Files[path], r.Messages)
		}
		if i == 0 {
			raw = "<Workflow>" + wfAlert + "</Workflow>"
			if r := f.files(map[string]string{"package.xml": manifestOf("Workflow"), path: raw}); !r.Success {
				t.Fatal(r.Details)
			}
		}
	}
	r := f.files(map[string]string{"package.xml": manifest("WorkflowAlert", "Missing__c.A"), path: raw})
	if r.Success || r.Details.ComponentFailures[0].Problem != "In field: object - no CustomObject named Missing__c found" {
		t.Fatal(r.Details)
	}
}

func TestWorkflowUnknownDeployClearsParsedState(t *testing.T) {
	f := setup(t)
	f.expectWorkflow(wfUpdate+wfRule("Old", wfTimer(1)), 1, "")
	for _, sql := range []string{
		`insert into sc_flow.scheduled_items(tenant_id,id,kind,definition_id,version_id,path_name,record_id,run_as,due_at)
 select tenant_id,'queued','workflow',rule_id,'',id,'record','actor',now() from sc_setup.workflow_time_triggers where tenant_id=$1`,
		`update sc_setup.workflow_actions set sobject_type='Missing__c' where tenant_id=$1`,
		`update sc_setup.workflow_rules set sobject_type='Missing__c', active=false where tenant_id=$1`,
	} {
		if _, err := f.Pool.Exec(f.ctx, sql, f.tenant); err != nil {
			t.Fatal(err)
		}
	}
	path := "workflows/Missing__c.workflow"
	raw := "<Workflow>" + wfAlert + "</Workflow>"
	if r := f.files(map[string]string{"package.xml": manifestOf("Workflow"), path: raw}); !r.Success {
		t.Fatal(r.Details)
	}
	for _, table := range []string{"sc_setup.workflow_rules", "sc_setup.workflow_actions", "sc_flow.scheduled_items"} {
		if f.count("select count(*) from "+table+" where tenant_id=$1") != 0 {
			t.Fatal(table)
		}
	}
	a, r := f.retrieve(member("Workflow", "Missing__c"))
	if string(a.Files[path]) != raw {
		t.Fatal(a.Files[path], r.Messages)
	}
}
