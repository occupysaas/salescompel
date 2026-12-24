package load

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/bundle"
	"salescompel/internal/contract"
	"salescompel/internal/metadata"
	"salescompel/internal/records"
)

const phaseDeletions = "deletions"

func (l *Loader) loadDeletions(ctx context.Context) error {
	if l.run.Done(phaseDeletions) {
		return nil
	}
	if l.isDelta() {
		if err := l.resolveActor(ctx); err != nil {
			return err
		}
		if err := l.deleteListed(ctx); err != nil {
			return err
		}
		if err := l.deletionWarnings(ctx); err != nil {
			return err
		}
	}
	return withTenant(ctx, l.db, l.run.Tenant, func(tx pgx.Tx) error {
		return l.run.CompletePhase(ctx, tx, phaseDeletions)
	})
}

func (l *Loader) deleteListed(ctx context.Context) error {
	if len(l.in.Deleted) == 0 {
		return nil
	}
	cat, err := l.loadCatalog(ctx)
	if err != nil {
		return err
	}
	// A deletion-only object need not have a data file.
	files := map[string]*bundle.ObjectFile{}
	for name, file := range l.in.Deleted {
		if o, err := cat.Object(name); err == nil {
			name = o.Name
		}
		files[name] = file
	}
	names := slices.Sorted(maps.Keys(files))
	plan, err := BuildPlan(cat, names)
	if err != nil {
		return err
	}
	var order []string
	for _, s := range plan.Records {
		order = append(order, s.Object)
	}
	order = append(order, plan.Files...)
	// Still account for unmapped rows of objects outside the records and files plans.
	for _, name := range names {
		if !slices.Contains(order, name) {
			order = append(order, name)
		}
	}
	var steps []*deleteStep
	for _, name := range slices.Backward(order) {
		o, err := cat.Object(name)
		if err != nil {
			o = metadata.Object{Name: name}
		}
		s := &deleteStep{l: l, object: o, children: cascadeTables(cat, name)}
		if err := s.stream(ctx, files); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		if s.counts.PendingCascades > 0 {
			steps = append(steps, s)
		}
	}
	// Resolve a listed cascade only after its root had the chance to take it.
	for _, s := range slices.Backward(steps) {
		if err := s.finishCascades(ctx); err != nil {
			return err
		}
	}
	return nil
}

type deleteStep struct {
	l          *Loader
	object     metadata.Object
	counts     StepCounts
	checkpoint int64
	parentIDs  map[string]bool
	parentCols []string
	children   string
}

func (s *deleteStep) stream(ctx context.Context, files map[string]*bundle.ObjectFile) error {
	l, name := s.l, s.object.Name
	var done bool
	var err error
	s.checkpoint, s.counts, done, _, err = l.readStepAt(ctx, phaseDeletions, 1, name)
	if err != nil || done {
		return err
	}
	if err := s.cascadeParents(ctx, files); err != nil {
		return err
	}
	file := files[name]
	header, problems := file.Header()
	if err := problemError(problems); err != nil {
		return err
	}
	col := colIndex(header, "Id")
	defer func() { s.parentIDs = nil }()
	return l.streamChunks(file, s.checkpoint, func(rows []sourceRow, final bool) error {
		outs := make([]Outcome, len(rows))
		for i, r := range rows {
			// Data outcomes use positive row numbers. Negate the deletion file's
			// one-based row so both files can report the same object in one run.
			outs[i].Row = -r.n
			if col < 0 {
				outs[i].Kind, outs[i].Code = kindSkipped, codeIDColumnMissing
			} else if id, ok := mapKey(strings.TrimSpace(cell(r.cells, col))); ok {
				outs[i].SourceID = id
			} else {
				outs[i].Kind, outs[i].Code, outs[i].Fields = kindFailed, "MALFORMED_ID", []string{"Id"}
			}
		}
		if len(rows) > 0 {
			s.checkpoint = rows[len(rows)-1].n
		}
		s.counts.InputRows = s.checkpoint
		if err := s.commit(ctx, outs, final, false); err != nil {
			return err
		}
		if len(rows) > 0 {
			l.committed("deletions", name, fmt.Sprintf("deletions %s: %d rows committed\n", name, s.checkpoint))
		}
		return nil
	})
}

