package run

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/flow"
	"salescompel/internal/flow/value"
	"salescompel/internal/metadata"
	"salescompel/internal/soql"
)

func ownFormula(t *testing.T, f *recordFixture, object, name, typ, source string) {
	t.Helper()
	def := fmt.Sprintf(`{"name":%q,"label":%q,"type":"Formula","returnType":%q,"formula":%q,"scale":2}`, name, name, typ, source)
	_, err := metadata.CreateStoredFieldTx(t.Context(), f.db, f.p.Tenant, object, []byte(def))
	check(t, err)
	reloadBefore(t, f)
}

func loudProbe(t *testing.T) *recordFixture {
	t.Helper()
	f := afterProbe(t)
	ownFormula(t, f, "Account", "Loud__c", "Text", "UPPER(Name)")
	return f
}

func TestOwnFormulaOnSave(t *testing.T) {
	f := loudProbe(t)
	ownFormula(t, f, "Account", "Boss__c", "Text", "Parent.Loud__c")
	activateBefore(t, f, "Own", processXML("Account", "onAllChanges", createTask("Step", "process {!current.Loud__c} of {!current.Boss__c}", ""), false))
	installAfter(t, f, "After", "Account", "Create", "", "", createTask("Step", "flow {!$Record.Loud__c}", ""))
	parent := relatedAccount(t, f, map[string]any{"Name": "top"})
	relatedAccount(t, f, map[string]any{"Name": "child", "ParentId": parent})
	wantTasks(t, f, "process TOP of ", "flow TOP", "process CHILD of TOP", "flow CHILD")
}

// A calculated value has to be the one a query returns, in each type.
func TestOwnFormulaMatchesQuery(t *testing.T) {
	f := afterProbe(t)
	kinds := map[string][2]string{
		"Third__c": {"Number", "NumberOfEmployees / 3"}, "Share__c": {"Percent", "NumberOfEmployees / 30"}, "Cost__c": {"Currency", "AnnualRevenue * 1.005"},
		"Failed__c": {"Number", "1 / (NumberOfEmployees - 7)"}, "Empty__c": {"Text", `IF(NumberOfEmployees > 0, "", "x")`}, "Big__c": {"Checkbox", "NumberOfEmployees > 5"},
		"FailedCheck__c": {"Checkbox", "1 / (NumberOfEmployees - 7) > 1"}, "Day__c": {"Date", "DATE(2030, 1, NumberOfEmployees)"}, "At__c": {"DateTime", `DATETIMEVALUE("2030-01-02 03:04:05")`},
		"Nested__c": {"Number", "Third__c * 2"}, "Mine__c": {"Text", "$User.Alias"},
	}
	for _, name := range slices.Sorted(maps.Keys(kinds)) {
		if name != "Nested__c" {
			ownFormula(t, f, "Account", name, kinds[name][0], kinds[name][1])
		}
	}
	ownFormula(t, f, "Account", "Nested__c", "Number", "Third__c * 2")
	names := slices.Sorted(maps.Keys(kinds))
	for _, n := range []int{7, 8} {
		id := relatedAccount(t, f, map[string]any{"Name": "x", "NumberOfEmployees": json.Number(fmt.Sprint(n)), "AnnualRevenue": json.Number("100.5")})
		res, err := f.tx.Query(t.Context(), "SELECT "+strings.Join(names, ",")+" FROM Account WHERE Id='"+id+"'", soql.Options{})
		check(t, err)
		ctx, a := f.tx.Automation(t.Context())
		rec, err := a.StoredRecord(ctx, "Account", id)
		check(t, err)
		check(t, a.CalculateFormulas(ctx, "Account", names, time.Now(), []map[string]any{rec}))
		for _, name := range names {
			field, err := f.catalog.Field("Account", name)
			check(t, err)
			if field.Formula == nil {
				t.Fatal("not calculated:", name)
			}
			got, err := value.FromField(field, rec[name])
			check(t, err)
			want, err := value.FromField(field, res.Records[0][name])
			check(t, err)
			if !reflect.DeepEqual(got.Param(), want.Param()) {
				t.Errorf("%s with %d = %v, a query gives %v", name, n, got.Param(), want.Param())
			}
		}
	}
}

