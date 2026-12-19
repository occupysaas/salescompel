package records

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"slices"

	"salescompel/internal/formula"
	"salescompel/internal/metadata"
	"salescompel/internal/validation"
)

type masterKey struct{ object, id string }
type queuedMaster struct {
	before map[string]any
	rows   []int
}
type MasterFailure struct {
	Object, ID string
	Err        error
	Rows       []int
}
type ChunkError struct{ Failures []MasterFailure }

func (e *ChunkError) Error() string {
	return fmt.Sprintf("master save failed for %d records", len(e.Failures))
}

// masterUpdateError marks a workflow action that failed in a master's own save,
// which fails the rows that caused it, as a validation rule of the master does.
type masterUpdateError struct{ err error }

func (e *masterUpdateError) Error() string { return e.err.Error() }
func (e *masterUpdateError) Unwrap() error { return e.err }

var errUndrainedUnit = problem(500, "UNKNOWN_EXCEPTION", "Record transaction has undrained master saves")

func MarkRow(ctx context.Context, row int) {
	if u := unit(ctx); u != nil {
		u.row = row
	}
}

func masterRow(ctx context.Context, db database, p Principal, r masterRef) (map[string]any, error) {
	row, err := hookRow(ctx, db, p, r.Object, r.ID, false)
	var api *APIError
	if errors.As(err, &api) && api.Code == "NOT_FOUND" {
		return nil, nil
	}
	return row, err
}

func rollupChanged(o Object, old, current map[string]any) bool {
	for _, f := range metadata.RollupsOn(o) {
		if !reflect.DeepEqual(old[f.Name], current[f.Name]) {
			return true
		}
	}
	return false
}

// The SQL writes only changed aggregates. Capture the full rule input before
// calculation, retaining the first snapshot even across later detail writes.
func calculateAndQueue(ctx context.Context, db database, p Principal, masters map[string][]string, detail string) error {
	u := unit(ctx)
	if u == nil || p.Load {
		return calculateMasters(ctx, db, p, masters, detail)
	}
	refs, err := sortedMasters(p, masters)
	if err != nil {
		return err
	}
	before := make(map[masterKey]map[string]any)
	for _, r := range refs {
		key := masterKey{r.Object.Name, r.ID}
		if _, queued := u.masters[key]; queued {
			continue
		}
		before[key], err = masterRow(ctx, db, p, r)
		if err != nil {
			return err
		}
	}
	changed := make(map[masterKey]bool)
	if err := calculateMasterRefs(ctx, db, p, refs, detail, changed); err != nil {
		return err
	}
	// A master queued by a master save belongs to the rows of that save.
	rows := u.savingRows
	if rows == nil {
		rows = []int{u.row}
	}
	for key := range changed {
		if u.masters == nil {
			u.masters = make(map[masterKey]queuedMaster)
		}
		entry, ok := u.masters[key]
		if !ok {
			entry.before = before[key]
		}
		for _, row := range rows {
			if !slices.Contains(entry.rows, row) {
				entry.rows = append(entry.rows, row)
			}
		}
		u.masters[key] = entry
	}
	return nil
}

// EndChunk saves every queued master whose roll-up changed. A master save can
// queue more masters (or change a saved master's roll-up again), so the drain
// repeats until a pass saves nothing; the save depth bounds the passes.
func (t *Tx) EndChunk(ctx context.Context) error {
	ctx = transactionContext(ctx, t.db)
	u := unit(ctx)
	if u == nil {
		return nil
	}
	saved := map[masterKey]map[string]any{}
	failed := map[masterKey]bool{}
	var failures []MasterFailure
	for pass := 0; ; pass++ {
		refs, err := t.queuedMasters(u, failed)
		if err != nil {
			return err
		}
		progressed := false
		for _, r := range refs {
			key := masterKey{r.Object.Name, r.ID}
			before, ok := saved[key]
			if !ok {
				before = u.masters[key].before
			}
			current, err := masterRow(ctx, t.db, t.principal, r)
			if err != nil {
				return err
			}
			if current == nil || !rollupChanged(r.Object, before, current) {
				continue
			}
			if pass == maxSaveDepth {
				return errUndrainedUnit
			}
			progressed = true
			saved[key] = current
			rows := slices.Clone(u.masters[key].rows)
			if err = t.saveMaster(ctx, r, before, current, rows); err != nil {
				// A failed workflow action, as a value the field refuses, may have aborted
				// the transaction: the chunk fails without saving more masters.
				var api *APIError
				var refused *masterUpdateError
				if errors.As(err, &refused) {
					if !errors.As(refused.err, &api) || api.Status >= 500 {
						return refused.err
					}
					return &ChunkError{append(failures, MasterFailure{r.Object.Name, r.ID, refused.err, rows})}
				}
				if !errors.As(err, &api) || api.Code != "FIELD_CUSTOM_VALIDATION_EXCEPTION" {
					return err
				}
				failed[key] = true
				failures = append(failures, MasterFailure{r.Object.Name, r.ID, err, rows})
			}
		}
		if !progressed {
			break
		}
	}
	if len(failures) > 0 {
		return &ChunkError{failures}
	}
	u.resetChunk()
	return nil
}

// queuedMasters lists the queued masters that have not failed, in lock order.
func (t *Tx) queuedMasters(u *saveContext, failed map[masterKey]bool) ([]masterRef, error) {
	masters := map[string][]string{}
	for key := range u.masters {
		if !failed[key] {
			addMaster(masters, key.object, key.id)
		}
	}
	return sortedMasters(t.principal, masters)
}

func (t *Tx) saveMaster(ctx context.Context, r masterRef, before, current map[string]any, rows []int) error {
	u := unit(ctx)
	leave, err := u.enter()
	if err != nil {
		return err
	}
	defer leave()
	outer := u.savingRows
	u.savingRows = rows
	defer func() { u.savingRows = outer }()
	s := newSaveState(t.db, t.principal, "update", r.Object.Name, r.ID, current, maskMasterSave)
	s.o, s.before = r.Object, before
	return runStageSequence(ctx, s, SaveStages, func(ctx context.Context, stage Stage) error {
		switch stage {
		case StageWorkflowRules:
			return s.runSaveStage(ctx, stage)
		case StageValidate:
			if !s.o.HasActiveValidationRules {
				return nil
			}
			result, err := validation.Enforce(ctx, s.db, s.p, s.object, []formula.WriteRow{{New: s.data, Old: s.before}})
			if err != nil {
				return err
			}
			return result[0]
		case StageSharing:
			return s.share(ctx)
		case StageRollups:
			return nil
		default:
			return s.runSlots(ctx, stage)
		}
	})
}

func (t *Tx) EndUnit(ctx context.Context) error {
	ctx = transactionContext(ctx, t.db)
	if err := t.EndChunk(ctx); err != nil {
		return err
	}
	if u := unit(ctx); u != nil {
		for _, check := range u.postCommitChecks {
			if err := check(); err != nil {
				return err
			}
		}
		u.postCommitChecks = nil
	}
	return nil
}
