package records

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
	"salescompel/internal/workflow"
)

// threeLevels makes Rd__c a detail of Rm__c, itself a detail of Rg__c, with
// roll-ups over both, and returns two top records, the lower id first.
func threeLevels(t *testing.T) (r *rollupDB, low, high string) {
	r = newRollupDB(t)
	r.customObjects([]string{"Rg__c"}, nil)
	inputs := append([]metadata.FieldInput{{Object: "Rm__c", Name: "Top__c", Label: "Top", Type: "MasterDetail", ReferenceTo: "Rg__c"}}, detailInputs("Rm__c", "Rd__c", true)...)
	r.customObjects([]string{"Rm__c", "Rd__c"}, inputs)
	r.masterStatus("Rm__c")
	top := rollupInput("Rg__c", "Sizes__c", "Rm__c", "sum", "Size__c")
	top.Summary.ForeignKey = "Top__c"
	r.rollups(top, rollupInput("Rm__c", "Total__c", "Rd__c", "sum", "Amount__c"))
	low, high = r.create("Rg__c", map[string]any{"Name": "g"}), r.create("Rg__c", map[string]any{"Name": "g"})
	return r, min(low, high), max(low, high)
}

// lockRace holds the row held, starts save, and waits until it blocks on that
// row. No row of free may be locked then. It then lets the save finish.
func (r *rollupDB) lockRace(held [2]string, free [][2]string, save func(context.Context, database) error) {
	r.t.Helper()
	holder := r.holdRow(held[0], held[1], false)
	var holderPID int
	if err := holder.QueryRow(r.ctx, "SELECT pg_backend_pid()").Scan(&holderPID); err != nil {
		r.t.Fatal(err)
	}
	pid, done := r.goTx(save)
	deadline := time.Now().Add(rollupRaceDeadline)
	for blocked := false; !blocked; {
		select {
		case err := <-done:
			r.t.Fatalf("the save finished without the lock of %s: %v", held[0], err)
		default:
		}
		if time.Now().After(deadline) {
			r.t.Fatal("the save never waited for", held[0])
		}
		if err := r.pool.QueryRow(r.ctx, "SELECT $1::int=ANY(pg_blocking_pids($2::int))", holderPID, pid).Scan(&blocked); err != nil {
			r.t.Fatal(err)
		}
		if !blocked {
			time.Sleep(20 * time.Millisecond)
		}
	}
	for _, f := range free {
		if _, err := r.pool.Exec(r.ctx, "SELECT id FROM "+r.object(f[0]).TableSQL()+" WHERE tenant_id=$1 AND id=$2 FOR UPDATE NOWAIT", r.p.Tenant, f[1]); err != nil {
			r.t.Fatalf("%s is locked before %s: %v", f[0], held[0], err)
		}
	}
	if err := holder.Rollback(r.ctx); err != nil {
		r.t.Fatal(err)
	}
	if err := r.awaitDone(done); err != nil {
		r.t.Fatal(err)
	}
}

