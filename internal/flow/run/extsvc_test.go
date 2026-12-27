package run

import (
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"salescompel/internal/extsvc"
	"salescompel/internal/flow"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"salescompel/internal/records"
)

// TestExternalServiceActionOutsideDriver checks that an External Service
// action faults instead of reaching the email action, with and without a
// fault connector.
func TestExternalServiceActionOutsideDriver(t *testing.T) {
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
	str := extsvc.DataType{Kind: extsvc.KindString}
	model := &extsvc.Model{Operations: []extsvc.Operation{{Name: "getPet", Method: "GET", Path: "/pets", Active: true,
		Outputs: []extsvc.Output{{Name: "default", Type: str}}}}}
	snap := metadata.Snapshot{ExternalServices: map[string]metadata.ExternalService{
		extsvc.FoldName("Pets"): {ID: "es1", Name: "Pets", Status: extsvc.StatusComplete, Revision: 1, Model: model}}}
	bound := records.Bind(tx, policy.ExecutionContext{}, snap)
	run := func(t *testing.T, fault string) Result {
		t.Helper()
		src := "<Flow><processType>AutoLaunchedFlow</processType><start>" + apexNext("connector", "Call") + "</start>" +
			apexOutput("outFault", "String") +
			"<actionCalls><name>Call</name><actionName>Pets.getPet</actionName><actionType>externalService</actionType>" +
			apexNext("faultConnector", fault) + "</actionCalls>" +
			apexAssign("Caught", "", apexItem("outFault", "Assign", apexRef("$Flow.FaultMessage"))) + "</Flow>"
		g, report := flow.Compile(&snap, []byte(src))
		if !report.Supported {
			t.Fatal(report)
		}
		rs, err := Run(t.Context(), bound, g, Origin{}, []input{{}}, time.Now())
		if err != nil || len(rs) != 1 {
			t.Fatal(rs, err)
		}
		return rs[0]
	}
	t.Run("no fault connector", func(t *testing.T) {
		r := run(t, "")
		if r.OK || len(r.Errors) == 0 || r.Errors[0].StatusCode != "CALLOUT_NOT_AVAILABLE_HERE" {
			t.Fatalf("%+v", r)
		}
	})
	t.Run("fault connector", func(t *testing.T) {
		r := run(t, "Caught")
		if !r.OK || r.Outputs["outFault"] != "An External Service action can't run here." {
			t.Fatalf("%+v", r)
		}
	})
}
