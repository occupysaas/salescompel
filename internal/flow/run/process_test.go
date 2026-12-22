package run

import (
	"errors"
	"strings"
	"testing"

	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"salescompel/internal/records"
	"salescompel/internal/workflow"
)

func processXML(object, trigger, body string, repeat bool) string {
	meta := func(name, kind, val string) string {
		return "<processMetadataValues><name>" + name + "</name><value><" + kind + ">" + val + "</" + kind + "></value></processMetadataValues>"
	}
	variable := func(name string) string {
		return "<variables><name>" + name + "</name><dataType>SObject</dataType><objectType>" + object + "</objectType><isInput>true</isInput></variables>"
	}
	header := meta("ObjectType", "stringValue", object) + meta("TriggerType", "stringValue", trigger) +
		meta("ObjectVariable", "elementReference", "current") + meta("OldObjectVariable", "elementReference", "prior")
	if repeat {
		header += meta("RecursiveCountVariable", "elementReference", "RepeatCount")
		body += "<variables><name>RepeatCount</name><dataType>Number</dataType></variables>"
	}
	return "<Flow><label>P74 Act</label><processType>Workflow</processType>" + header + variable("current") + variable("prior") +
		"<startElementReference>Step</startElementReference>" + body + "</Flow>"
}

func processConnector(next string) string {
	if next == "" {
		return ""
	}
	return "<connector><targetReference>" + next + "</targetReference></connector>"
}

func processUpdate(name, field, value, next string) string {
	return "<recordUpdates><name>" + name + "</name><inputReference>current</inputReference>" + processConnector(next) +
		"<inputAssignments><field>" + field + "</field><value>" + value + "</value></inputAssignments></recordUpdates>"
}

func processCondition(left, op, value string) string {
	return "<conditions><leftValueReference>" + left + "</leftValueReference><operator>" + op + "</operator><rightValue>" + value + "</rightValue></conditions>"
}

func processDecision(conditions, next string) string {
	return "<decisions><name>Step</name><rules><name>Match</name>" + conditions + processConnector(next) + "</rules></decisions>"
}

func processSubject(name, ref string) string {
	return strings.Replace(createTask(name, "subject", ""), "<stringValue>subject</stringValue>", "<elementReference>"+ref+"</elementReference>", 1)
}

func TestProcessSeesRunStart(t *testing.T) {
	f := afterProbe(t)
	body := processUpdate("Step", "Name", "<stringValue>changed</stringValue>", "Log") + processSubject("Log", "current.Name")
	activateBefore(t, f, "LogStart", processXML("Account", "onAllChanges", body, false))
	_, err := f.tx.Create(t.Context(), "Account", map[string]any{"Name": "original"})
	check(t, err)
	f.names(map[string]int{"changed": 1})
	wantTasks(t, f, "original")
}

func TestProcessCreateOnly(t *testing.T) {
	f := afterProbe(t)
	activateBefore(t, f, "CreateOnly", processXML("Account", "onCreateOnly", processSubject("Step", "current.Name"), false))
	id, err := f.tx.Create(t.Context(), "Account", map[string]any{"Name": "created"})
	check(t, err)
	check(t, f.tx.Update(t.Context(), "Account", id, map[string]any{"Name": "updated"}))
	wantTasks(t, f, "created")
}

func TestProcessBlankCompare(t *testing.T) {
	f := afterProbe(t)
	for _, tc := range []struct{ name, left, op, val string }{
		{"Numeric", "AnnualRevenue", "LessThan", "<numberValue>5</numberValue>"},
		{"Different", "Description", "NotEqualTo", "<stringValue>x</stringValue>"},
		{"Contains", "Description", "Contains", "<stringValue>x</stringValue>"},
		{"Starts", "Description", "StartsWith", "<stringValue>x</stringValue>"},
		{"NoCase", "Name", "EqualTo", "<stringValue>EXAMPLE</stringValue>"},
	} {
		body := processDecision(processCondition("current."+tc.left, tc.op, tc.val), "Log") + createTask("Log", tc.name, "")
		activateBefore(t, f, tc.name, processXML("Account", "onAllChanges", body, false))
	}
	_, err := f.tx.Create(t.Context(), "Account", map[string]any{"Name": "example"})
	check(t, err)
	wantTasks(t, f, "Numeric", "Different", "NoCase")
}

