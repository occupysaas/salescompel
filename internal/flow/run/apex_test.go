package run

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"salescompel/internal/extsvc"
	"salescompel/internal/flow"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"salescompel/internal/records"
)

// apexRunSnapshot holds one registration with the classes Acct, Address and
// Contact.
func apexRunSnapshot() metadata.Snapshot {
	str := extsvc.DataType{Kind: extsvc.KindString}
	model := &extsvc.Model{Types: map[string]*extsvc.Type{
		"Acct": {Name: "Acct", Fields: []extsvc.Field{
			{Name: "name", FlowName: "name", Type: str},
			{Name: "count", FlowName: "count", Type: extsvc.DataType{Kind: extsvc.KindNumber}},
			{Name: "address", FlowName: "address", Type: extsvc.DataType{Kind: extsvc.KindObject, Object: "Address"}},
			{Name: "tags", FlowName: "tags", Type: extsvc.DataType{List: true, Elem: &str}},
		}},
		"Address": {Name: "Address", Fields: []extsvc.Field{{Name: "city", FlowName: "city", Type: str}}},
		"Contact": {Name: "Contact", Fields: []extsvc.Field{{Name: "full-name", FlowName: "fullName", Type: str}}},
	}}
	return metadata.Snapshot{ExternalServices: map[string]metadata.ExternalService{"reg": {Name: "Reg", Model: model}}}
}

func apexVariable(name, class string, collection bool) string {
	return fmt.Sprintf("<variables><name>%s</name><dataType>Apex</dataType><apexClass>%s</apexClass><isCollection>%t</isCollection></variables>", name, class, collection)
}
func apexOutput(name, dataType string) string {
	scale := ""
	if dataType == "Number" {
		scale = "<scale>0</scale>"
	}
	return "<variables><name>" + name + "</name><dataType>" + dataType + "</dataType>" + scale + "<isOutput>true</isOutput></variables>"
}
func apexItem(target, op, value string) string {
	return "<assignmentItems><assignToReference>" + target + "</assignToReference><operator>" + op + "</operator><value>" + value + "</value></assignmentItems>"
}
func apexNext(key, target string) string {
	if target == "" {
		return ""
	}
	return "<" + key + "><targetReference>" + target + "</targetReference></" + key + ">"
}
func apexAssign(name, next string, items ...string) string {
	return "<assignments><name>" + name + "</name>" + strings.Join(items, "") + apexNext("connector", next) + "</assignments>"
}
func apexCondition(left, op, right string) string {
	return "<conditions><leftValueReference>" + left + "</leftValueReference><operator>" + op + "</operator><rightValue>" + right + "</rightValue></conditions>"
}
func apexDecision(name, yes, no string, conditions ...string) string {
	return "<decisions><name>" + name + "</name>" + apexNext("defaultConnector", no) + "<rules><name>" + name + "Yes</name><conditionLogic>and</conditionLogic>" +
		strings.Join(conditions, "") + apexNext("connector", yes) + "</rules></decisions>"
}

const (
	apexTrue  = "<booleanValue>true</booleanValue>"
	apexFalse = "<booleanValue>false</booleanValue>"
)

func apexRef(name string) string { return "<elementReference>" + name + "</elementReference>" }
func apexText(s string) string   { return "<stringValue>" + s + "</stringValue>" }

