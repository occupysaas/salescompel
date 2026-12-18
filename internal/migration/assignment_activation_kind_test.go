package migration

import "testing"

// TestAssignmentActivationJobKind: the metadata worker accepts assignment
// rule activation jobs (Plan 76), every earlier kind is still accepted, and
// the kind check still refuses any other unknown kind.
func TestAssignmentActivationJobKind(t *testing.T) {
	p := testPool(t)
	ctx := t.Context()
	if err := Up(ctx, p); err != nil {
		t.Fatal(err)
	}
	productExec(t, p, "INSERT INTO tenants(id) VALUES('aj')",
		`INSERT INTO sc_setup.metadata_jobs(tenant_id,id,kind,status,created_by,options) VALUES('aj','job1','assignment-activation','Pending','actor','{"ruleId":"01Q000000000001AAA","active":true}')`,
		"INSERT INTO sc_setup.metadata_jobs(tenant_id,id,kind,status,created_by) VALUES('aj','job3','deploy','Pending','actor')",
		"INSERT INTO sc_setup.metadata_jobs(tenant_id,id,kind,status,created_by) VALUES('aj','job4','retrieve','Pending','actor')",
		`INSERT INTO sc_setup.metadata_jobs(tenant_id,id,kind,status,created_by,options) VALUES('aj','job5','flow-activation','Pending','actor','{"apiName":"X","version":1}')`)
	if _, err := p.Exec(ctx, "INSERT INTO sc_setup.metadata_jobs(tenant_id,id,kind,status,created_by) VALUES('aj','job2','bogus','Pending','actor')"); sqlState(err) != "23514" {
		t.Fatal(err)
	}
}
