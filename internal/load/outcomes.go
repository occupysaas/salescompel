package load

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/bundle"
	"salescompel/internal/records"
)

// Outcome kinds.
const (
	kindLoaded    = "loaded"
	kindUpdated   = "updated"
	kindUnchanged = "unchanged"
	kindRestored  = "restored"
	kindDeleted   = "deleted"
	kindAlready   = "already-loaded"
	kindSkipped   = "skipped"
	kindFailed    = "failed"
)

// Load warning codes this phase adds to the shared list (constraints,
// "Codes"). owner-no-read is the load-mode owner relaxation's warning.
const (
	codeIDRemapped           = "id-remapped"
	codePrefixNotAdopted     = "prefix-not-adopted"
	codeUnresolved           = "reference-unresolved"
	codeIDColumnMissing      = "id-column-missing"
	codeSourceDeleted        = "source-deleted"
	codeOwnerNoRead          = "owner-no-read"
	codeConflictKept         = "delta-conflict-kept"
	codeConflictOverwritten  = "delta-conflict-overwritten"
	codeDeleteNotLoaded      = "delete-not-loaded"
	codeDeleteAlreadyDeleted = "delete-already-deleted"
	codeMaybeDeleted         = "delta-maybe-deleted"
	codeDeletionsIncomplete  = "delta-deletions-incomplete"
	codeDeleteInvalidTarget  = "delta-delete-invalid-target"
	codeUserNotUpdated       = "delta-user-not-updated"
)

// firstRowsKept is how many row numbers a warning lists.
const firstRowsKept = 5

// Outcome is what happened to one input row. Failures and skips feed the
// error report. Updates and restores identify rows for the references pass.
type Outcome struct {
	Row                  int64
	SourceID, Kind, Code string
	Fields               []string
	TargetID             string
	EditedAt             *time.Time
}

// StepCounts is a records step's tally, stored as sc_load.steps.counts and
// read by the load report. Skipped and Failed are by code, Remapped by
// reason, Unresolved and Deferred by field, Warnings by code. FirstRows
// keeps the first five row numbers per "code:detail" key
// (id-remapped:<reason>, reference-unresolved:<field>, owner-no-read).
// IgnoredColumns names stored fields whose input column a load-mode insert
// can't take (auto-numbers and the like), reported as
// computed-value-dropped. Derived lists the parents whose derived values wait for the derived
// phase.
type StepCounts struct {
	InputRows        int64              `json:"inputRows"`
	Loaded           int64              `json:"loaded"`
	Updated          int64              `json:"updated,omitempty"`
	Unchanged        int64              `json:"unchanged,omitempty"`
	Restored         int64              `json:"restored,omitempty"`
	Deleted          int64              `json:"deleted,omitempty"`
	Already          int64              `json:"alreadyLoaded"`
	Skipped          map[string]int64   `json:"skipped"`
	Failed           map[string]int64   `json:"failed"`
	Remapped         map[string]int64   `json:"remapped"`
	Unresolved       map[string]int64   `json:"unresolved"`
	Deferred         map[string]int64   `json:"deferred"`
	Warnings         map[string]int64   `json:"warnings"`
	FirstRows        map[string][]int64 `json:"firstRows"`
	PrefixNotAdopted string             `json:"prefixNotAdopted,omitempty"`
	IgnoredColumns   []string           `json:"ignoredColumns"`
	Derived          []DerivedParent    `json:"derived"`

	PendingCascades int64                `json:"pendingCascades,omitempty"`
	DeletionGaps    []bundle.DeletionGap `json:"deletionGaps,omitempty"`
}

// DerivedParent is a parent whose derived values the derived phase
// recomputes.
type DerivedParent struct {
	Object string `json:"object"`
	ID     string `json:"id"`
}

func newStepCounts() StepCounts {
	return StepCounts{Skipped: map[string]int64{}, Failed: map[string]int64{}, Remapped: map[string]int64{},
		Unresolved: map[string]int64{}, Deferred: map[string]int64{}, Warnings: map[string]int64{},
		FirstRows: map[string][]int64{}, Derived: []DerivedParent{}, IgnoredColumns: []string{}}
}

