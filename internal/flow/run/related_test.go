package run

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/flow"
	"salescompel/internal/metadata"
	"salescompel/internal/soql"
)

func relatedText(name, expr string) string {
	return "<formulas><name>" + name + "</name><dataType>String</dataType><expression>" + expr + "</expression></formulas>"
}

func relatedAccount(t *testing.T, f *recordFixture, values map[string]any) string {
	t.Helper()
	id, err := f.tx.Create(t.Context(), "Account", values)
	check(t, err)
	return id
}

// parentUpdate writes the account that the process reads, as P74 R1 does.
func parentUpdate(name, value, next string) string {
	return "<recordUpdates><name>" + name + "</name><object>Account</object><filters><field>Id</field><operator>EqualTo</operator><value><elementReference>current.AccountId</elementReference></value></filters>" +
		"<inputAssignments><field>Description</field><value><stringValue>" + value + "</stringValue></value></inputAssignments>" + processConnector(next) + "</recordUpdates>"
}

// R1
func TestRelatedFieldReads(t *testing.T) {
	f := afterProbe(t)
	account := relatedAccount(t, f, map[string]any{"Name": "parent", "Description": "before"})
	body := processDecision(processCondition("current.Account.Description", "EqualTo", "<stringValue>before</stringValue>"), "Change") +
		parentUpdate("Change", "after {!current.Account.Description}", "Value") + processSubject("Value", "current.Account.Description") +
		relatedText("F", "&quot;formula &quot; &amp; {!current.Account.Description}") +
		strings.Replace(createTask("ByFormula", "F", "Merge"), "<stringValue>F</stringValue>", "<elementReference>F</elementReference>", 1) +
		createTask("Merge", "merge {!current.Account.Description} by {!current.Account.Owner.Alias}", "")
	body = strings.Replace(body, "<recordCreates><name>Value</name>", "<recordCreates><name>Value</name>"+processConnector("ByFormula"), 1)
	activateBefore(t, f, "Related", processXML("Contact", "onAllChanges", body, false))
	_, err := f.tx.Create(t.Context(), "Contact", map[string]any{"LastName": "child", "AccountId": account})
	check(t, err)
	wantTasks(t, f, "after before", "formula after before", "merge after before by std")
}

// A formula field has no stored value, so reading the stored row would give null.
func TestRelatedFieldOfFormulaField(t *testing.T) {
	f := afterProbe(t)
	_, err := metadata.CreateStoredFieldTx(t.Context(), f.db, f.p.Tenant, "Account", []byte(`{"name":"Loud__c","label":"Loud","type":"Formula","returnType":"Text","formula":"UPPER(Name)"}`))
	check(t, err)
	reloadBefore(t, f)
	account := relatedAccount(t, f, map[string]any{"Name": "parent"})
	activateBefore(t, f, "Related", processXML("Contact", "onAllChanges", processSubject("Step", "current.Account.Loud__c"), false))
	_, err = f.tx.Create(t.Context(), "Contact", map[string]any{"LastName": "child", "AccountId": account})
	check(t, err)
	wantTasks(t, f, "PARENT")
}

// R2
func TestRelatedFieldBlank(t *testing.T) {
	f := afterProbe(t)
	conditions := processCondition("current.Account.Description", "IsNull", "<booleanValue>true</booleanValue>") +
		processCondition("current.Account.Description", "NotEqualTo", "<stringValue>x</stringValue>") +
		processCondition("current.Account.Owner.Alias", "IsNull", "<booleanValue>true</booleanValue>") +
		processCondition("Blank", "EqualTo", "<booleanValue>true</booleanValue>")
	body := "<formulas><name>Blank</name><dataType>Boolean</dataType><expression>ISBLANK({!current.Account.Description})</expression></formulas>" +
		processDecision(conditions, "Clear") + processUpdate("Clear", "Description", "<elementReference>current.Account.Description</elementReference>", "Log") + createTask("Log", "blank", "")
	activateBefore(t, f, "Related", processXML("Contact", "onAllChanges", body, false))
	_, err := f.tx.Create(t.Context(), "Contact", map[string]any{"LastName": "orphan", "Description": "to clear"})
	check(t, err)
	wantTasks(t, f, "blank")
	res, err := f.tx.Query(t.Context(), "SELECT Description FROM Contact", soql.Options{})
	check(t, err)
	if got := res.Records[0]["Description"]; got != nil {
		t.Fatal(got)
	}
}

