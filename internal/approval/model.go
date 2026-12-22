// Package approval reads ApprovalProcess metadata and stores the definitions
// SalesCompel runs (Plan 75). The stored file stays the source of truth: the
// table holds what SOQL and the REST resource list, and Load parses the rest
// from the file when a request needs it.
package approval

import (
	"salescompel/internal/assignment"
	"salescompel/internal/workflow"
)

// Limits from the Metadata API reference.
const (
	MaxSteps     = 30
	MaxApprovers = 25
)

// Record editability values.
const (
	AdminOnly              = "AdminOnly"
	AdminOrCurrentApprover = "AdminOrCurrentApprover"
)

// Criteria are entry criteria: items with an optional filter, or a formula.
type Criteria struct {
	BooleanFilter string
	Formula       string
	Items         []assignment.Criterion
}

// Empty reports criteria every record meets.
func (c Criteria) Empty() bool { return c.Formula == "" && len(c.Items) == 0 }

// Rule gives the criteria as a workflow rule, so the workflow engine judges
// them (D75-08).
func (c Criteria) Rule(name string) workflow.Rule {
	return workflow.Rule{ID: "approval:" + name, Name: name, BooleanFilter: c.BooleanFilter, Formula: c.Formula, Criteria: c.Items}
}

// Approver is one assigned approver of a step.
type Approver struct {
	Name string
	Type string // adhoc, user, userHierarchyField, relatedUserField, queue
}

// Step is one approval step, in file order.
type Step struct {
	Name             string
	Label            string
	Description      string
	AllowDelegate    bool
	Approvers        []Approver
	WhenMultiple     string // Unanimous (default) or FirstResponse
	Entry            Criteria
	IfCriteriaNotMet string // ApproveRecord, RejectRecord, GotoNextStep or empty
	RejectBehavior   string // RejectRequest, BackToPrevious or empty
	ApprovalActions  []workflow.ActionRef
	RejectionActions []workflow.ActionRef
}

// FirstResponse reports a step that one answer settles.
func (s Step) FirstResponse() bool { return s.WhenMultiple == "FirstResponse" }

// Submitter is one allowed submitter.
type Submitter struct {
	Submitter string
	Type      string
}

// Process is a parsed ApprovalProcess. ID is set once it is stored.
type Process struct {
	ID                 string
	Object             string
	Name               string
	Label              string
	Description        string
	Active             bool
	Order              int
	AllowRecall        bool
	Submitters         []Submitter
	Entry              Criteria
	Steps              []Step
	Initial            []workflow.ActionRef
	FinalApproval      []workflow.ActionRef
	FinalRejection     []workflow.ActionRef
	Recall             []workflow.ActionRef
	FinalApprovalLock  bool
	FinalRejectionLock bool
	Editability        string
	HierarchyField     string
	UseOwnerHierarchy  bool
}

// FullName is Object.Name, the component's name.
func (p Process) FullName() string { return p.Object + "." + p.Name }

// Actions lists every action reference of the process with where it is.
func (p Process) Actions() []Placed {
	var out []Placed
	add := func(where string, refs []workflow.ActionRef) {
		for _, r := range refs {
			out = append(out, Placed{Where: where, Ref: r})
		}
	}
	add("initialSubmissionActions", p.Initial)
	add("finalApprovalActions", p.FinalApproval)
	add("finalRejectionActions", p.FinalRejection)
	add("recallActions", p.Recall)
	for _, s := range p.Steps {
		add(s.Name+".approvalActions", s.ApprovalActions)
		add(s.Name+".rejectionActions", s.RejectionActions)
	}
	return out
}

// Placed is an action reference and where the file names it.
type Placed struct {
	Where string
	Ref   workflow.ActionRef
}

// Shape is what can't change once a process has been active (D75-04): the
// steps' number, order and names, and their reject and skip behaviour.
func (p Process) Shape() string {
	s := ""
	for _, st := range p.Steps {
		s += st.Name + "|" + st.RejectBehavior + "|" + st.IfCriteriaNotMet + ";"
	}
	return s
}
