package records

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// Record locking statements while executing them against the real detail.
type approvalLockTrace struct {
	pgx.Tx
	locks []string
}

func (d *approvalLockTrace) Exec(ctx context.Context, q string, args ...any) (pgconn.CommandTag, error) {
	d.trace(q)
	return d.Tx.Exec(ctx, q, args...)
}
func (d *approvalLockTrace) QueryRow(ctx context.Context, q string, args ...any) pgx.Row {
	d.trace(q)
	return d.Tx.QueryRow(ctx, q, args...)
}
func (d *approvalLockTrace) trace(q string) {
	if strings.Contains(q, "FOR UPDATE") || strings.Contains(q, "FOR NO KEY UPDATE") {
		d.locks = append(d.locks, q)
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
			first = "process_instance_rows"
			s := deleteState{saveState: newSaveState(db, r.p, "delete", "Rd__c", id, nil, maskFull)}
			if err := s.deleteAccess(ctx); err != nil {
				t.Fatal(err)
			}
		}
		if len(db.locks) < 2 || !strings.Contains(db.locks[0], first) || !strings.Contains(strings.Join(db.locks[1:], " "), detail.TableSQL()) {
			t.Errorf("%s locks: %v", op, db.locks)
		}
		db.Rollback(ctx)
	}
}