func TestProcessChangeFormulas(t *testing.T) {
	f := afterProbe(t)
	formula := `<formulas><name>Seen</name><dataType>String</dataType><expression>IF(ISNEW(), "created", IF(ISCHANGED({!current.Name}), PRIORVALUE({!current.Name}), "same"))</expression></formulas>`
	activateBefore(t, f, "Changes", processXML("Account", "onAllChanges", formula+processSubject("Step", "Seen"), false))
	id, err := f.tx.Create(t.Context(), "Account", map[string]any{"Name": "first"})
	check(t, err)
	check(t, f.tx.Update(t.Context(), "Account", id, map[string]any{"Name": "second"}))
	check(t, f.tx.Update(t.Context(), "Account", id, map[string]any{"Description": "third save"}))
	wantTasks(t, f, "created", "first", "same")
}

func TestProcessPriorOnCreate(t *testing.T) {
	f := afterProbe(t)
	conditions := processCondition("prior", "IsNull", "<booleanValue>true</booleanValue>") + processCondition("prior.Name", "IsNull", "<booleanValue>true</booleanValue>")
	activateBefore(t, f, "Prior", processXML("Account", "onAllChanges", processDecision(conditions, "Log")+createTask("Log", "null prior", ""), false))
	id, err := f.tx.Create(t.Context(), "Account", map[string]any{"Name": "first"})
	check(t, err)
	check(t, f.tx.Update(t.Context(), "Account", id, map[string]any{"Name": "second"}))
	wantTasks(t, f, "null prior")
}

func TestProcessBlankParentUpdate(t *testing.T) {
	f := afterProbe(t)
	_, err := f.tx.Create(t.Context(), "Account", map[string]any{"Name": "unchanged"})
	check(t, err)
	body := `<recordUpdates><name>Step</name><object>Account</object><filters><field>Id</field><operator>EqualTo</operator><value><elementReference>current.AccountId</elementReference></value></filters>
	<inputAssignments><field>Name</field><value><stringValue>parent</stringValue></value></inputAssignments>` + processConnector("Log") + "</recordUpdates>" + createTask("Log", "continued", "")
	activateBefore(t, f, "BlankParent", processXML("Contact", "onCreateOnly", body, false))
	_, err = f.tx.Create(t.Context(), "Contact", map[string]any{"LastName": "orphan"})
	check(t, err)
	f.names(map[string]int{"unchanged": 1})
	wantTasks(t, f, "continued")
}

func TestProcessError(t *testing.T) {
	f := afterProbe(t)
	body := `<recordCreates><name>Step</name><object>Contact</object><inputAssignments><field>FirstName</field><value><stringValue>missing last</stringValue></value></inputAssignments></recordCreates>`
	activateBefore(t, f, "BadContact", processXML("Account", "onAllChanges", body, false))
	_, err := f.tx.Create(t.Context(), "Account", map[string]any{"Name": "bad"})
	const want = "We can't save this record because the “P74 Act” process failed. Give your Salesforce admin these details. " + missingLastName
	var api *records.APIError
	if !errors.As(err, &api) || api.Status != 400 || api.Code != "CANNOT_EXECUTE_FLOW_TRIGGER" || api.Message != want || api.Fields == nil || len(api.Fields) != 0 {
		t.Fatalf("save error = %#v", err)
	}
}

func TestProcessInvalidActiveVersion(t *testing.T) {
	f := afterProbe(t)
	ctx := t.Context()
	_, err := metadata.CreateFieldTx(ctx, f.db, f.p.Tenant, metadata.FieldInput{Object: "Account", Name: "Temporary__c", Label: "Temporary", Type: "Text", Length: 40})
	check(t, err)
	activateBefore(t, f, "Gone", processXML("Account", "onAllChanges", processSubject("Step", "current.Temporary__c"), false))
	check(t, metadata.DeleteFieldTx(ctx, f.db, f.p.Tenant, "Account", "Temporary__c"))
	reloadBefore(t, f)
	_, err = f.tx.Create(ctx, "Account", map[string]any{"Name": "bad"})
	var api *records.APIError
	if !errors.As(err, &api) || api.Code != "CANNOT_EXECUTE_FLOW_TRIGGER" || !strings.Contains(api.Message, "current.Temporary__c") {
		t.Fatalf("save error = %#v", err)
	}
	_, err = f.tx.Create(ctx, "Contact", map[string]any{"LastName": "unaffected"})
	check(t, err)
}

