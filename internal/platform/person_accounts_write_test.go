package platform

import (
	"fmt"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/bulk"
	"salescompel/internal/metadata"
	"salescompel/internal/workflow"
)

func TestPersonAccountReferences(t *testing.T) {
	f, rt := personPlatform(t)
	id := personSeed(t, f, rt)
	cid := personRow(t, f, "SELECT PersonContactId FROM Account WHERE Id='"+id+"'")["PersonContactId"].(string)
	campaign := f.created("Campaign", `{"Name":"Launch"}`)
	opp := f.created("Opportunity", f.oppBody("Launch"))
	for _, ref := range []struct{ object, field, body string }{
		{"CampaignMember", "ContactId", `{"CampaignId":"` + campaign + `","ContactId":"` + cid + `"}`},
		{"OpportunityContactRole", "ContactId", `{"OpportunityId":"` + opp + `","ContactId":"` + cid + `"}`},
		{"Task", "WhoId", `{"Subject":"Call","WhoId":"` + cid + `"}`},
	} {
		key := f.created(ref.object, ref.body)
		row := personRow(t, f, "SELECT "+ref.field+" FROM "+ref.object+" WHERE Id='"+key+"'")
		if row[ref.field] != cid {
			t.Error(ref.object, row)
		}
	}
}

func personAutomation(t *testing.T, f writeFixture, path string) {
	t.Helper()
	switch path {
	case "Flow":
		const nodes = `<recordUpdates><name>Step</name><object>Account</object>
 <filters><field>Id</field><operator>EqualTo</operator><value><elementReference>$Record.Id</elementReference></value></filters>
 <inputAssignments><field>PersonTitle</field><value><stringValue>followed up</stringValue></value></inputAssignments></recordUpdates>`
		installAfterSaveFlow(t, f.readFixture, "Account", nodes)
	case "Workflow":
		set, err := workflow.Parse("Account", []byte(`<Workflow>
 <fieldUpdates><fullName>Mark</fullName><field>PersonTitle</field><operation>Literal</operation><literalValue>followed up</literalValue></fieldUpdates>
 <rules><fullName>Review</fullName><active>true</active><formula>TRUE</formula><triggerType>onAllChanges</triggerType>
 <actions><type>FieldUpdate</type><name>Mark</name></actions></rules></Workflow>`))
		if err != nil {
			t.Fatal(err)
		}
		if err = metadata.OwnerTx(t.Context(), f.s.pool, f.tenant, func(tx pgx.Tx) error {
			ctx := t.Context()
			if err := workflow.Merge(ctx, tx, set, f.user); err != nil {
				return err
			}
			stored, err := workflow.Load(ctx, tx, "Account")
			if err != nil {
				return err
			}
			for _, rule := range stored.Rules {
				if rule.Name == "Review" {
					return workflow.SetActive(ctx, tx, rule.ID, true)
				}
			}
			return fmt.Errorf("missing Review workflow rule")
		}); err != nil {
			t.Fatal(err)
		}
	}
}

func TestPersonAccountEveryWritePath(t *testing.T) {
	for _, path := range []string{"REST", "Composite", "CollectionsAll", "CollectionsPartial", "Tree", "BulkInsert", "BulkUpsert", "Flow", "Workflow"} {
		t.Run(path, func(t *testing.T) {
			f, rt := personPlatform(t)
			personAutomation(t, f, path)
			var id, cid string
			for _, input := range []struct{ email, mobile string }{{"first@example.org", "4155550101"}, {"next@example.org", "4155550102"}} {
				email, mobile := input.email, input.mobile
				got := personWrite(t, f, path, rt, id, email, mobile)
				if id != "" && got != id {
					t.Fatalf("updated %s instead of %s", got, id)
				}
				id = got
				a := personRow(t, f, "SELECT PersonContactId,PersonEmail,PersonMobilePhone,PersonTitle,LastName FROM Account WHERE Id='"+id+"'")
				c := personRow(t, f, "SELECT Id,Email,MobilePhone,Title,LastName FROM Contact WHERE AccountId='"+id+"'")
				if a["PersonMobilePhone"] != mobile || c["MobilePhone"] != mobile {
					t.Fatal(a, c)
				}
				if a["PersonEmail"] != email || c["Email"] != email || a["PersonContactId"] != c["Id"] || cid != "" && cid != c["Id"] || a["LastName"] != "Person" || c["LastName"] != a["LastName"] || a["PersonTitle"] != c["Title"] {
					t.Fatal(a, c)
				}
				if (path == "Workflow" || path == "Flow") && c["Title"] != "followed up" {
					t.Fatal(c)
				}
				cid = c["Id"].(string)
			}
		})
	}
}