func TestApexVariablesRun(t *testing.T) {
	conn, err := pgx.Connect(t.Context(), os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(t.Context())
	tx, err := conn.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(t.Context())
	snap := apexRunSnapshot()
	bound := records.Bind(tx, policy.ExecutionContext{}, snap)
	check := func(t *testing.T, start, body string, want map[string]string) {
		t.Helper()
		src := "<Flow><processType>AutoLaunchedFlow</processType><start>" + apexNext("connector", start) + "</start>" + body + "</Flow>"
		g, report := flow.Compile(&snap, []byte(src))
		if !report.Supported {
			t.Fatal(report)
		}
		rs, err := Run(t.Context(), bound, g, Origin{}, []input{{}}, time.Now())
		if err != nil || len(rs) != 1 || !rs[0].OK {
			t.Fatal(rs, err)
		}
		for name, w := range want {
			if got := fmt.Sprint(rs[0].Outputs[name]); got != w {
				t.Errorf("%s = %s, want %s", name, got, w)
			}
		}
	}

	t.Run("field paths", func(t *testing.T) {
		body := apexVariable("acct", "Acct", false) + apexVariable("copy", "acct", false) +
			apexOutput("outCity", "String") + apexOutput("outCopy", "String") + apexOutput("outFormula", "String") +
			apexOutput("outTemplate", "String") + apexOutput("outDecision", "String") +
			"<formulas><name>cityFormula</name><dataType>String</dataType><expression>'City: ' &amp; {!acct.address.city}</expression></formulas>" +
			"<textTemplates><name>cityText</name><text>Lives in {!acct.address.city}</text></textTemplates>" +
			// acct and its address are null until the first item sets the city.
			apexAssign("Set", "Check",
				apexItem("acct.address.city", "Assign", apexText("Paris")),
				apexItem("copy", "Assign", apexRef("acct")),
				apexItem("outCity", "Assign", apexRef("acct.address.city")),
				apexItem("outCopy", "Assign", apexRef("copy.Address.City")),
				apexItem("outFormula", "Assign", apexRef("cityFormula")),
				apexItem("outTemplate", "Assign", apexRef("cityText"))) +
			apexDecision("Check", "Yes", "", apexCondition("acct.address.city", "EqualTo", apexText("Paris"))) +
			apexAssign("Yes", "", apexItem("outDecision", "Assign", apexText("yes")))
		check(t, "Set", body, map[string]string{"outCity": "Paris", "outCopy": "Paris", "outFormula": "City: Paris", "outTemplate": "Lives in Paris", "outDecision": "yes"})
	})

	t.Run("collections and loops", func(t *testing.T) {
		body := apexVariable("c", "Contact", false) + apexVariable("contacts", "Contact", true) + apexVariable("other", "Contact", false) +
			apexOutput("count", "Number") + apexOutput("names", "String") +
			apexAssign("Build", "Each",
				apexItem("c.fullName", "Assign", apexText("Ann")),
				apexItem("contacts", "Add", apexRef("c")),
				apexItem("c.fullName", "Assign", apexText("Bob")),
				apexItem("contacts", "Add", apexRef("c")),
				apexItem("count", "AssignCount", apexRef("contacts"))) +
			"<loops><name>Each</name><collectionReference>contacts</collectionReference><assignNextValueToReference>other</assignNextValueToReference>" +
			apexNext("nextValueConnector", "Join") + "</loops>" +
			apexAssign("Join", "Each", apexItem("names", "Add", apexRef("Each.fullName")), apexItem("names", "Add", apexRef("other.fullName")))
		check(t, "Build", body, map[string]string{"count": "2", "names": "AnnAnnBobBob"})
	})

	// A copy of an Apex-defined value doesn't share a collection field with
	// the original: changing a.tags in place leaves b.tags as it was.
	t.Run("copies own their collections", func(t *testing.T) {
		body := apexVariable("a", "Acct", false) + apexVariable("b", "Acct", false) +
			"<variables><name>list</name><dataType>String</dataType><isCollection>true</isCollection></variables>" +
			"<variables><name>tag</name><dataType>String</dataType></variables>" +
			apexOutput("joined", "String") +
			apexAssign("Build", "Each",
				apexItem("a.tags", "Add", apexText("x")),
				apexItem("a.tags", "Add", apexText("y")),
				apexItem("b", "Assign", apexRef("a")),
				apexItem("a.tags", "RemoveAll", apexText("x")),
				apexItem("a.tags", "Add", apexText("z")),
				apexItem("list", "Assign", apexRef("b.tags"))) +
			"<loops><name>Each</name><collectionReference>list</collectionReference><assignNextValueToReference>tag</assignNextValueToReference>" +
			apexNext("nextValueConnector", "Join") + "</loops>" +
			apexAssign("Join", "Each", apexItem("joined", "Add", apexRef("tag")))
		check(t, "Build", body, map[string]string{"joined": "xy"})
	})

	t.Run("nulls", func(t *testing.T) {
		body := apexVariable("acct", "Acct", false) + apexVariable("other", "Acct", false) +
			apexOutput("count", "Number") + apexOutput("fieldNull", "Boolean") + apexOutput("varNull", "Boolean") +
			apexOutput("pathNull", "Boolean") + apexOutput("blank", "Boolean") +
			apexAssign("Set", "D1", apexItem("acct.count", "Assign", "<numberValue>1</numberValue>"), apexItem("count", "Assign", apexRef("acct.count"))) +
			apexDecision("D1", "S1", "D2", apexCondition("acct.name", "IsNull", apexTrue)) +
			apexAssign("S1", "D2", apexItem("fieldNull", "Assign", apexTrue)) +
			apexDecision("D2", "S2", "D3", apexCondition("other", "IsNull", apexTrue), apexCondition("acct", "IsNull", apexFalse)) +
			apexAssign("S2", "D3", apexItem("varNull", "Assign", apexTrue)) +
			// A field read through a null variable is null, not a fault.
			apexDecision("D3", "S3", "D4", apexCondition("other.address.city", "IsNull", apexTrue)) +
			apexAssign("S3", "D4", apexItem("pathNull", "Assign", apexTrue)) +
			apexDecision("D4", "S4", "", apexCondition("acct", "IsBlank", apexFalse), apexCondition("other", "IsBlank", apexTrue)) +
			apexAssign("S4", "", apexItem("blank", "Assign", apexTrue))
		check(t, "Set", body, map[string]string{"count": "1", "fieldNull": "true", "varNull": "true", "pathNull": "true", "blank": "true"})
	})
}
