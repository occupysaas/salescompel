package flow

import (
	"strings"
	"testing"

	"salescompel/internal/flow/value"
	"salescompel/internal/metadata"
)

func TestCompileProcessNullChoice(t *testing.T) {
	snap := waitCatalog(t)
	decision := func(operator, right string) string {
		return "<decisions><name>First</name><rules><name>Match</name><conditions><leftValueReference>row.Due</leftValueReference><operator>" + operator + "</operator>" + right + "</conditions></rules></decisions>"
	}
	record := func(kind, val string) string {
		return "<" + kind + "><name>First</name><object>Account</object><inputAssignments><field>Due</field>" + val + "</inputAssignments></" + kind + ">"
	}
	wrap := func(kind, body string) string {
		switch kind {
		case "Workflow":
			return pbFile("onCreateOnly", "row", "old", pbStart, body, false)
		case "AutoLaunchedFlow":
			return "<Flow><processType>AutoLaunchedFlow</processType><start/>" + pbVar("row", "SObject", pbRecord) + body + "</Flow>"
		default:
			return "<Flow><processType>InvocableProcess</processType>" + pbStart + pbVar("row", "SObject", pbRecord) + body + "</Flow>"
		}
	}
	for _, kind := range []string{"Workflow", "InvocableProcess", "AutoLaunchedFlow"} {
		for _, tc := range []struct{ name, body, missing string }{
			{"EqualTo", decision("EqualTo", ""), "rightValue"},
			{"NotEqualTo", decision("NotEqualTo", ""), "rightValue"},
			{"create", record("recordCreates", ""), "value"},
			{"update", record("recordUpdates", ""), "value"},
		} {
			t.Run(kind+"/"+tc.name, func(t *testing.T) {
				for _, catalog := range []*metadata.Snapshot{nil, snap} {
					g, r := Compile(catalog, []byte(wrap(kind, tc.body)))
					if kind == "AutoLaunchedFlow" {
						wantRecordReason(t, r, CodeUnsupportedOption, "missing "+tc.missing)
						continue
					}
					if !r.Supported {
						t.Fatal(r)
					}
					n := g.Nodes["First"]
					var literal *value.Value
					if n.Record != nil {
						literal = n.Record.Assignments[0].Value.Literal
					} else {
						literal = n.Rules[0].Conditions[0].Right.Literal
					}
					if literal == nil || !literal.IsNull() || catalog != nil && literal.Type().Kind != value.KDate {
						t.Fatalf("expected null (Date with catalog), got %+v", literal)
					}
				}
			})
		}
	}
	for _, tc := range []struct{ name, body, reason string }{
		{"empty condition", decision("EqualTo", "<rightValue/>"), "one operand"},
		{"empty create", record("recordCreates", "<value/>"), "one operand"},
		{"empty update", record("recordUpdates", "<value/>"), "one operand"},
		{"ordering", decision("LessThan", ""), "missing rightValue"},
		{"IsNull", decision("IsNull", ""), "missing rightValue"},
		{"assignment item", "<assignments><name>First</name><assignmentItems><assignToReference>row.Name</assignToReference><operator>Assign</operator></assignmentItems></assignments>", "missing value"},
		{"filter", "<recordUpdates><name>First</name><object>Account</object><filters><field>Due</field><operator>EqualTo</operator></filters></recordUpdates>", "missing value"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, r := Compile(snap, []byte(wrap("Workflow", tc.body)))
			wantRecordReason(t, r, CodeUnsupportedOption, tc.reason)
		})
	}
	t.Run("wait event condition", func(t *testing.T) {
		event := strings.Replace(waitEvent("One", "Later", "Due", "1", "Days"), "<rightValue><booleanValue>false</booleanValue></rightValue>", "", 1)
		requireWaitRefused(t, snap, waitFile("onCreateOnly", "Later", event, waitFlag("One")), "condition")
	})
}