func TestWorkflowMasterLockOrder(t *testing.T) {
	saveNote := func(r *rollupDB, id string, data map[string]any) func(context.Context, database) error {
		return func(ctx context.Context, db database) error {
			return update(BeginUnit(ctx), db, r.p, "Rd__c", id, data)
		}
	}
	note := map[string]any{"Note__c": "go"}
	t.Run("roll-up field", func(t *testing.T) {
		r, m := masterFixture(t)
		other := r.create("Rm__c", map[string]any{"Name": "other"})
		installUpdates(r.binDB, "Rd__c", []workflow.FieldUpdate{literal("five", "Amount__c", "5")}, updating("Five", "TRUE", "five"))
		id := r.detailRow("Rd__c", m, nil)
		r.lockRace([2]string{"Rm__c", m}, [][2]string{{"Rd__c", id}}, saveNote(r, id, note))
		for _, held := range []string{m, other} { // The old and the new master.
			r.lockRace([2]string{"Rm__c", held}, [][2]string{{"Rd__c", id}}, saveNote(r, id, map[string]any{"Master__c": other}))
			r.update("Rd__c", id, map[string]any{"Master__c": m})
		}
	})
	t.Run("master field", func(t *testing.T) {
		r := newRollupDB(t)
		r.masterDetail("Rm__c", "Rd__c", metadata.FieldInput{Object: "Rd__c", Name: "Key__c", Label: "Key", Type: "Text", Length: 20, ExternalID: true, Unique: true})
		r.masterStatus("Rm__c")
		m := r.create("Rm__c", map[string]any{"Name": "m"})
		installUpdates(r.binDB, "Rd__c", []workflow.FieldUpdate{onMaster(literal("seen", "Status__c", "seen"), "Master__c")}, updating("Seen", "TRUE", "seen"))
		id := r.detailRow("Rd__c", m, map[string]any{"Key__c": "k"})
		r.lockRace([2]string{"Rm__c", m}, [][2]string{{"Rd__c", id}}, saveNote(r, id, note))
		// An upsert locks the row it matches before it updates it.
		r.lockRace([2]string{"Rm__c", m}, [][2]string{{"Rd__c", id}}, func(ctx context.Context, db database) error {
			ctx = BeginUnit(ctx)
			tx := &Tx{db: &unitTx{Tx: db.(pgx.Tx), u: unit(ctx)}, principal: r.p, catalog: *r.p.Catalog}
			_, _, err := tx.UpsertBy(ctx, "Rd__c", "Key__c", "k", map[string]any{"Note__c": "go"}, nil)
			return err
		})
	})
	// The master's own rules, or an update of the master, can reach the
	// master's master: it is locked before both.
	for _, own := range []bool{true, false} {
		t.Run(map[bool]string{true: "master's rules", false: "master's roll-up field"}[own], func(t *testing.T) {
			r := newRollupDB(t)
			r.customObjects([]string{"Rg__c"}, nil)
			inputs := append([]metadata.FieldInput{{Object: "Rm__c", Name: "Top__c", Label: "Top", Type: "MasterDetail", ReferenceTo: "Rg__c"}}, detailInputs("Rm__c", "Rd__c", false)...)
			r.customObjects([]string{"Rm__c", "Rd__c"}, inputs)
			r.masterStatus("Rm__c")
			top := rollupInput("Rg__c", "Sizes__c", "Rm__c", "sum", "Size__c")
			top.Summary.ForeignKey = "Top__c"
			r.rollups(top, rollupInput("Rm__c", "Total__c", "Rd__c", "sum", "Amount__c"))
			g := r.create("Rg__c", map[string]any{"Name": "g"})
			m := r.create("Rm__c", map[string]any{"Name": "m", "Top__c": g})
			id := r.detailRow("Rd__c", m, nil)
			if own {
				installUpdates(r.binDB, "Rm__c", []workflow.FieldUpdate{computed("size", "Size__c", "Total__c")}, updating("Size", "TRUE", "size"))
			} else {
				installUpdates(r.binDB, "Rd__c", []workflow.FieldUpdate{onMaster(computed("size", "Size__c", "Amount__c"), "Master__c")}, updating("Size", "TRUE", "size"))
			}
			r.lockRace([2]string{"Rg__c", g}, [][2]string{{"Rd__c", id}, {"Rm__c", m}}, func(ctx context.Context, db database) error {
				ctx = BeginUnit(ctx)
				tx := &Tx{db: db.(pgx.Tx), principal: r.p, catalog: *r.p.Catalog}
				if err := tx.Update(ctx, "Rd__c", id, map[string]any{"Amount__c": json.Number("7")}); err != nil {
					return err
				}
				return tx.EndUnit(ctx)
			})
			if got := r.textOf("Rg__c", "Sizes__c", g); got != "7" {
				t.Fatal("the top roll-up is", got)
			}
		})
	}
}

