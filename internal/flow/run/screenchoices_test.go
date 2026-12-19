package run

import (
	"errors"
	"slices"
	"testing"

	"salescompel/internal/flow"
	"salescompel/internal/flow/value"
	"salescompel/internal/policy"
	"salescompel/internal/policy/policytest"
	"salescompel/internal/records"
)

func TestScreenChoiceAccess(t *testing.T) {
	f := screenProbe(t)
	screenV2(t, f)
	id, err := f.tx.Create(t.Context(), "Account", map[string]any{"Name": "P72 private"})
	check(t, err)
	f.addUser("005000000000073AAA", policytest.StandardUser(f.catalog.Objects))
	s := screenStart(f, nil)
	choices := fieldView(t, describe(t, f, s), "RecPick").Choices
	if len(choices) != 0 {
		t.Fatal(choices)
	}
	f.g.RunInMode = "SystemModeWithoutSharing"
	a, issues := readScreen(t, f, s, submission("Txt", "ok", "Look", id, "RecPick", "Accts."+id), true)
	if len(issues) != 1 || issues[0].Field != "Look" || issues[0].Code != "NO_RECORD" || a["RecPick"].Value.Param() != id {
		t.Fatal(a, issues)
	}
	f.g.RunInMode = ""
	perms := policy.Union(policy.PermissionSet{Objects: map[string]policy.ObjectAccess{"Account": {Read: true}}})
	f.addUser("005000000000074AAA", perms)
	ctx, auto := f.tx.Automation(t.Context())
	own, err := auto.Save(ctx, records.ModeSystem, "Account", "", map[string]any{"Name": "P72 owned", "Industry": "Banking"})
	check(t, err)
	f.g.ChoiceSets["Accts"].DisplayField = "Industry"
	s.answer(f.g, map[string]Answer{"Look": {Value: value.Text(own)}})
	v := describe(t, f, s)
	if len(fieldView(t, v, "RecPick").Choices) > 0 || len(fieldView(t, v, "Ind").Choices) > 0 || fieldView(t, v, "Look").Value != nil {
		t.Fatal(v)
	}
	_, issues = readScreen(t, f, s, submission("Txt", "present", "RecPick", "Accts."+own, "Look", own), true)
	if len(issues) != 2 || issues[0].Code != "BAD_CHOICE" || issues[1].Code != "NO_RECORD" {
		t.Fatal(issues)
	}
}

func TestScreenQueryLimit(t *testing.T) {
	f := screenProbe(t)
	screenV2(t, f)
	s := screenStart(f, nil)
	fields := f.g.Nodes["S1"].Screen.Fields
	for j := range fields {
		if fields[j].Name == "RecPick" {
			fields[j].Choices = slices.Repeat([]string{"Accts"}, 101)
		}
	}
	_, err := DescribeScreen(t.Context(), f.tx, f.g, s, screenTime)
	var fe *FlowError
	if !errors.As(err, &fe) || fe.Code != "LIMIT_EXCEEDED" || fe.Element != "S1" {
		t.Fatalf("want S1 limit failure, got %T: %v", err, err)
	}
}

func TestScreenLookupDefaultFailure(t *testing.T) {
	f := screenProbe(t)
	screenV2(t, f)
	s := screenStart(f, submission("recordId", "not-an-id"))
	fields := f.g.Nodes["S1"].Screen.Fields
	for j := range fields {
		if fields[j].Name == "Look" {
			fields[j].Default = &flow.Operand{Ref: "recordId"}
		}
	}
	_, err := DescribeScreen(t.Context(), f.tx, f.g, s, screenTime)
	var fe *FlowError
	if !errors.As(err, &fe) || fe.Code != "INVALID_QUERY_FILTER_OPERATOR" || fe.Element != "S1" {
		t.Fatalf("want S1 lookup failure, got %T: %v", err, err)
	}
}
