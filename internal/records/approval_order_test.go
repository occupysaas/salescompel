package records

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"salescompel/internal/approval"
	"salescompel/internal/metadata"
	"salescompel/internal/recordid"
	"salescompel/internal/workflow"
)

// Record locking statements while executing them against the real detail.
type approvalLockTrace struct {
	pgx.Tx
	locks   []string
	queries []string
	root    *approvalLockTrace
}

func (d *approvalLockTrace) Begin(ctx context.Context) (pgx.Tx, error) {
	tx, err := d.Tx.Begin(ctx)
	return &approvalLockTrace{Tx: tx, root: d}, err
}
func (d *approvalLockTrace) Exec(ctx context.Context, q string, args ...any) (pgconn.CommandTag, error) {
	d.trace(q, args)
	return d.Tx.Exec(ctx, q, args...)
}
func (d *approvalLockTrace) QueryRow(ctx context.Context, q string, args ...any) pgx.Row {
	d.trace(q, args)
	return d.Tx.QueryRow(ctx, q, args...)
}
func (d *approvalLockTrace) Query(ctx context.Context, q string, args ...any) (pgx.Rows, error) {
	d.trace(q, args)
	return d.Tx.Query(ctx, q, args...)
}

// trace keeps a locking statement with its arguments.
func (d *approvalLockTrace) trace(q string, args []any) {
	if d.root != nil {
		d.root.trace(q, args)
		return
	}
	d.queries = append(d.queries, q)
	if strings.Contains(q, "FOR UPDATE") || strings.Contains(q, "FOR NO KEY UPDATE") {
		d.locks = append(d.locks, q+" "+fmt.Sprint(args...))
	}
}
func TestApprovalMasterOrder(t *testing.T) {
	r := rollupWriteFixture(t)
	m := r.create("Rm__c", map[string]any{"Name": "parent"})
	id := r.detailRow("Rd__c", m, nil)
	parent, _ := r.p.Catalog.Object("Rm__c")
	detail, _ := r.p.Catalog.Object("Rd__c")
	for _, op := range []string{"submit", "delete"} {
		db := &approvalLockTrace{Tx: hierarchyLockTx(r.binDB)}
		ctx := UnitContext(r.ctx, db)
		first := parent.TableSQL()
		if op == "submit" {
			a := approvalRun{t: &Tx{db: db, principal: r.p, catalog: *r.p.Catalog}, caller: r.p}
			// No process is needed to exercise the locks preceding process selection.
			err := a.submit(ctx, ApprovalRequest{ContextID: id})
			if err == nil || err.Error() != errNoApplicableProcess().Error() {
				t.Fatal(err)
			}
		} else {
			s := deleteState{saveState: newSaveState(db, r.p, "delete", "Rd__c", id, nil, maskFull)}
			if err := s.deleteAccess(ctx); err != nil {
				t.Fatal(err)
			}
			if n := strings.Count(strings.Join(db.queries, " "), "FROM sc_setup.process_instance_rows"); n != 1 {
				t.Errorf("pending checks: %d", n)
			}
		}
		if len(db.locks) < 2 || !strings.Contains(db.locks[0], first) || !strings.Contains(strings.Join(db.locks[1:], " "), detail.TableSQL()) {
			t.Errorf("%s locks: %v", op, db.locks)
		}
		db.Rollback(ctx)
	}
}

// installApprovalProcess stores one active process file of object.
func (b *binDB) installApprovalProcess(object, name, xml string) {
	b.t.Helper()
	full := object + "." + name
	err := metadata.OwnerTx(b.ctx, b.pool, b.p.Tenant, func(tx pgx.Tx) error {
		if _, err := tx.Exec(b.ctx, `INSERT INTO sc_setup.metadata_components(tenant_id,type,full_name,path,content,sha256,modified_by)
 VALUES($1,'ApprovalProcess',$2,'approvalProcesses/'||$2||'.approvalProcess',$3,'seed','actor')`, b.p.Tenant, full, []byte(xml)); err != nil {
			return err
		}
		p, err := approval.Parse(full, []byte(xml))
		if err != nil {
			return err
		}
		_, err = approval.Put(b.ctx, tx, p, true, b.p.User)
		return err
	})
	if err != nil {
		b.t.Fatal(err)
	}
}