// A reparent locks both masters' masters, then both masters, then the row.
func TestWorkflowReparentLockOrder(t *testing.T) {
	r, low, high := threeLevels(t)
	installUpdates(r.binDB, "Rm__c", []workflow.FieldUpdate{computed("size", "Size__c", "Total__c")}, updating("Size", "TRUE", "size"))
	m := r.create("Rm__c", map[string]any{"Name": "m", "Top__c": high})
	n := r.create("Rm__c", map[string]any{"Name": "n", "Top__c": low})
	id := r.detailRow("Rd__c", m, map[string]any{"Amount__c": json.Number("7")})
	first, second := min(m, n), max(m, n)
	order := [][2]string{{"Rg__c", low}, {"Rg__c", high}, {"Rm__c", first}, {"Rm__c", second}, {"Rd__c", id}}
	at, to := m, n
	for i, held := range order[:4] {
		r.lockRace(held, order[i+1:], func(ctx context.Context, db database) error {
			ctx = BeginUnit(ctx)
			tx := &Tx{db: db.(pgx.Tx), principal: r.p, catalog: *r.p.Catalog}
			if err := tx.Update(ctx, "Rd__c", id, map[string]any{"Master__c": to}); err != nil {
				return err
			}
			return tx.EndUnit(ctx)
		})
		at, to = to, at
	}
	if a, b := r.textOf("Rg__c", "Sizes__c", low), r.textOf("Rg__c", "Sizes__c", high); a != "0" || b != "7" {
		t.Fatal(a, b)
	}
}

// Deleting a junction's master m reaches the other master n. The tops of both
// are locked by id, as a save of the junction row locks them, whichever
// master is deleted.
func TestWorkflowDeleteLockOrder(t *testing.T) {
	r, low, high := threeLevels(t)
	r.customObjects([]string{"Rn__c", "Rj__c"}, []metadata.FieldInput{
		{Object: "Rn__c", Name: "Top__c", Label: "Top", Type: "MasterDetail", ReferenceTo: "Rg__c"},
		{Object: "Rn__c", Name: "Size__c", Label: "Size", Type: "Number", Precision: 18, Scale: 0},
		{Object: "Rj__c", Name: "M__c", Label: "M", Type: "MasterDetail", ReferenceTo: "Rm__c"},
		{Object: "Rj__c", Name: "N__c", Label: "N", Type: "MasterDetail", ReferenceTo: "Rn__c"},
	})
	top := rollupInput("Rg__c", "Sizesn__c", "Rn__c", "sum", "Size__c")
	top.Summary.ForeignKey = "Top__c"
	overM, overN := rollupInput("Rm__c", "Rows__c", "Rj__c", "count", ""), rollupInput("Rn__c", "Rows__c", "Rj__c", "count", "")
	overM.Summary.ForeignKey, overN.Summary.ForeignKey = "M__c", "N__c"
	r.rollups(top, overM, overN)
	installUpdates(r.binDB, "Rm__c", []workflow.FieldUpdate{computed("sizem", "Size__c", "Rows__c")}, updating("SizeM", "TRUE", "sizem"))
	installUpdates(r.binDB, "Rn__c", []workflow.FieldUpdate{computed("sizen", "Size__c", "Rows__c")}, updating("SizeN", "TRUE", "sizen"))
	m := r.create("Rm__c", map[string]any{"Name": "m", "Top__c": high})
	n := r.create("Rn__c", map[string]any{"Name": "n", "Top__c": low})
	j := r.create("Rj__c", map[string]any{"Name": "j", "M__c": m, "N__c": n})
	r.lockRace([2]string{"Rg__c", low}, [][2]string{{"Rg__c", high}, {"Rm__c", m}, {"Rn__c", n}, {"Rj__c", j}}, func(ctx context.Context, db database) error {
		ctx = BeginUnit(ctx)
		tx := &Tx{db: db.(pgx.Tx), principal: r.p, catalog: *r.p.Catalog}
		if err := tx.Delete(ctx, "Rm__c", m); err != nil {
			return err
		}
		return tx.EndUnit(ctx)
	})
	if r.live("Rm__c", m) || r.live("Rj__c", j) || r.textOf("Rn__c", "Rows__c", n) != "0" {
		t.Fatal("the delete is incomplete")
	}
}

