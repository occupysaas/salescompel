package metadeploy

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/assignment"
	"salescompel/internal/metadata"
	"salescompel/internal/recordid"
)

// runAssignmentJob submits an assignment rule activation job, runs the worker
// once and returns the finished job.
func (f fixture) runAssignmentJob(ruleID string, active bool) AssignmentActivation {
	f.t.Helper()
	id, err := SubmitAssignmentActivation(f.ctx, f.Pool, f.tenant, "fixture", ruleID, active)
	if err != nil {
		f.t.Fatal(err)
	}
	if r, err := AssignmentActivationResult(f.ctx, f.Pool, f.tenant, id); err != nil || r.Done {
		f.t.Fatal(r, err)
	}
	if _, err := FlowActivationResult(f.ctx, f.Pool, f.tenant, id); !errors.Is(err, ErrNotFound) {
		f.t.Fatalf("an assignment job read as a flow job: %v", err)
	}
	if ran, err := f.RunOnceTenant(f.ctx, f.tenant); !ran || err != nil {
		f.t.Fatal(ran, err)
	}
	r, err := AssignmentActivationResult(f.ctx, f.Pool, f.tenant, id)
	if err != nil || !r.Done {
		f.t.Fatal(r, err)
	}
	return r
}

// setupRevision is the tenant's setup revision, which every rule write bumps.
func (f fixture) setupRevision() int {
	f.t.Helper()
	return f.count("select revision from sc_setup.revisions where tenant_id=$1")
}

// TestAssignmentActivationJob: the worker turns a runnable rule on, refuses a
// rule that can't run without writing anything (D76-05), also when only its
// user assignee stops it, turns a rule off, and finds neither an unknown ID,
// a rule of another object nor another tenant's rule.
func TestAssignmentActivationJob(t *testing.T) {
	f := setup(t)
	ownerID, owner := f.leadUser("Standard User")
	if r := f.deployRules("Lead", rulesFile(ruleXML("R1", false, userTo(owner)), ruleXML("RQ", false, queueEntry)), rollbackOnError); !r.Success {
		t.Fatal(r.Details)
	}
	r1, rq := f.ruleID("R1"), f.ruleID("RQ")

	before, setupBefore := f.revision(), f.setupRevision()
	r := f.runAssignmentJob(r1, true)
	if r.Outcome != AssignmentActivated || !r.Report.Runs || len(r.Report.Reasons) != 0 {
		t.Fatalf("activate R1: %+v", r)
	}
	if got := f.ruleStates(); got != "R1:true:false RQ:false:false" {
		t.Fatalf("after activate: %q", got)
	}
	if f.revision() <= before || f.setupRevision() <= setupBefore {
		t.Fatal("an activation did not bump the revisions")
	}

	before, setupBefore = f.revision(), f.setupRevision()
	r = f.runAssignmentJob(rq, true)
	if r.Outcome != AssignmentRefused || r.Report.Runs || len(r.Report.Reasons) != 1 ||
		r.Report.Reasons[0].Code != "queue-unsupported" || r.Report.Reasons[0].Entry != 1 || r.Report.Reasons[0].Rule != "RQ" {
		t.Fatalf("activate RQ: %+v", r)
	}
	if got := f.ruleStates(); got != "R1:true:false RQ:false:false" {
		t.Fatalf("a refused activation changed the rules: %q", got)
	}
	if f.revision() != before || f.setupRevision() != setupBefore {
		t.Fatal("a refused activation bumped a revision")
	}

	unknown, err := recordid.New("01Q")
	if err != nil {
		t.Fatal(err)
	}
	if r = f.runAssignmentJob(unknown, true); r.Outcome != AssignmentNotFound {
		t.Fatalf("unknown rule: %+v", r)
	}
	if r = f.runAssignmentJob(unknown, false); r.Outcome != AssignmentNotFound {
		t.Fatalf("unknown rule, deactivate: %+v", r)
	}

	r = f.runAssignmentJob(r1, false)
	if r.Outcome != AssignmentDeactivated {
		t.Fatalf("deactivate R1: %+v", r)
	}
	if got := f.ruleStates(); got != "R1:false:false RQ:false:false" {
		t.Fatalf("after deactivate: %q", got)
	}

	// A rule of another object is never activated here: only Lead rules run.
	var caseID string
	if err := metadata.OwnerTx(f.ctx, f.Pool, f.tenant, func(tx pgx.Tx) error {
		rule := assignment.Rule{Object: "Case", Name: "C1", Entries: []assignment.Entry{{Order: 1, AssignedTo: owner, AssignedToType: "User"}}}
		saved, err := assignment.Replace(f.ctx, tx, "Case", []assignment.Rule{rule}, "fixture")
		if err == nil && len(saved) == 1 {
			caseID = saved[0].ID
		}
		return err
	}); err != nil || caseID == "" {
		t.Fatal(caseID, err)
	}
	if r = f.runAssignmentJob(caseID, true); r.Outcome != AssignmentNotFound {
		t.Fatalf("Case rule: %+v", r)
	}
	if n := f.count("select count(*) from sc_setup.assignment_rules where tenant_id=$1 and active"); n != 0 {
		t.Fatalf("%d active rules", n)
	}

	// The job checks the user assignees in its own transaction: R1's assignee
	// deactivated after the deploy stops the activation.
	f.deactivate(ownerID)
	before, setupBefore = f.revision(), f.setupRevision()
	r = f.runAssignmentJob(r1, true)
	if r.Outcome != AssignmentRefused || r.Report.Runs || len(r.Report.Reasons) != 1 ||
		r.Report.Reasons[0].Code != "user-inactive" || r.Report.Reasons[0].Entry != 1 || r.Report.Reasons[0].Rule != "R1" {
		t.Fatalf("activate R1 with an inactive assignee: %+v", r)
	}
	if got := f.ruleStates(); got != "C1:false:false R1:false:false RQ:false:false" {
		t.Fatalf("a refused activation changed the rules: %q", got)
	}
	if f.revision() != before || f.setupRevision() != setupBefore {
		t.Fatal("a refused activation bumped a revision")
	}

	// Another tenant's rule ID names no rule here, and its rule stays as it was.
	g := setup(t)
	_, theirOwner := g.leadUser("Standard User")
	if r := g.deployRules("Lead", rulesFile(ruleXML("T2", false, userTo(theirOwner))), rollbackOnError); !r.Success {
		t.Fatal(r.Details)
	}
	theirs := g.ruleID("T2")
	if r = f.runAssignmentJob(theirs, true); r.Outcome != AssignmentNotFound {
		t.Fatalf("another tenant's rule: %+v", r)
	}
	if got := g.ruleStates(); got != "T2:false:false" {
		t.Fatalf("another tenant's rule changed: %q", got)
	}
}