func TestOwnFormulaPrior(t *testing.T) {
	f := loudProbe(t)
	expr := relatedText("F", `IF(ISNEW(), "new", IF(ISCHANGED({!current.Loud__c}), PRIORVALUE({!current.Loud__c}) &amp; " to " &amp; {!current.Loud__c}, "same"))`)
	activateBefore(t, f, "Formula", processXML("Account", "onAllChanges", expr+processSubject("Step", "F"), false))
	changed := processCondition("current.Loud__c", "IsChanged", "<booleanValue>true</booleanValue>") + processCondition("prior.Loud__c", "EqualTo", "<stringValue>ONE</stringValue>")
	activateBefore(t, f, "Operator", processXML("Account", "onAllChanges", processDecision(changed, "Log")+createTask("Log", "operator", ""), false))
	id := relatedAccount(t, f, map[string]any{"Name": "one"})
	check(t, f.tx.Update(t.Context(), "Account", id, map[string]any{"Name": "two"}))
	check(t, f.tx.Update(t.Context(), "Account", id, map[string]any{"Description": "other"}))
	wantTasks(t, f, "new", "ONE to TWO", "operator", "same")
}

func TestOwnFormulaEntryConditions(t *testing.T) {
	f := loudProbe(t)
	filter := func(op, val string) string {
		return "<filters><field>Loud__c</field><operator>" + op + "</operator><value>" + val + "</value></filters>"
	}
	go_ := filter("EqualTo", "<stringValue>GO</stringValue>")
	installAfter(t, f, "Filter", "Account", "CreateAndUpdate", "", go_, createTask("Step", "filter", ""))
	installAfter(t, f, "Newly", "Account", "CreateAndUpdate", "", go_+"<doesRequireRecordChangedToMeetCriteria>true</doesRequireRecordChangedToMeetCriteria>", createTask("Step", "newly", ""))
	installAfter(t, f, "Changed", "Account", "Update", "", filter("IsChanged", "<booleanValue>true</booleanValue>"), createTask("Step", "changed", ""))
	installAfter(t, f, "Formula", "Account", "CreateAndUpdate", "", `<filterFormula>{!$Record.Loud__c} = "GO"</filterFormula>`, createTask("Step", "formula", ""))
	id := relatedAccount(t, f, map[string]any{"Name": "wait"})
	wantTasks(t, f)
	check(t, f.tx.Update(t.Context(), "Account", id, map[string]any{"Name": "go"}))
	wantTasks(t, f, "filter", "newly", "changed", "formula")
	check(t, f.tx.Update(t.Context(), "Account", id, map[string]any{"Description": "other"}))
	wantTasks(t, f, "filter", "newly", "changed", "formula", "filter", "formula")
}

func TestOwnFormulaInScheduledRuns(t *testing.T) {
	f := loudProbe(t)
	if !flow.SupportsType("AutoLaunchedFlow", "Scheduled") {
		t.Fatal("scheduled flows aren't registered")
	}
	start := "<start><object>Account</object><triggerType>Scheduled</triggerType><schedule><frequency>Daily</frequency><startDate>2030-01-01</startDate><startTime>00:00:00.000Z</startTime></schedule>" +
		"<filters><field>Loud__c</field><operator>EqualTo</operator><value><stringValue>GO</stringValue></value></filters>" + processConnector("Step") + "</start>"
	g, report := flow.Compile(&f.catalog, []byte("<Flow><processType>AutoLaunchedFlow</processType>"+start+createTask("Step", "{!$Record.Loud__c}", "")+"</Flow>"))
	if !report.Supported {
		t.Fatal(report)
	}
	ctx, a := f.tx.Automation(t.Context())
	var recs []map[string]any
	for _, name := range []string{"go", "stay"} {
		id := relatedAccount(t, f, map[string]any{"Name": name})
		// The worker picks the records from a query, then runs on the stored rows.
		res, err := f.tx.Query(ctx, "SELECT Id,Loud__c FROM Account WHERE Id='"+id+"'", soql.Options{})
		check(t, err)
		ok, err := ScheduleMatches(ctx, a, g, res.Records[0], waitNow)
		check(t, err)
		if ok != (name == "go") {
			t.Fatal(name, ok)
		}
		rec, err := a.StoredRecord(ctx, "Account", id)
		check(t, err)
		recs = append(recs, rec)
	}
	results, err := RunScheduled(t.Context(), f.tx, g, Origin{}, recs, waitNow)
	check(t, err)
	if !results[0].OK || !results[1].OK {
		t.Fatal(results)
	}
	wantTasks(t, f, "GO", "STAY")
}