// A record is locked after the masters above it, whatever the table names
// say, so two objects that share a master and its master agree on the order.
// Master saves drain the other way: the top one is saved once, at the end.
func TestWorkflowMasterLevels(t *testing.T) {
	r, g, _ := threeLevels(t)
	r.customObjects([]string{"Rj__c"}, []metadata.FieldInput{
		{Object: "Rj__c", Name: "M__c", Label: "M", Type: "MasterDetail", ReferenceTo: "Rm__c"},
		{Object: "Rj__c", Name: "G__c", Label: "G", Type: "MasterDetail", ReferenceTo: "Rg__c"},
	})
	overM, overG := rollupInput("Rm__c", "Rows__c", "Rj__c", "count", ""), rollupInput("Rg__c", "Rows__c", "Rj__c", "count", "")
	overM.Summary.ForeignKey, overG.Summary.ForeignKey = "M__c", "G__c"
	r.rollups(overM, overG)
	m := r.create("Rm__c", map[string]any{"Name": "m", "Top__c": g})
	// Table names are random: give them both orders.
	p := r.p
	for _, tables := range [][2]string{{"o_a", "o_b"}, {"o_b", "o_a"}} {
		snapshot := *r.p.Catalog
		snapshot.Objects = slices.Clone(snapshot.Objects)
		for i := range snapshot.Objects {
			switch snapshot.Objects[i].Name {
			case "Rm__c":
				snapshot.Objects[i].Table = tables[0]
			case "Rg__c":
				snapshot.Objects[i].Table = tables[1]
			}
		}
		p.Catalog = &snapshot
		refs, err := sortedMasters(p, map[string][]string{"Rm__c": {m}, "Rg__c": {g}})
		if err != nil || len(refs) != 2 || refs[0].ID != g {
			t.Fatal(tables, refs, err)
		}
	}
	installUpdates(r.binDB, "Rm__c", []workflow.FieldUpdate{computed("size", "Size__c", "Rows__c")}, updating("Size", "TRUE", "size"))
	t.Cleanup(resetSlotsForTest)
	saves := 0
	RegisterSlot(StageAfterTriggers, "Rg__c", func(_ context.Context, _ *Automation, row SlotRow) error {
		saves++
		if fmt.Sprint(row.New("Sizes__c")) != "1" {
			t.Error("saved before its details:", row.New("Sizes__c"))
		}
		return nil
	})
	if err := r.masterUnit(func(ctx context.Context, tx *Tx) error {
		_, err := tx.Create(ctx, "Rj__c", map[string]any{"Name": "j", "M__c": m, "G__c": g})
		return err
	}); err != nil || saves != 1 {
		t.Fatal(saves, err)
	}
}

// Rules that reach no master leave the save's locks as they were.
func TestWorkflowNoMasterLock(t *testing.T) {
	r, m := masterFixture(t)
	installUpdates(r.binDB, "Rd__c", []workflow.FieldUpdate{literal("day", "Day__c", "2030-01-01")}, updating("Day", "TRUE", "day"))
	id := r.detailRow("Rd__c", m, nil)
	r.do(func(db database) {
		rec := &lockRecorder{database: db}
		if err := update(r.ctx, rec, r.p, "Rd__c", id, map[string]any{"Note__c": "x"}); err != nil {
			t.Fatal(err)
		}
		for _, s := range rec.stmts {
			if strings.Contains(s.sql, "FOR NO KEY UPDATE") {
				t.Fatal("locked:", s.sql)
			}
		}
	})
}
