package dryrun

import (
	"strings"
	"testing"

	"salescompel/internal/mdapi"
	"salescompel/internal/metadeploy"
)

const assignmentPath = "assignmentRules/Lead.assignmentRules"

// assignmentCheck builds a check result holding one AssignmentRules file of
// object with the given outcome, its bytes included as the real dry run has.
func assignmentCheck(t *testing.T, object, xml string, outcome metadeploy.Outcome) metadeploy.CheckResult {
	t.Helper()
	path := "assignmentRules/" + object + ".assignmentRules"
	cp := mdapi.Component{Type: "AssignmentRules", FullName: object, FileName: path, Node: node(t, xml)}
	return metadeploy.CheckResult{
		Components: []metadeploy.Checked{{Component: cp, Outcome: outcome}},
		Files:      map[string][]byte{path: []byte(xml)},
	}
}

// activeRule is an AssignmentRules file with one active rule holding entries.
func activeRule(entries ...string) string {
	return "<AssignmentRules><assignmentRule><fullName>Routing</fullName><active>true</active>" +
		strings.Join(entries, "") + "</assignmentRule></AssignmentRules>"
}

func userEntry(extra string) string {
	return "<ruleEntry><assignedTo>rep@example.com</assignedTo><assignedToType>User</assignedToType>" + extra + "</ruleEntry>"
}

func queueEntry(name string) string {
	return "<ruleEntry><assignedTo>" + name + "</assignedTo><assignedToType>Queue</assignedToType></ruleEntry>"
}

func classifyAssignment(t *testing.T, r metadeploy.CheckResult) []Item {
	t.Helper()
	return ClassifyMetadata(r, nil, "", func(string) bool { return false }).Items
}

func TestDryRunAssignmentRuleRuns(t *testing.T) {
	items := classifyAssignment(t, assignmentCheck(t, "Lead", activeRule(userEntry("")), metadeploy.OutcomeApplied))
	if len(items) != 1 {
		t.Fatalf("items = %+v", items)
	}
	it := items[0]
	if it.Classification != Supported || it.Severity != Info || it.Code != "" || it.Message != appliedMessage || it.Path != assignmentPath {
		t.Fatalf("item = %+v", it)
	}
}

func TestDryRunAssignmentQueueBlocker(t *testing.T) {
	items := classifyAssignment(t, assignmentCheck(t, "Lead", activeRule(userEntry(""), queueEntry("Q1")), metadeploy.OutcomeStored))
	if len(items) != 1 {
		t.Fatalf("items = %+v", items)
	}
	it := items[0]
	if it.Classification != StoredNotEnforced || it.Severity != Blocker || it.Code != "automation-inactive" ||
		!strings.HasPrefix(it.Message, Codes["automation-inactive"]+" It can't run: ") || !strings.Contains(it.Message, "queue") ||
		!strings.Contains(it.Message, "entry 2") || strings.Contains(it.Message, "more") || !strings.HasSuffix(it.Message, ".") {
		t.Fatalf("item = %+v", it)
	}

	items = classifyAssignment(t, assignmentCheck(t, "Lead", activeRule(queueEntry("Q1"), queueEntry("Q2"), queueEntry("Q3"), queueEntry("Q4")), metadeploy.OutcomeStored))
	if len(items) != 1 || items[0].Severity != Blocker || !strings.Contains(items[0].Message, "and 1 more.") ||
		strings.Contains(items[0].Message, "entry 4") {
		t.Fatalf("items = %+v", items)
	}
}

func TestDryRunAssignmentUsersMissing(t *testing.T) {
	items := classifyAssignment(t, assignmentCheck(t, "Lead", activeRule(userEntry("")), metadeploy.OutcomeStored))
	if len(items) != 1 {
		t.Fatalf("items = %+v", items)
	}
	it := items[0]
	if it.Classification != StoredNotEnforced || it.Severity != Warning || it.Code != "assignment-users-missing" || it.Message != Codes["assignment-users-missing"] {
		t.Fatalf("item = %+v", it)
	}
}

func TestDryRunAssignmentTemplateWarning(t *testing.T) {
	items := classifyAssignment(t, assignmentCheck(t, "Lead", activeRule(userEntry("<template>X</template>")), metadeploy.OutcomeApplied))
	if len(items) != 2 {
		t.Fatalf("items = %+v", items)
	}
	if it := items[0]; it.Classification != Supported || it.Severity != Info || it.Code != "" {
		t.Fatalf("first item = %+v", it)
	}
	it := items[1]
	if it.Classification != StoredNotEnforced || it.Severity != Warning || it.Code != "assignment-email-not-sent" ||
		it.Message != Codes["assignment-email-not-sent"] || it.Type != "AssignmentRules" || it.Name != "Lead" || it.Path != assignmentPath || it.Area != "metadata" {
		t.Fatalf("second item = %+v", it)
	}
}

func TestDryRunCaseAssignmentUnchanged(t *testing.T) {
	items := classifyAssignment(t, assignmentCheck(t, "Case", activeRule(userEntry("")), metadeploy.OutcomeStored))
	if len(items) != 1 {
		t.Fatalf("items = %+v", items)
	}
	it := items[0]
	if it.Classification != StoredNotEnforced || it.Severity != Blocker || it.Code != "automation-inactive" || it.Message != Codes["automation-inactive"] {
		t.Fatalf("item = %+v", it)
	}
}

func TestDryRunAssignmentUnparsedUnchanged(t *testing.T) {
	xml := "<AssignmentRules><assignmentRule><active>true</active></assignmentRule></AssignmentRules>"
	items := classifyAssignment(t, assignmentCheck(t, "Lead", xml, metadeploy.OutcomeStored))
	if len(items) != 1 {
		t.Fatalf("items = %+v", items)
	}
	it := items[0]
	if it.Classification != StoredNotEnforced || it.Severity != Blocker || it.Code != "automation-inactive" || it.Message != Codes["automation-inactive"] {
		t.Fatalf("item = %+v", it)
	}
}

func TestDryRunAssignmentCriteriaNoCatalog(t *testing.T) {
	criteria := "<criteriaItems><field>Lead.City</field><operation>equals</operation><value>X</value></criteriaItems>"
	items := classifyAssignment(t, assignmentCheck(t, "Lead", activeRule(userEntry(criteria)), metadeploy.OutcomeStored))
	if len(items) != 1 {
		t.Fatalf("items = %+v", items)
	}
	it := items[0]
	if it.Severity != Blocker || it.Code != "automation-inactive" || !strings.Contains(it.Message, "criteria") {
		t.Fatalf("item = %+v", it)
	}
}