func personWrite(t *testing.T, f writeFixture, path, rt, id, email, mobile string) string {
	t.Helper()
	method, url, expected := "POST", "sobjects/Account", 201
	fields := `"PersonEmail":"` + email + `","PersonMobilePhone":"` + mobile + `"`
	if id == "" {
		fields += `,"RecordTypeId":"` + rt + `","LastName":"Person"`
	} else {
		method, url, expected = "PATCH", url+"/"+id, 204
		fields += `,"PersonTitle":"pending"`
	}
	request := func(method, path, body string, status int) any {
		t.Helper()
		code, v := f.do(method, path, body, false)
		if code != status {
			t.Fatal(code, v)
		}
		return v
	}
	switch path {
	case "Composite":
		body := fmt.Sprintf(`{"compositeRequest":[{"method":"%s","url":"%s%s","referenceId":"a","body":{%s}}]}`, method, apiBase, url, fields)
		v := request("POST", "composite", body, 200).(map[string]any)["compositeResponse"].([]any)[0].(map[string]any)
		if v["httpStatusCode"] != float64(expected) {
			t.Fatal(v)
		}
		if id == "" {
			return v["body"].(map[string]any)["id"].(string)
		}
		return id
	case "CollectionsAll", "CollectionsPartial":
		if id != "" {
			fields += `,"Id":"` + id + `"`
		}
		body := fmt.Sprintf(`{"allOrNone":%t,"records":[{"attributes":{"type":"Account"},%s}]}`, path == "CollectionsAll", fields)
		v := request(method, "composite/sobjects", body, 200).([]any)[0].(map[string]any)
		if v["success"] != true {
			t.Fatal(v)
		}
		return v["id"].(string)
	case "Tree":
		// Tree only inserts. Update the returned root through REST.
		if id == "" {
			body := `{"records":[{"attributes":{"type":"Account","referenceId":"a"},` + fields + `}]}`
			v := request(method, "composite/tree/Account", body, 201).(map[string]any)
			if v["hasErrors"] != false {
				t.Fatal(v)
			}
			return v["results"].([]any)[0].(map[string]any)["id"].(string)
		}
		request(method, url, "{"+fields+"}", expected)
		return id
	case "BulkInsert", "BulkUpsert":
		p := bulkAs(t, f, f.user)
		spec := bulk.JobSpec{Object: "Account", Operation: "insert"}
		header, row := "RecordTypeId,LastName,PersonEmail", rt+",Person,"+email
		if id != "" {
			spec.Operation = "update"
			header, row = "Id,PersonEmail", id+","+email
		}
		if path == "BulkUpsert" {
			// newWriteFixture provisions the custom Account external ID.
			spec.Operation, spec.ExternalIDField = "upsert", "Compat_Key__c"
			header, row = "Compat_Key__c,RecordTypeId,LastName,PersonEmail", "person,"+rt+",Person,"+email
		}
		header += ",PersonMobilePhone"
		row += "," + mobile
		j := bulkRun(t, f, p, spec, header+"\n"+row+"\n")
		if j.State != bulk.StateJobComplete || j.RecordsFailed != 0 || j.RecordsProcessed != 1 {
			t.Fatal(j, bulkFile(t, f, p, j.ID, bulk.ResultFailed))
		}
		return successIDs(bulkFile(t, f, p, j.ID, bulk.ResultSuccessful))[0]
	}
	v := request(method, url, "{"+fields+"}", expected)
	if id == "" {
		return v.(map[string]any)["id"].(string)
	}
	return id
}
