package run

import (
	"testing"

	"salescompel/internal/flow"
	"salescompel/internal/soql"
)

func (f *recordFixture) compile(body string) *flow.Graph {
	f.t.Helper()
	g, report := flow.Compile(&f.catalog, []byte("<Flow><processType>AutoLaunchedFlow</processType>"+body+"</Flow>"))
	if !report.Supported {
		f.t.Fatal(report)
	}
	return g
}

// A record read with automatic output, changed and saved by reference, as Flow Builder's common pattern.
func TestUpdateQueriedRecordByReference(t *testing.T) {
	f := recordProbe(t)
	id, e := f.tx.Create(t.Context(), "Account", map[string]any{"Name": "P67 Anchor"})
	check(t, e)
	f.g = f.compile(`<start><connector><targetReference>Find</targetReference></connector></start>
<recordLookups><name>Find</name><object>Account</object><getFirstRecordOnly>true</getFirstRecordOnly><storeOutputAutomatically>true</storeOutputAutomatically>
<filterLogic>and</filterLogic><filters><field>Name</field><operator>EqualTo</operator><value><stringValue>P67 Anchor</stringValue></value></filters>
<connector><targetReference>Change</targetReference></connector></recordLookups>
<assignments><name>Change</name><assignmentItems><assignToReference>Find.Description</assignToReference><operator>Assign</operator><value><stringValue>touched</stringValue></value></assignmentItems>
<assignmentItems><assignToReference>outName</assignToReference><operator>Assign</operator><value><elementReference>Find.Name</elementReference></value></assignmentItems>
<connector><targetReference>Save</targetReference></connector></assignments>
<recordUpdates><name>Save</name><inputReference>Find</inputReference></recordUpdates>
<variables><name>outName</name><dataType>String</dataType><isOutput>true</isOutput></variables>`)
	r := f.run(nil)[0]
	if !r.OK || r.Outputs["outName"] != "P67 Anchor" {
		t.Fatal(r)
	}
	res, e := f.tx.Query(t.Context(), "SELECT Description FROM Account WHERE Id = '"+id+"'", soql.Options{})
	check(t, e)
	if len(res.Records) != 1 || res.Records[0]["Description"] != "touched" {
		t.Fatal(res.Records)
	}
}

// fewestSteps is the smallest step budget under which ok holds for the call's results.
func (f *recordFixture) fewestSteps(ok func([]Result) bool, ins ...input) int64 {
	f.t.Helper()
	old := maxSteps
	defer func() { maxSteps = old }()
	for maxSteps = 1; maxSteps < 100; maxSteps++ {
		if ok(f.run(ins...)) {
			return maxSteps
		}
	}
	f.t.Fatal("no budget under 100 steps")
	return 0
}

// A replay after an unhandled failure starts over with the whole step budget.
func TestReplayGetsWholeStepBudget(t *testing.T) {
	f := recordProbe(t)
	good, bad := request("createfail", "name", "P67 CF1"), request("createfail", "name", "P67 CF2", "failMe", true)
	g := f.fewestSteps(func(rs []Result) bool { return rs[0].OK }, good)
	b := f.fewestSteps(func(rs []Result) bool { return rs[0].Errors[0].StatusCode == "REQUIRED_FIELD_MISSING" }, bad)
	old := maxSteps
	maxSteps = g + b
	defer func() { maxSteps = old }()
	rs := f.run(good, bad)
	if !rs[0].OK || rs[1].Errors[0].StatusCode != "REQUIRED_FIELD_MISSING" {
		t.Fatal(g, b, rs)
	}
}

// Create Records from a collection gives each created record its new Id.
func TestCreateCollectionSetsIds(t *testing.T) {
	f := recordProbe(t)
	f.g = f.compile(`<start><connector><targetReference>Build</targetReference></connector></start>
<assignments><name>Build</name><assignmentItems><assignToReference>one.Name</assignToReference><operator>Assign</operator><value><stringValue>P67 C1</stringValue></value></assignmentItems>
<assignmentItems><assignToReference>many</assignToReference><operator>Add</operator><value><elementReference>one</elementReference></value></assignmentItems>
<assignmentItems><assignToReference>one.Name</assignToReference><operator>Assign</operator><value><stringValue>P67 C2</stringValue></value></assignmentItems>
<assignmentItems><assignToReference>many</assignToReference><operator>Add</operator><value><elementReference>one</elementReference></value></assignmentItems>
<connector><targetReference>Save</targetReference></connector></assignments>
<recordCreates><name>Save</name><inputReference>many</inputReference></recordCreates>
<variables><name>one</name><dataType>SObject</dataType><objectType>Account</objectType></variables>
<variables><name>many</name><dataType>SObject</dataType><objectType>Account</objectType><isCollection>true</isCollection><isOutput>true</isOutput></variables>`)
	r := f.run(nil)[0]
	rows, _ := r.Outputs["many"].([]any)
	if !r.OK || len(rows) != 2 {
		t.Fatal(r)
	}
	for _, row := range rows {
		if id, _ := row.(map[string]any)["Id"].(string); len(id) != 18 {
			t.Fatal(r)
		}
	}
	f.names(map[string]int{"P67 C1": 1, "P67 C2": 1})
}

// A lookup with no listed fields also queries the fields read through a loop item or a copied record variable.
func TestLookupFieldsReadThroughLoopAndCopy(t *testing.T) {
	f := recordProbe(t)
	_, e := f.tx.Create(t.Context(), "Account", map[string]any{"Name": "P67 Anchor", "Description": "d1", "Phone": "555"})
	check(t, e)
	f.g = f.compile(`<start><connector><targetReference>Find</targetReference></connector></start>
<recordLookups><name>Find</name><object>Account</object><storeOutputAutomatically>true</storeOutputAutomatically>
<filterLogic>and</filterLogic><filters><field>Name</field><operator>EqualTo</operator><value><stringValue>P67 Anchor</stringValue></value></filters>
<connector><targetReference>Each</targetReference></connector></recordLookups>
<loops><name>Each</name><collectionReference>Find</collectionReference><iterationOrder>Asc</iterationOrder>
<nextValueConnector><targetReference>Read</targetReference></nextValueConnector></loops>
<assignments><name>Read</name><assignmentItems><assignToReference>outDesc</assignToReference><operator>Assign</operator><value><elementReference>Each.Description</elementReference></value></assignmentItems>
<assignmentItems><assignToReference>copy</assignToReference><operator>Assign</operator><value><elementReference>Each</elementReference></value></assignmentItems>
<assignmentItems><assignToReference>outPhone</assignToReference><operator>Assign</operator><value><elementReference>copy.Phone</elementReference></value></assignmentItems>
<connector><targetReference>Each</targetReference></connector></assignments>
<variables><name>copy</name><dataType>SObject</dataType><objectType>Account</objectType></variables>
<variables><name>outDesc</name><dataType>String</dataType><isOutput>true</isOutput></variables>
<variables><name>outPhone</name><dataType>String</dataType><isOutput>true</isOutput></variables>`)
	r := f.run(nil)[0]
	if !r.OK || r.Outputs["outDesc"] != "d1" || r.Outputs["outPhone"] != "555" {
		t.Fatal(r)
	}
}