// Approval field updates on the master-detail parent, and the roll-up on the
// grandparent over the field they set, are locked before the detail by both
// submit and answer.
func TestApprovalActionMasterOrder(t *testing.T) {
	r, g, _ := threeLevels(t)
	m := r.create("Rm__c", map[string]any{"Name": "m", "Top__c": g})
	installUpdates(r.binDB, "Rd__c", []workflow.FieldUpdate{literal("note", "Note__c", "approved"),
		onMaster(literal("above", "Size__c", "7"), "Master__c"), onMaster(literal("again", "Size__c", "8"), "Master__c")})
	r.installApprovalProcess("Rd__c", "Desk", `<ApprovalProcess xmlns="http://soap.sforce.com/2006/04/metadata">
 <active>true</active><allowedSubmitters><type>allInternalUsers</type></allowedSubmitters>
 <approvalStep><allowDelegate>false</allowDelegate>
  <approvalActions><action><name>note</name><type>FieldUpdate</type></action><action><name>again</name><type>FieldUpdate</type></action></approvalActions>
  <assignedApprover><approver><name>`+r.p.User+`</name><type>user</type></approver></assignedApprover>
  <label>Review</label><name>Review</name></approvalStep>
 <initialSubmissionActions><action><name>above</name><type>FieldUpdate</type></action></initialSubmissionActions>
 <label>Desk</label><recordEditability>AdminOnly</recordEditability>
</ApprovalProcess>`)
	// The approver reads the detail through the System Administrator profile.
	grant, err := recordid.New("110")
	if err != nil {
		t.Fatal(err)
	}
	assignment, err := recordid.New("0Pa")
	if err != nil {
		t.Fatal(err)
	}
	r.do(func(db database) {
		if _, err := db.Exec(r.ctx, `INSERT INTO sc_setup.object_permissions(id,tenant_id,parent_id,sobject_type,permissions_read)
 SELECT $1,$2,permission_set_id,'Rd__c',true FROM sc_setup.profiles WHERE tenant_id=$2 AND name='System Administrator'`, grant, r.p.Tenant); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(r.ctx, `INSERT INTO sc_setup.permission_set_assignments(id,tenant_id,assignee_id,permission_set_id)
 SELECT $1,u.tenant_id,u.id,p.permission_set_id FROM sc_setup.users u JOIN sc_setup.profiles p ON p.tenant_id=u.tenant_id AND p.id=u.profile_id
 WHERE u.tenant_id=$2 AND u.id=$3 AND NOT EXISTS(SELECT FROM sc_setup.permission_set_assignments a WHERE a.tenant_id=u.tenant_id AND a.assignee_id=u.id)`, assignment, r.p.Tenant, r.p.User); err != nil {
			t.Fatal(err)
		}
	})
	id := r.detailRow("Rd__c", m, nil)
	run := func(req ApprovalRequest) (res ApprovalResult) {
		trace := &approvalLockTrace{}
		r.lockRace([2]string{"Rg__c", g}, [][2]string{{"Rm__c", m}, {"Rd__c", id}}, func(ctx context.Context, db database) error {
			ctx = BeginUnit(ctx)
			trace.Tx = db.(pgx.Tx)
			tx := &Tx{db: trace, principal: r.p, catalog: *r.p.Catalog}
			var err error
			if res, err = tx.ProcessApproval(ctx, req, time.Now()); err != nil {
				return err
			}
			return tx.EndUnit(ctx)
		})
		if req.ActionType == "Approve" {
			instance := slices.IndexFunc(trace.locks, func(q string) bool { return strings.Contains(q, "FROM sc_setup.process_instance_rows") })
			master := slices.IndexFunc(trace.locks, func(q string) bool {
				return strings.Contains(q, r.object("Rg__c").TableSQL()) || strings.Contains(q, r.object("Rm__c").TableSQL())
			})
			if instance < 0 || master <= instance {
				t.Errorf("answer locks: %v", trace.locks)
			}
		} else if n := strings.Count(strings.Join(trace.queries, " "), "type='ApprovalProcess'"); n != 1 {
			t.Errorf("process reads: %d", n)
		}
		return res
	}
	res := run(ApprovalRequest{ActionType: "Submit", Process: "desk", ContextID: id})
	if res.InstanceStatus != "Pending" || len(res.NewWorkitemIDs) != 1 {
		t.Fatalf("%+v", res)
	}
	r.expectValues(m, map[string]string{"Size__c": "7"})
	if got := r.textOf("Rg__c", "Sizes__c", g); got != "7" {
		t.Fatal("grandparent sum", got)
	}

	// A cascade delete of the parent locks the detail's pending request
	// before the parent, as an answer does.
	db := &approvalLockTrace{Tx: hierarchyLockTx(r.binDB)}
	s := deleteState{saveState: newSaveState(db, r.p, "delete", "Rm__c", m, nil, maskFull)}
	if err := s.deleteAccess(UnitContext(r.ctx, db)); err != nil {
		t.Fatal(err)
	}
	parent := r.object("Rm__c").TableSQL()
	child := slices.IndexFunc(db.locks, func(q string) bool { return strings.Contains(q, "process_instance_rows") && strings.Contains(q, id) })
	first := slices.IndexFunc(db.locks, func(q string) bool { return strings.Contains(q, parent) })
	if child < 0 || first >= 0 && first < child {
		t.Errorf("delete locks: %v", db.locks)
	}
	db.Rollback(r.ctx)

	// Starting one level higher must still lock m before id.
	db = &approvalLockTrace{Tx: hierarchyLockTx(r.binDB)}

	s = deleteState{saveState: newSaveState(db, r.p, "delete", "Rg__c", g, nil, maskFull)}
	if err := s.deleteAccess(UnitContext(r.ctx, db)); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(db.locks, func(q string) bool {
		return strings.Contains(q, "process_instance_rows") && strings.Contains(q, "ORDER BY u.n FOR UPDATE") && strings.Contains(q, strings.Join([]string{g, m, id}, " "))
	}) {
		t.Errorf("cascade locks: %v", db.locks)
	}
	if n := strings.Count(strings.Join(db.queries, " "), "SELECT id FROM "+r.object("Rd__c").TableSQL()); n != 1 {
		t.Errorf("detail previews: %d", n)
	}
	db.Rollback(r.ctx)

	db = &approvalLockTrace{Tx: hierarchyLockTx(r.binDB)}

	if _, err := db.Exec(r.ctx, "UPDATE sc_setup.process_instance_workitem_rows SET step_index=99 WHERE tenant_id=$1 AND id=$2", r.p.Tenant, res.NewWorkitemIDs[0]); err != nil {
		t.Fatal(err)
	}
	tx := &Tx{db: db, principal: r.p, catalog: *r.p.Catalog}
	if _, err := tx.ProcessApproval(BeginUnit(r.ctx), ApprovalRequest{ActionType: "Approve", ContextID: res.NewWorkitemIDs[0]}, time.Now()); err == nil || !strings.Contains(err.Error(), "process changed") {
		t.Fatal(err)
	}
	if strings.Contains(strings.Join(db.locks, " "), parent) {
		t.Errorf("invalid step locked master")
	}
	db.Rollback(r.ctx)
	res = run(ApprovalRequest{ActionType: "Approve", ContextID: res.NewWorkitemIDs[0]})
	if res.InstanceStatus != "Approved" {
		t.Fatalf("%+v", res)
	}
	r.expectValues(m, map[string]string{"Size__c": "8"})
	if got := r.textOf("Rg__c", "Sizes__c", g); got != "8" {
		t.Fatal("grandparent sum", got)
	}
	if got := r.textOf("Rd__c", "Note__c", id); got != "approved" {
		t.Fatal(got)
	}
}