func TestProcessStageOrder(t *testing.T) {
	f := afterProbe(t)
	ctx := t.Context()
	set := workflow.Set{Object: "Account", Updates: map[string]workflow.FieldUpdate{"Mark": {Name: "Mark", Field: "Description", Operation: "Literal", Literal: "workflow"}},
		Rules: []workflow.Rule{{Name: "OnCreate", Trigger: "onCreateOnly", Formula: "TRUE", Actions: []workflow.ActionRef{{Name: "Mark", Type: "FieldUpdate"}}}}}
	check(t, workflow.Merge(ctx, f.db, set, f.p.User))
	set, err := workflow.Load(ctx, f.db, "Account")
	check(t, err)
	check(t, workflow.SetActive(ctx, f.db, set.Rules[0].ID, true))
	reloadBefore(t, f)
	for _, name := range []string{"Zulu", "alpha"} {
		body := "<textTemplates><name>Seen</name><text>{!current.Description} " + name + "</text></textTemplates>" +
			processUpdate("Step", "Description", "<elementReference>Seen</elementReference>", "Log") + processSubject("Log", "Seen")
		activateBefore(t, f, name, processXML("Account", "onCreateOnly", body, false))
	}
	installAfter(t, f, "After", "Account", "Create", "", "", appendSelf(" after"))
	_, err = f.tx.Create(ctx, "Account", map[string]any{"Name": "test", "Description": "initial"})
	check(t, err)
	wantTasks(t, f, "workflow alpha", "workflow Zulu")
	beforeValue(t, f, "workflow Zulu after")
}

func TestProcessSkips(t *testing.T) {
	f := afterProbe(t)
	rollupPair(t, f, "count", "")
	activateBefore(t, f, "Mark", processXML("Account", "onAllChanges", processSubject("Step", "current.Name"), false))
	id, err := f.tx.Create(t.Context(), "Account", map[string]any{"Name": "master"})
	check(t, err)
	ctx := records.BeginUnit(t.Context())
	_, err = f.tx.Create(ctx, "Detail__c", map[string]any{"Name": "detail", "Master__c": id})
	check(t, err)
	check(t, f.tx.EndUnit(ctx))
	if got := rollupTotal(t, f); got != "1" {
		t.Fatal(got)
	}
	loader := f.p
	loader.Load = true
	ex, err := policy.ForAPI(loader, "65.0")
	check(t, err)
	_, err = records.Bind(f.db, ex, f.catalog).Create(t.Context(), "Account", map[string]any{"Name": "loaded"})
	check(t, err)
	wantTasks(t, f, "master")
}

func TestProcessListingQueries(t *testing.T) {
	f := afterProbe(t)
	id, err := f.tx.Create(t.Context(), "Account", map[string]any{"Name": "original"})
	check(t, err)
	counter := &listingCounter{Tx: f.db}
	f.db = counter
	reloadBefore(t, f)
	// Contact's own after-write hook reads the row, even without a process.
	_, err = f.tx.Create(t.Context(), "Contact", map[string]any{"LastName": "baseline"})
	check(t, err)
	baseline := counter.rowReads
	activateBefore(t, f, "Other", processXML("Contact", "onAllChanges", createTask("Step", "other", ""), false))
	activateBefore(t, f, "Second", processXML("Contact", "onAllChanges", createTask("Step", "second", ""), false))
	counter.listings, counter.rowReads = 0, 0
	ctx := records.BeginUnit(t.Context())
	check(t, f.tx.Update(ctx, "Account", id, map[string]any{"Name": "unrelated update"}))
	_, err = f.tx.Create(ctx, "Account", map[string]any{"Name": "unrelated create"})
	check(t, err)
	if counter.listings != 1 || counter.rowReads != 0 {
		t.Fatalf("unrelated saves: got %d listings and %d stored row reads, want 1 and 0", counter.listings, counter.rowReads)
	}
	_, err = f.tx.Create(ctx, "Contact", map[string]any{"LastName": "two processes"})
	check(t, err)
	if counter.listings != 1 || counter.rowReads != baseline+1 {
		t.Fatalf("two processes: got %d listings and %d stored row reads, want 1 and %d", counter.listings, counter.rowReads, baseline+1)
	}
	check(t, f.tx.EndUnit(ctx))
	wantTasks(t, f, "other", "second")
}