// ensure fills the maps a stored step left out.
func (c *StepCounts) ensure() {
	for _, m := range []*map[string]int64{&c.Skipped, &c.Failed, &c.Remapped, &c.Unresolved, &c.Deferred, &c.Warnings} {
		if *m == nil {
			*m = map[string]int64{}
		}
	}
	if c.FirstRows == nil {
		c.FirstRows = map[string][]int64{}
	}
	if c.Derived == nil {
		c.Derived = []DerivedParent{}
	}
	if c.IgnoredColumns == nil {
		c.IgnoredColumns = []string{}
	}
}

// clone is a deep copy, so a rolled-back chunk can't leave its counts.
func (c StepCounts) clone() StepCounts {
	out := c
	cp := func(m map[string]int64) map[string]int64 {
		n := make(map[string]int64, len(m))
		for k, v := range m {
			n[k] = v
		}
		return n
	}
	out.Skipped, out.Failed, out.Remapped = cp(c.Skipped), cp(c.Failed), cp(c.Remapped)
	out.Unresolved, out.Deferred, out.Warnings = cp(c.Unresolved), cp(c.Deferred), cp(c.Warnings)
	out.FirstRows = make(map[string][]int64, len(c.FirstRows))
	for k, v := range c.FirstRows {
		out.FirstRows[k] = append([]int64(nil), v...)
	}
	out.Derived = append([]DerivedParent{}, c.Derived...)
	out.IgnoredColumns = append([]string{}, c.IgnoredColumns...)
	out.DeletionGaps = append([]bundle.DeletionGap(nil), c.DeletionGaps...)
	return out
}

func (c *StepCounts) firstRow(key string, row int64) {
	if len(c.FirstRows[key]) < firstRowsKept {
		c.FirstRows[key] = append(c.FirstRows[key], row)
	}
}

// warning counts a row-level warning (a loaded row).
type warning struct{ code, detail string }

// add counts o and its warnings.
func (c *StepCounts) add(o Outcome, warns []warning) {
	switch o.Kind {
	case kindLoaded:
		c.Loaded++
	case kindUpdated:
		c.Updated++
	case kindDeleted:
		c.Deleted++
	case kindPendingCascade:
		c.PendingCascades++
	case kindUnchanged:
		c.Unchanged++
	case kindRestored:
		c.Restored++
	case kindAlready:
		c.Already++
	case kindSkipped:
		c.Skipped[o.Code]++
	case kindFailed:
		c.Failed[o.Code]++
	}
	if o.Code == codeConflictOverwritten {
		c.Warnings[o.Code]++
		c.firstRow(o.Code, o.Row)
	}
	personWarned := false
	for _, w := range warns {
		if w.code == codeDiffers {
			c.firstRow(w.code+":"+w.detail, o.Row)
			if personWarned {
				continue
			}
			personWarned = true
		}
		switch w.code {
		case codeIDRemapped:
			c.Remapped[w.detail]++
			c.firstRow(codeIDRemapped+":"+w.detail, o.Row)
		case codeUnresolved:
			c.Unresolved[w.detail]++
			c.firstRow(codeUnresolved+":"+w.detail, o.Row)
		case "deferred":
			c.Deferred[w.detail]++
		default:
			c.Warnings[w.code]++
			c.firstRow(w.code, o.Row)
		}
	}
}

// addDerived merges touches, each parent once.
func (c *StepCounts) addDerived(touches []records.DerivedTouch) {
	seen := make(map[DerivedParent]bool, len(c.Derived))
	for _, d := range c.Derived {
		seen[d] = true
	}
	for _, t := range touches {
		d := DerivedParent{t.Object, t.ID}
		if !seen[d] {
			seen[d] = true
			c.Derived = append(c.Derived, d)
		}
	}
}

// readStep is the records step for object: its checkpoint and counts, and
// whether it is done. A step not started has checkpoint 0 and found false.
func (l *Loader) readStep(ctx context.Context, object string) (checkpoint int64, counts StepCounts, done, found bool, err error) {
	return l.readStepAt(ctx, "records", 1, object)
}

