package records

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"salescompel/internal/metadata"
	"salescompel/internal/recordid"
)

// writtenTestEmailer queues every message, or refuses it when refusal is set.
type writtenTestEmailer struct{ refusal error }

func (e writtenTestEmailer) QueueFlowEmail(_ context.Context, sp pgx.Tx, _, _ Principal, _ FlowEmail, now time.Time) error {
	if e.refusal != nil {
		return e.refusal
	}
	AddEmailReservation(sp, EmailReservation{At: now, Count: 1})
	return nil
}

// writtenUnit is a fresh unit bound to a fake transaction.
func writtenUnit(t *testing.T, emailer FlowEmailer) (context.Context, *unitTx, *Automation) {
	ctx := BeginUnit(t.Context())
	tx := &unitTx{Tx: new(retryTestTx), u: unit(ctx), emailer: emailer}
	return ctx, tx, &Automation{db: tx, unit: tx.u}
}

// execTestTx accepts every statement and changes nothing.
type execTestTx struct{ retryTestTx }

func (*execTestTx) Exec(context.Context, string, ...any) (pgconn.CommandTag, error) {
	return pgconn.CommandTag{}, nil
}

func TestWrittenFlag(t *testing.T) {
	t.Run("without a database", func(t *testing.T) {
		t.Parallel()
		t.Run("no unit", func(t *testing.T) {
			t.Parallel()
			if (*Automation)(nil).Written() || new(Automation).Written() {
				t.Fatal("written without a unit")
			}
		})
		t.Run("reset chunk keeps it", func(t *testing.T) {
			t.Parallel()
			for _, shared := range []bool{false, true} {
				u := unit(BeginUnit(t.Context()))
				u.sharedLimits = shared
				u.markWritten()
				u.resetChunk()
				if !u.written {
					t.Fatalf("shared=%v: resetChunk cleared the flag", shared)
				}
			}
		})
		t.Run("savepoint rollback restores it", func(t *testing.T) {
			t.Parallel()
			ctx, tx, a := writtenUnit(t, nil)
			sp, err := tx.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			markWrittenOn(ctx, sp)
			if !a.Written() {
				t.Fatal("write in the savepoint not marked")
			}
			if err = sp.Rollback(ctx); err != nil || a.Written() {
				t.Fatalf("after rollback: err=%v written=%v", err, a.Written())
			}
		})
		t.Run("savepoint rollback keeps an earlier write", func(t *testing.T) {
			t.Parallel()
			ctx, tx, a := writtenUnit(t, nil)
			tx.u.markWritten()
			sp, err := tx.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if err = sp.Rollback(ctx); err != nil || !a.Written() {
				t.Fatalf("after rollback: err=%v written=%v", err, a.Written())
			}
		})
		t.Run("savepoint release keeps it", func(t *testing.T) {
			t.Parallel()
			ctx, tx, a := writtenUnit(t, nil)
			sp, err := tx.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			markWrittenOn(ctx, sp)
			if err = sp.Commit(ctx); err != nil || !a.Written() {
				t.Fatalf("after release: err=%v written=%v", err, a.Written())
			}
		})
		t.Run("queue email", func(t *testing.T) {
			t.Parallel()
			ctx, _, a := writtenUnit(t, writtenTestEmailer{})
			if err := a.QueueEmail(ctx, ModeUser, FlowEmail{}, time.Time{}); err != nil || !a.Written() {
				t.Fatalf("err=%v written=%v", err, a.Written())
			}
		})
		t.Run("refused email", func(t *testing.T) {
			t.Parallel()
			refused := &APIError{Status: 400, Message: "refused"}
			ctx, _, a := writtenUnit(t, writtenTestEmailer{refusal: refused})
			if err := a.QueueEmail(ctx, ModeUser, FlowEmail{}, time.Time{}); err != refused || a.Written() {
				t.Fatalf("err=%v written=%v", err, a.Written())
			}
		})
		t.Run("outbox row", func(t *testing.T) {
			t.Parallel()
			_, tx, a := writtenUnit(t, nil)
			AddEmailReservation(tx, EmailReservation{OutboxID: "mail", Count: 1})
			if !a.Written() {
				t.Fatal("outbox row not marked")
			}
		})
		t.Run("flow queues", func(t *testing.T) {
			t.Parallel()
			due := time.Unix(2_000_000_000, 0)
			for name, write := range map[string]func(context.Context, *Automation) error{
				"QueueScheduled": func(ctx context.Context, a *Automation) error {
					return a.QueueScheduled(ctx, []ScheduledItem{{Kind: "path", DefinitionID: "d", RecordID: "r", PathName: "p", DueAt: due}})
				},
				"CancelScheduled": func(ctx context.Context, a *Automation) error { return a.CancelScheduled(ctx, "d", "r") },
				"RetimeScheduled": func(ctx context.Context, a *Automation) error {
					return a.RetimeScheduled(ctx, "d", "r", "p", due, "v")
				},
				"QueueProcessItems": func(ctx context.Context, a *Automation) error {
					return a.QueueProcessItems(ctx, due.Add(-time.Hour), []ScheduledItem{{DefinitionID: "d", RecordID: "r", PathName: "p", DueAt: due}})
				},
				"CancelProcessWaits": func(ctx context.Context, a *Automation) error {
					return a.CancelProcessWaits(ctx, "d", "r", []string{"w"})
				},
				"FailParkedProcessItems": func(ctx context.Context, a *Automation) error {
					return a.FailParkedProcessItems(ctx, "r", "v", "m")
				},
				"RetimeProcessItem": func(ctx context.Context, a *Automation) error {
					return a.RetimeProcessItem(ctx, ProcessItem{ID: "i"}, due.Add(-time.Hour), due)
				},
			} {
				ctx := BeginUnit(t.Context())
				tx := &unitTx{Tx: new(execTestTx), u: unit(ctx)}
				a := &Automation{db: tx, unit: tx.u}
				if err := write(ctx, a); err != nil || !a.Written() {
					t.Errorf("%s: err=%v written=%v", name, err, a.Written())
				}
			}
		})
		t.Run("chunk retry", func(t *testing.T) {
			t.Parallel()
			for _, before := range []bool{false, true} {
				ctx := BeginUnit(t.Context())
				u := unit(ctx)
				if before {
					u.markWritten()
				}
				attempts := 0
				_, err := RetryChunk(ctx, new(retryTestTx), 2, func(ctx context.Context, _ pgx.Tx, _ map[int]error) error {
					attempts++
					if attempts == 1 {
						// A rejected attempt writes, then its savepoint is rolled back.
						unit(ctx).markWritten()
						return &ChunkError{Failures: []MasterFailure{{Rows: []int{1}, Err: errors.New("refused")}}}
					}
					return nil
				})
				if err != nil || attempts != 2 || u.written != before {
					t.Errorf("marked before %v: err=%v attempts=%d written=%v", before, err, attempts, u.written)
				}
			}
		})
		t.Run("queued master", func(t *testing.T) {
			t.Parallel()
			rollup := Field{Name: "Total__c", Options: metadata.Options{Summary: &metadata.Summary{Operation: "count"}}}
			u := unit(BeginUnit(t.Context()))
			u.writesMaster(masterUpdate{ref: masterRef{Object: Object{Name: "Plain__c"}, ID: "a"}})
			if u.written {
				t.Fatal("marked a master that was not queued")
			}
			u.writesMaster(masterUpdate{ref: masterRef{Object: Object{Name: "Master__c", Fields: []Field{rollup}}, ID: "b"}})
			if !u.written || len(u.masters) != 1 {
				t.Fatalf("written=%v masters=%v", u.written, u.masters)
			}
		})
	})
	t.Run("database", func(t *testing.T) {
		b := ruleFixture(t)
		b.do(func(db database) {
			fresh := func(db database) *Automation {
				u := unit(BeginUnit(b.ctx))
				return &Automation{db: &unitTx{Tx: db.(pgx.Tx), u: u}, principal: b.p, unit: u}
			}
			var id string
			t.Run("insert", func(t *testing.T) {
				a := fresh(db)
				var err error
				if id, err = a.Save(b.ctx, ModeUser, "Account", "", map[string]any{"Name": "Written"}); err != nil || !a.Written() {
					t.Fatalf("err=%v written=%v", err, a.Written())
				}
			})
			t.Run("read", func(t *testing.T) {
				a := fresh(db)
				if _, err := a.Query(b.ctx, ModeUser, "SELECT Id, Name FROM Account"); err != nil {
					t.Fatal(err)
				}
				if _, err := a.StoredRecord(b.ctx, "Account", id); err != nil {
					t.Fatal(err)
				}
				if a.Written() {
					t.Fatal("a read marked the unit")
				}
			})
			t.Run("update", func(t *testing.T) {
				a := fresh(db)
				if _, err := a.Save(b.ctx, ModeUser, "Account", id, map[string]any{"Name": "Written again"}); err != nil || !a.Written() {
					t.Fatalf("err=%v written=%v", err, a.Written())
				}
			})
			t.Run("rolled back insert", func(t *testing.T) {
				a := fresh(db)
				sp, err := a.db.(pgx.Tx).Begin(b.ctx)
				if err != nil {
					t.Fatal(err)
				}
				inner := &Automation{db: sp, principal: b.p, unit: a.unit}
				if _, err = inner.Save(b.ctx, ModeUser, "Account", "", map[string]any{"Name": "Undone"}); err != nil || !a.Written() {
					t.Fatalf("err=%v written=%v", err, a.Written())
				}
				if err = sp.Rollback(b.ctx); err != nil || a.Written() {
					t.Fatalf("after rollback: err=%v written=%v", err, a.Written())
				}
			})
			t.Run("system share delete", func(t *testing.T) {
				// setupWrite returns before runStageSequence and deletes the
				// share row itself, so it marks the unit. The row is written
				// with plain SQL, outside any unit.
				share, err := recordid.New("00r")
				if err != nil {
					t.Fatal(err)
				}
				if _, err = db.Exec(b.ctx, `INSERT INTO sc_sharing.shares(tenant_id,id,object_id,record_id,user_or_group_id,access_level)
 VALUES($1,$2,$3,$4,$5,'Edit')`, b.p.Tenant, share, b.object("Account").ID, id, b.p.User); err != nil {
					t.Fatal(err)
				}
				a := fresh(db)
				if err = a.Delete(b.ctx, ModeSystem, "AccountShare", share); err != nil || !a.Written() {
					t.Fatalf("err=%v written=%v", err, a.Written())
				}
			})
			t.Run("delete", func(t *testing.T) {
				a := fresh(db)
				if err := a.Delete(b.ctx, ModeUser, "Account", id); err != nil || !a.Written() {
					t.Fatalf("err=%v written=%v", err, a.Written())
				}
			})
		})
	})
}