// R3
func TestRelatedFieldOfPrior(t *testing.T) {
	f := afterProbe(t)
	first := relatedAccount(t, f, map[string]any{"Name": "first"})
	second := relatedAccount(t, f, map[string]any{"Name": "second"})
	subject := relatedText("F", "{!prior.Account.Name} &amp; &quot; to &quot; &amp; {!current.Account.Name}")
	activateBefore(t, f, "Related", processXML("Contact", "onAllChanges", subject+processSubject("Step", "F"), false))
	id, err := f.tx.Create(t.Context(), "Contact", map[string]any{"LastName": "mover", "AccountId": first})
	check(t, err)
	check(t, f.tx.Update(t.Context(), "Contact", id, map[string]any{"AccountId": second}))
	wantTasks(t, f, " to first", "first to second")
}

func TestRelatedFieldInScheduledPath(t *testing.T) {
	f := waitProbe(t)
	xml := strings.Replace(waitProcess("onAllChanges", false, "", waitEvent("One", "Due__c", 0, "Days")), "<stringValue>later</stringValue>", "<elementReference>current.Parent.Name</elementReference>", 1)
	activateBefore(t, f.recordFixture, "Queue", xml)
	first, second := f.create(map[string]any{"Name": "first"}), f.create(map[string]any{"Name": "second"})
	id := f.create(map[string]any{"Name": "go", "Due__c": "2030-02-01", "ParentId": first})
	f.update(id, map[string]any{"ParentId": second})
	f.update(second, map[string]any{"Name": "second, renamed"})

	g, report := flow.Compile(&f.catalog, []byte(xml))
	if !report.Supported {
		t.Fatal(report)
	}
	event, ok := g.WaitEvent("W.One")
	if !ok {
		t.Fatal("no event")
	}
	_, a := f.tx.Automation(f.ctx)
	rec, err := a.StoredRecord(f.ctx, "Account", id)
	check(t, err)
	results, err := RunScheduled(t.Context(), f.tx, event.Graph, Origin{}, []map[string]any{rec}, waitNow)
	check(t, err)
	if !results[0].OK {
		t.Fatal(results[0])
	}
	wantTasks(t, f.recordFixture, "second, renamed")
}

// relatedReads counts the reads of one record by its Id.
type relatedReads struct {
	pgx.Tx
	id    string
	count *int
}

func (c relatedReads) Begin(ctx context.Context) (pgx.Tx, error) {
	tx, err := c.Tx.Begin(ctx)
	return relatedReads{tx, c.id, c.count}, err
}

func (c relatedReads) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	if strings.HasPrefix(strings.TrimSpace(sql), "SELECT") && strings.Contains(sql, "accounts") && strings.Contains(fmt.Sprint(args...), c.id) {
		*c.count++
	}
	return c.Tx.Query(ctx, sql, args...)
}

func TestRelatedFieldBatch(t *testing.T) {
	if !flow.SupportsType("InvocableProcess", "") {
		flow.RegisterType("InvocableProcess", "")
		t.Cleanup(func() { flow.UnregisterType("InvocableProcess", "") })
	}
	f := afterProbe(t)
	parent := relatedAccount(t, f, map[string]any{"Name": "parent", "Description": "text"})
	reads := 0
	f.db = relatedReads{f.db, parent, &reads}
	reloadBefore(t, f)

	// One decision with two rules, no record element: the rules share the read.
	rule := func(name, field, val string) string {
		return "<rules><name>" + name + "</name>" + processCondition("SObject.Account."+field, "EqualTo", "<stringValue>"+val+"</stringValue>") + processConnector("Set") + "</rules>"
	}
	file := "<Flow><processType>InvocableProcess</processType><startElementReference>Step</startElementReference>" +
		"<variables><name>SObject</name><dataType>SObject</dataType><objectType>Contact</objectType><isInput>true</isInput></variables>" +
		"<variables><name>out</name><dataType>String</dataType><isOutput>true</isOutput></variables>" +
		"<decisions><name>Step</name>" + rule("No", "Name", "other") + rule("Yes", "Description", "text") + "</decisions>" +
		"<assignments><name>Set</name><assignmentItems><assignToReference>out</assignToReference><operator>Assign</operator><value><elementReference>SObject.Account.Name</elementReference></value></assignmentItems></assignments></Flow>"
	g, report := flow.Compile(&f.catalog, []byte(file))
	if !report.Supported {
		t.Fatal(report)
	}
	raw, err := json.Marshal(map[string]any{"LastName": "child", "AccountId": parent})
	check(t, err)
	inputs := make([]input, 200)
	for j := range inputs {
		inputs[j] = input{"SObject": raw}
	}
	results, err := Run(t.Context(), f.tx, g, Origin{}, inputs, time.Now())
	check(t, err)
	for _, r := range results {
		if !r.OK || r.Outputs["out"] != "parent" {
			t.Fatal(r)
		}
	}
	if reads != 2 {
		t.Fatalf("two elements read the parent %d times", reads)
	}
}