// readStepAt is readStep for any phase and pass.
func (l *Loader) readStepAt(ctx context.Context, phase string, pass int, object string) (checkpoint int64, counts StepCounts, done, found bool, err error) {
	counts = newStepCounts()
	err = withTenant(ctx, l.db, l.run.Tenant, func(tx pgx.Tx) error {
		var raw []byte
		e := tx.QueryRow(ctx, "SELECT checkpoint,counts,done FROM sc_load.steps WHERE tenant_id=$1 AND run_id=$2 AND phase=$4 AND object=$3 AND pass=$5",
			l.run.Tenant, l.run.ID, object, phase, pass).Scan(&checkpoint, &raw, &done)
		if errors.Is(e, pgx.ErrNoRows) {
			return nil
		}
		if e != nil {
			return e
		}
		found = true
		return json.Unmarshal(raw, &counts)
	})
	counts.ensure()
	return checkpoint, counts, done, found, err
}

// saveStep writes the step's checkpoint, counts and row outcomes in the chunk's transaction.
func (l *Loader) saveStep(ctx context.Context, tx pgx.Tx, object string, checkpoint int64, counts StepCounts, done bool, outs []Outcome) error {
	return l.saveStepAt(ctx, tx, "records", 1, object, checkpoint, counts, done, outs)
}

// saveStepAt is saveStep for any phase and pass.
func (l *Loader) saveStepAt(ctx context.Context, tx pgx.Tx, phase string, pass int, object string, checkpoint int64, counts StepCounts, done bool, outs []Outcome) error {
	raw, err := json.Marshal(counts)
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO sc_load.steps(run_id,tenant_id,phase,object,pass,checkpoint,counts,done) VALUES($1,$2,$7,$3,$8,$4,$5,$6)
		ON CONFLICT(run_id,phase,object,pass) DO UPDATE SET checkpoint=excluded.checkpoint,counts=excluded.counts,done=excluded.done`,
		l.run.ID, l.run.Tenant, object, checkpoint, raw, done, phase, pass); err != nil {
		return err
	}
	for _, o := range outs {
		switch o.Kind {
		case kindFailed, kindSkipped, kindUpdated, kindRestored, kindDeleted, kindPendingCascade:
		default:
			continue
		}
		var source any
		if id, ok := normalizeID(o.SourceID); ok {
			source = id
		}
		if _, err = tx.Exec(ctx, `INSERT INTO sc_load.row_outcomes(run_id,tenant_id,object,row_no,source_id,outcome,code,fields,target_id,edited_at)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8,NULLIF($9,''),$10)
			ON CONFLICT(run_id,object,row_no) DO UPDATE SET source_id=excluded.source_id,outcome=excluded.outcome,
			code=excluded.code,fields=excluded.fields,target_id=excluded.target_id,edited_at=excluded.edited_at`,
			l.run.ID, l.run.Tenant, object, o.Row, source, o.Kind, o.Code, o.Fields, o.TargetID, o.EditedAt); err != nil {
			return err
		}
	}
	return nil
}

// RowOutcome is a failed or skipped input row persisted by the loader.
type RowOutcome struct {
	Row                     int64
	SourceID, Outcome, Code string
	Fields                  []string
}

// EachOutcome visits failed and skipped rows for reconciliation in source row order.
func EachOutcome(ctx context.Context, tx pgx.Tx, runIDs []string, object string, fn func(RowOutcome) error) error {
	rows, err := tx.Query(ctx, `SELECT row_no,COALESCE(source_id,''),outcome,code,fields
 FROM sc_load.row_outcomes WHERE run_id=ANY($1) AND object=$2 AND outcome IN ('failed','skipped') ORDER BY row_no,run_id`, runIDs, object)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var o RowOutcome
		if err := rows.Scan(&o.Row, &o.SourceID, &o.Outcome, &o.Code, &o.Fields); err != nil {
			return err
		}
		if err := fn(o); err != nil {
			return err
		}
	}
	return rows.Err()
}