func TestOwnFormulaOfLaunchedAndCopiedRecord(t *testing.T) {
	f := loudProbe(t)
	const row = "<variables><name>SObject</name><dataType>SObject</dataType><objectType>Account</objectType><isInput>true</isInput></variables>"
	// Only the innermost flow names the field.
	activateBefore(t, f, "Inner", invocable(row+processSubject("Step", "SObject.Loud__c")))
	activateBefore(t, f, "Middle", invocable(row+launchStep("Inner", "SObject", "SObject")))
	activateBefore(t, f, "Outer", processXML("Account", "onCreateOnly", launchStep("Middle", "SObject", "current"), false))
	copied := "<variables><name>kept</name><dataType>SObject</dataType><objectType>Account</objectType></variables>" +
		"<assignments><name>Step</name><assignmentItems><assignToReference>kept</assignToReference><operator>Assign</operator><value><elementReference>$Record</elementReference></value></assignmentItems>" + processConnector("Log") + "</assignments>" +
		createTask("Log", "copy {!kept.Loud__c}", "")
	installAfter(t, f, "Copy", "Account", "Create", "", "", copied)
	relatedAccount(t, f, map[string]any{"Name": "child"})
	wantTasks(t, f, "CHILD", "copy CHILD")
}

func TestOwnFormulaDatesWaits(t *testing.T) {
	f := waitProbe(t)
	ownFormula(t, f.recordFixture, "Account", "Next__c", "Date", "Due__c + 1")
	activateBefore(t, f.recordFixture, "Queue", waitProcess("onAllChanges", false, "", waitEvent("One", "Next__c", 0, "Days")))
	id := f.create(map[string]any{"Name": "go", "Due__c": "2030-02-01"})
	f.want(id, map[string]string{"W.One": "2030-02-02 08:00:00"})
	f.update(id, map[string]any{"Due__c": "2030-02-10"})
	f.want(id, map[string]string{"W.One": "2030-02-11 08:00:00"})
	f.sql("UPDATE sc_flow.scheduled_items SET due_at='2030-05-05' WHERE tenant_id=$1")
	f.update(id, map[string]any{"Description": "other"})
	f.want(id, map[string]string{"W.One": "2030-05-05 00:00:00"})
}

type queryCounter struct {
	pgx.Tx
	count *int
}

func (c queryCounter) Begin(ctx context.Context) (pgx.Tx, error) {
	tx, err := c.Tx.Begin(ctx)
	return queryCounter{tx, c.count}, err
}

func (c queryCounter) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	*c.count++
	return c.Tx.Query(ctx, sql, args...)
}

func (c queryCounter) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	*c.count++
	return c.Tx.QueryRow(ctx, sql, args...)
}

func TestOwnFormulaQueryCost(t *testing.T) {
	queries := map[string]int{}
	for _, field := range []string{"Phone", "Name", "Loud__c"} {
		t.Run(field, func(t *testing.T) {
			f := afterProbe(t)
			if field != "Phone" { // that object has no formula field at all
				ownFormula(t, f, "Account", "Loud__c", "Text", "UPPER(Name)")
			}
			count := 0
			f.db = queryCounter{f.db, &count}
			reloadBefore(t, f)
			for _, name := range []string{"First", "Second"} {
				never := "<stringValue>never</stringValue>"
				match := processDecision(processCondition("current."+field, "EqualTo", never)+processCondition("prior."+field, "EqualTo", never), "Log")
				activateBefore(t, f, name, processXML("Account", "onAllChanges", match+createTask("Log", "x", ""), false))
			}
			id := relatedAccount(t, f, map[string]any{"Name": "one"})
			count = 0
			check(t, f.tx.Update(t.Context(), "Account", id, map[string]any{"Name": "two"}))
			queries[field] = count
		})
	}
	// Two processes share one evaluation of the current and the prior values.
	if queries["Name"] != queries["Phone"] || queries["Loud__c"] != queries["Name"]+1 {
		t.Fatal(queries)
	}
}