func (s *deleteStep) commit(ctx context.Context, outs []Outcome, final, resolve bool) error {
	l, name := s.l, s.object.Name
	if err := ctx.Err(); err != nil {
		return err
	}
	return l.records.Within(ctx, l.principal(), func(tx pgx.Tx, ops *records.Tx) error {
		var retry deltaShape
		if l.delta.Rerun && !resolve && len(outs) > 0 {
			if err := retry.loadKept(ctx, tx, l, name, outs[len(outs)-1].Row-1, outs[0].Row); err != nil {
				return err
			}
		}
		for i := range outs {
			out := &outs[i]
			if retry.kept != nil && !retry.kept[out.Row] {
				out.Kind = kindUnchanged
			}
			if out.Kind == "" {
				if err := s.deleteRow(ctx, tx, ops, out, resolve); err != nil {
					return fmt.Errorf("%s row %d: %w", name, -out.Row, err)
				}
			}
			s.counts.add(*out, nil)
		}
		if resolve {
			s.counts.PendingCascades -= int64(len(outs))
		}
		s.counts.addDerived(ops.DeferredTouches())
		return l.saveStepAt(ctx, tx, phaseDeletions, 1, name, s.checkpoint, s.counts, final && s.counts.PendingCascades == 0, outs)
	})
}

func (s *deleteStep) deleteRow(ctx context.Context, tx pgx.Tx, ops *records.Tx, out *Outcome, resolve bool) error {
	l, o := s.l, s.object
	ids := l.idMap()
	target, object, alias, found, err := ids.LookupKind(ctx, tx, out.SourceID)
	if err != nil {
		return err
	}
	out.Kind = kindSkipped
	if !found || alias {
		out.Code = codeDeleteNotLoaded
		return nil
	}
	if object != o.Name || o.Table == "" || !metadata.Recyclable(o) {
		out.Kind, out.Code, out.Fields = kindFailed, codeDeleteInvalidTarget, []string{"Id"}
		return nil
	}
	var st records.Stamps
	err = tx.QueryRow(ctx, "SELECT system_modstamp FROM "+o.TableSQL()+" WHERE tenant_id=$1 AND id=$2 FOR NO KEY UPDATE", l.run.Tenant, target).Scan(&st.System)
	if errors.Is(err, pgx.ErrNoRows) {
		out.Code = codeDeleteAlreadyDeleted
		return nil
	}
	if err != nil {
		return err
	}
	written, known, err := ids.WrittenAt(ctx, tx, out.SourceID)
	if err != nil {
		return err
	}
	if changedSince(st, written, known) {
		out.TargetID, out.EditedAt = target, &st.System
		out.Fields = []string{"IsDeleted"}
		if l.opts.OnConflict != "overwrite" {
			out.Code = codeConflictKept
			return nil
		}
		out.Code = codeConflictOverwritten
	} else if !resolve && len(s.parentIDs) > 0 {
		pending, err := s.listedParent(ctx, tx, target)
		if err != nil {
			return err
		}
		if pending {
			out.Kind = kindPendingCascade
			return nil
		}
	}
	if _, err := tx.Exec(ctx, "SAVEPOINT load_row"); err != nil {
		return err
	}
	ops.TakeStamped() // only this delete's rows from here on
	err = ops.Delete(ctx, o.Name, target)
	if err != nil {
		if re := rollbackRow(ctx, tx); re != nil {
			return errors.Join(err, re)
		}
		var api *contract.APIError
		if errors.As(err, &api) && api.Status < 500 {
			out.Kind, out.Code, out.Fields = kindFailed, api.Code, api.Fields
			return nil
		}
		return err
	}
	stamps := ops.TakeStamped()
	before := make(map[string]time.Time, len(stamps))
	for _, moved := range stamps {
		before[moved.ID] = moved.Before
	}
	if err := s.checkCascade(ctx, tx, target, before, out); err != nil {
		return err
	}
	if out.Code == codeConflictKept {
		// The parent's own stamp is the one we read before the cascade.
		out.TargetID = target
		if out.EditedAt == nil {
			out.EditedAt = &st.System
		}
		// The rolled-back delete's DeferredTouches still reach the step counts;
		// the derived phase may recompute a parent needlessly, which is idempotent.
		return rollbackRow(ctx, tx)
	}
	// Cascaded children and cleared links follow unless a SalesCompel edit
	// had already moved them.
	if err := ids.TouchClean(ctx, tx, stamps); err != nil {
		return err
	}
	if err := ids.Touch(ctx, tx, target); err != nil {
		return err
	}
	out.Kind = kindDeleted
	_, err = tx.Exec(ctx, "RELEASE SAVEPOINT load_row")
	return err
}

