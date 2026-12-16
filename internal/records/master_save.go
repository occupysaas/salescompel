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
	for key := range changed {
		if u.masters == nil {
			u.masters = make(map[masterKey]queuedMaster)
		}
		entry, ok := u.masters[key]
		if !ok {
			entry.before = before[key]
		}
		if !slices.Contains(entry.rows, u.row) {
			entry.rows = append(entry.rows, u.row)
		}
		u.masters[key] = entry
	}
	return nil
}

func (t *Tx) EndChunk(ctx context.Context) error {
	ctx = transactionContext(ctx, t.db)
	u := unit(ctx)
	if u == nil {
		return nil
	}
	masters := map[string][]string{}
	for key := range u.masters {
		addMaster(masters, key.object, key.id)
	}
	refs, err := sortedMasters(t.principal, masters)
	if err != nil {
		return err
	}
	var failures []MasterFailure
	for _, r := range refs {
		entry := u.masters[masterKey{r.Object.Name, r.ID}]
		current, err := masterRow(ctx, t.db, t.principal, r)
		if err != nil {
			return err
		}
		if current == nil || !rollupChanged(r.Object, entry.before, current) {
			continue
		}
		if err = t.saveMaster(ctx, r, entry.before, current); err != nil {
			var api *APIError
			if !errors.As(err, &api) || api.Code != "FIELD_CUSTOM_VALIDATION_EXCEPTION" {
				return err
			}
			failures = append(failures, MasterFailure{r.Object.Name, r.ID, err, entry.rows})
		}
	}
	if len(failures) > 0 {
		return &ChunkError{failures}
	}
	u.resetChunk()
	return nil
}

func (t *Tx) saveMaster(ctx context.Context, r masterRef, before, current map[string]any) error {
	leave, err := unit(ctx).enter()
	if err != nil {
		return err
	}
	defer leave()
	s := newSaveState(t.db, t.principal, "update", r.Object.Name, r.ID, current, maskMasterSave)
	s.o, s.before = r.Object, before
	return runStageSequence(ctx, s, SaveStages, func(ctx context.Context, stage Stage) error {
		switch stage {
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
