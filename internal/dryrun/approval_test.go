package dryrun

import (
	"strings"
	"testing"

	"salescompel/internal/mdapi"
	"salescompel/internal/metadeploy"
)

func approvalItems(t *testing.T, outcome metadeploy.Outcome, problems ...string) []Item {
	t.Helper()
	const path = "approvalProcesses/Account.Deal.approvalProcess"
	xml := "<ApprovalProcess><active>true</active></ApprovalProcess>"
	cp := mdapi.Component{Type: "ApprovalProcess", FullName: "Account.Deal", FileName: path, Node: node(t, xml)}
	ms := []mdapi.DeployMessage{{Success: true}}
	for _, p := range problems {
		ms = append(ms, mdapi.DeployMessage{Success: true, ProblemType: "Warning", Problem: p})
	}
	r := metadeploy.CheckResult{Components: []metadeploy.Checked{{Component: cp, Outcome: outcome, Messages: ms}}, Files: map[string][]byte{path: []byte(xml)}}
	return ClassifyMetadata(r, nil, "", func(string) bool { return false }).Items
}

func summary(items []Item) string {
	var out []string
	for _, it := range items {
		out = append(out, string(it.Classification)+"/"+string(it.Severity)+"/"+it.Code)
	}
	return strings.Join(out, " ")
}

func TestDryRunApprovalProcess(t *testing.T) {
	for name, c := range map[string]struct {
		outcome  metadeploy.Outcome
		problems []string
		want     string
	}{
		"runs": {metadeploy.OutcomeApplied, nil, "supported/info/"},
		"runs without an alert": {metadeploy.OutcomeApplied, []string{"Approval process Deal: finalApprovalActions: the Alert action Mail is not run (approval-action-not-run)."},
			"supported/info/ storedNotEnforced/warning/approval-action-not-run"},
		"queue step": {metadeploy.OutcomeStored, []string{"Approval process Deal: step One: queue approvers are not supported (approval-approver-unsupported).",
			"Approval process Deal: step One has no approver SalesCompel can assign (approval-approver-unsupported).", "Approval process Deal was stored inactive."},
			"storedNotEnforced/blocker/automation-inactive"},
		"users later": {metadeploy.OutcomeStored, []string{"Approval process Deal: step One: no user named a@example.com (approval-users-missing).", "Approval process Deal was stored inactive."},
			"storedNotEnforced/warning/approval-users-missing"},
	} {
		if got := summary(approvalItems(t, c.outcome, c.problems...)); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
}