// Warnings share the object's deletion step, even if the source could not
// supply a deletion file. Replace the gap count on resume instead of adding.
func (l *Loader) deletionWarnings(ctx context.Context) error {
	d := l.in.Manifest.Delta
	cat, err := l.loadCatalog(ctx)
	if err != nil {
		return err
	}
	gaps := map[string][]bundle.DeletionGap{}
	for _, name := range d.FullObjects {
		gaps[name] = nil
	}
	for _, g := range d.DeletionGaps {
		gaps[g.Object] = append(gaps[g.Object], g)
	}
	for _, name := range slices.Sorted(maps.Keys(gaps)) {
		checkpoint, c, _, _, err := l.readStepAt(ctx, phaseDeletions, 1, name)
		if err != nil {
			return err
		}
		if len(gaps[name]) > 0 {
			c.Warnings[codeDeletionsIncomplete] = 1
			c.DeletionGaps = gaps[name]
		}
		var missing []Outcome
		if slices.Contains(d.FullObjects, name) && c.Warnings[codeMaybeDeleted] == 0 {
			o, oerr := cat.Object(name)
			if oerr != nil || o.Table == "" {
				o = metadata.Object{Name: name}
			}
			missing, err = l.missingFromCopy(ctx, o, checkpoint)
			if err != nil {
				return err
			}
			// List their IDs with the skipped outcomes, but these missing
			// records are warnings and do not count as deletion input rows.
			if len(missing) > 0 {
				c.Warnings[codeMaybeDeleted] = int64(len(missing))
			}
		}
		if err := withTenant(ctx, l.db, l.run.Tenant, func(tx pgx.Tx) error {
			return l.saveStepAt(ctx, tx, phaseDeletions, 1, name, checkpoint, c, true, missing)
		}); err != nil {
			return err
		}
	}
	return nil
}

// missingFromCopy lists mapped records that are still live in the tenant but
// absent from a full copy. id_map rows outlive a delete, so records already in
// the bin or purged must not count, or every later delta would exit 4.
func (l *Loader) missingFromCopy(ctx context.Context, o metadata.Object, checkpoint int64) ([]Outcome, error) {
	name := o.Name
	if o.Table == "" {
		return nil, nil
	}
	var present []string
	if file := objectFile(l.in, name); file != nil {
		if err := eachRow(file, func(_ int, row map[string]string) error {
			if id, ok := mapKey(strings.TrimSpace(row["id"])); ok {
				present = append(present, id)
			}
			return ctx.Err()
		}); err != nil {
			return nil, err
		}
	}
	var missing []Outcome
	err := withTenant(ctx, l.db, l.run.Tenant, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT source_id FROM sc_load.id_map
			WHERE tenant_id=$1 AND source_org=$2 AND object=$3
			AND NOT EXISTS(SELECT FROM unnest($4::text[]) id WHERE id=source_id::text)
			AND EXISTS(SELECT FROM `+o.TableSQL()+` t WHERE t.tenant_id=$1 AND t.id=target_id)
			ORDER BY source_id`, l.run.Tenant, l.run.SourceOrg, name, present)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				return err
			}
			// Synthetic rows follow the last deletion row, still below zero.
			missing = append(missing, Outcome{Row: -checkpoint - int64(len(missing)) - 1, SourceID: id, Kind: kindSkipped, Code: codeMaybeDeleted})
		}
		return rows.Err()
	})
	return missing, err
}
