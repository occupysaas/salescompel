package load

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/bundle"
	"salescompel/internal/contract"
	"salescompel/internal/metadata"
	"salescompel/internal/records"
)

const (
	phaseReferences = "references"
	referencesPass  = 2
)

// loadReferences runs the references phase (spec "Dependency order, cycles
// and polymorphic references"): pass 2 applies the lookups pass 1 deferred, one
// load-mode update per row that loaded, in chunks that commit their updates,
// counts and checkpoint together. A rerun resumes each step after its
// checkpoint; a completed phase isn't run again.
func (l *Loader) loadReferences(ctx context.Context) error {
	if l.run.Done(phaseReferences) {
		return nil
	}
	if err := l.resolveActor(ctx); err != nil {
		return err
	}
	cat, plan, err := l.buildPlan(ctx)
	if err != nil {
		return err
	}
	for _, step := range plan.Records {
		file := objectFile(l.in, step.Object)
		if file == nil || len(step.Deferred) == 0 {
			continue
		}
		if err := l.referenceObject(ctx, cat, step, file); err != nil {
			return fmt.Errorf("references %s: %w", step.Object, err)
		}
	}
	return withTenant(ctx, l.db, l.run.Tenant, func(tx pgx.Tx) error {
		return l.run.CompletePhase(ctx, tx, phaseReferences)
	})
}

// refLoad is one references step in progress.
type refLoad struct {
	personCol  int
	l          *Loader
	object     string
	cols       []Column
	idCol      int
	checkpoint int64
	counts     StepCounts
}

func (l *Loader) referenceObject(ctx context.Context, cat metadata.Snapshot, step Step, file *bundle.ObjectFile) error {
	checkpoint, counts, done, _, err := l.readStepAt(ctx, phaseReferences, referencesPass, step.Object)
	if err != nil || done {
		return err
	}
	o, err := cat.Object(step.Object)
	if err != nil {
		return err
	}
	header, problems := file.Header()
	if err := problemError(problems); err != nil {
		return err
	}
	rl := &refLoad{l: l, object: o.Name, idCol: -1, checkpoint: checkpoint, counts: counts}
	rl.personCol = colIndex(header, "IsPersonAccount")
	deferred := map[string]bool{}
	for _, d := range step.Deferred {
		deferred[d] = true
	}
	for i, h := range header {
		name := strings.TrimSpace(h)
		if strings.EqualFold(name, "Id") {
			rl.idCol = i
		}
		for _, f := range o.Fields {
			if deferred[f.Name] && strings.EqualFold(f.Name, name) && records.LoadUpdateable(o.Name, f) {
				rl.cols = append(rl.cols, Column{i, f})
			}
		}
	}
	return l.streamChunks(file, rl.checkpoint, func(rows []sourceRow, final bool) error { return rl.commit(ctx, rows, final) })
}

func (rl *refLoad) commit(ctx context.Context, rows []sourceRow, final bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	l := rl.l
	ids := l.idMap()
	checkpoint := rl.checkpoint
	if len(rows) > 0 {
		checkpoint = rows[len(rows)-1].n
	}
	var counts StepCounts
	err := l.records.Within(ctx, l.principal(), func(tx pgx.Tx, ops *records.Tx) error {
		counts = rl.counts.clone()
		outs := make([]Outcome, 0)
		b := &rowBuilder{tx: tx, ids: ids}
		for _, r := range rows {
			o, warns, err := rl.row(ctx, tx, ops, b, r)
			if err != nil {
				return fmt.Errorf("row %d: %w", r.n, err)
			}
			counts.add(o, warns)
			// A failed pass-2 update replaces the row's pass-1 updated or
			// restored outcome (same row_no) so it shows as failed, as in a
			// full load. The outcome and the checkpoint commit together, so
			// a resume never meets the row again; update counts come from
			// the step counts, not from row_outcomes.
			if o.Kind == kindFailed {
				outs = append(outs, o)
			}
		}
		counts.addDerived(ops.DeferredTouches())
		counts.InputRows = checkpoint
		return l.saveStepAt(ctx, tx, phaseReferences, referencesPass, rl.object, checkpoint, counts, final, outs)
	})
	if err != nil {
		ids.Reset()
		return err
	}
	rl.counts, rl.checkpoint = counts, checkpoint
	if len(rows) > 0 && l.opts.Progress != nil {
		fmt.Fprintf(l.opts.Progress, "references %s pass %d: %d rows committed\n", rl.object, referencesPass, checkpoint)
	}
	return nil
}

// row sets one loaded row's deferred lookups. Every row gets a kind, so the
// pass's counts add up to its input rows: loaded (set, or nothing to set),
// already loaded (an earlier run's row, left alone), or skipped not-loaded
// (pass 1 failed or skipped it, and reports why). An unresolved lookup
// is counted and left null, clearing any previous value in a delta.
func (rl *refLoad) row(ctx context.Context, tx pgx.Tx, ops *records.Tx, b *rowBuilder, r sourceRow) (Outcome, []warning, error) {
	source := strings.TrimSpace(cell(r.cells, rl.idCol))
	out := Outcome{Row: r.n, SourceID: source}
	out.Kind, out.Code = kindSkipped, codeNotLoaded
	key, ok := mapKey(source)
	if !ok {
		return out, nil, nil
	}
	delta := rl.l.isDelta()
	lookup := b.ids.LookupRun
	if delta {
		lookup = b.ids.atRow(r.n).LookupTouched
	}
	target, found, err := lookup(ctx, tx, key, rl.object)
	if err != nil {
		return out, nil, err
	}
	if !found {
		// Loaded by an earlier run (or an alias of an existing record):
		// already loaded, and never updated.
		if _, _, known, err := b.ids.Lookup(ctx, tx, key); err != nil || known {
			out.Kind, out.Code = kindAlready, ""
			return out, nil, err
		}
		return out, nil, nil
	}
	out.Kind, out.Code = kindLoaded, ""
	if rl.object == "Contact" && personRow(r.cells, rl.personCol) {
		out.Kind = kindAlready
		return out, nil, nil
	}
	data := map[string]any{}
	var warns []warning
	for _, c := range rl.cols {
		// An insert starts null, but a delta can replace an existing link.
		if delta {
			data[c.Field.Name] = nil
		}
		v := cell(r.cells, c.Index)
		if v == "" {
			continue
		}
		id, ok, err := b.resolve(ctx, c.Field, v)
		if err != nil {
			return out, nil, err
		}
		if !ok {
			warns = append(warns, warning{codeUnresolved, c.Field.Name})
			continue
		}
		data[c.Field.Name] = id
	}
	if len(data) == 0 {
		return out, warns, nil
	}
	if _, err = tx.Exec(ctx, "SAVEPOINT load_row"); err != nil {
		return out, nil, err
	}
	err = ops.Update(ctx, rl.object, target, data)
	if err == nil {
		if err := touchWritten(ctx, tx, b.ids, ops, target); err != nil {
			return out, nil, err
		}
		if _, err = tx.Exec(ctx, "RELEASE SAVEPOINT load_row"); err != nil {
			return out, nil, err
		}
		out.Kind = kindLoaded
		return out, warns, nil
	}
	if re := rollbackRow(ctx, tx); re != nil {
		return out, nil, errors.Join(err, re)
	}
	var api *contract.APIError
	if errors.As(err, &api) && api.Status < 500 {
		out.Kind, out.Code, out.Fields = kindFailed, api.Code, api.Fields
		return out, nil, nil
	}
	return out, nil, err
}
