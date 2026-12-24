package load

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/bulk"
	"salescompel/internal/bundle"
	"salescompel/internal/contract"
	"salescompel/internal/metadata"
	"salescompel/internal/records"
)

// defaultChunk is the rows per chunk transaction (constraints, "Defaults").
const defaultChunk = 200

func (l *Loader) chunkSize() int {
	if l.opts.Chunk > 0 {
		return l.opts.Chunk
	}
	return defaultChunk
}

// loadRecords runs the records phase (spec "Run lifecycle and resume"):
// each plan step's rows, in chunks that commit their records, ID map rows,
// outcomes and the step's checkpoint together. A rerun resumes each step
// after its checkpoint; a completed phase isn't run again.
func (l *Loader) loadRecords(ctx context.Context) error {
	if l.run.Done("records") {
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
		if file == nil {
			continue
		}
		if err := l.loadObject(ctx, &cat, plan, step, file); err != nil {
			return fmt.Errorf("records %s: %w", step.Object, err)
		}
	}
	return withTenant(ctx, l.db, l.run.Tenant, func(tx pgx.Tx) error {
		return l.run.CompletePhase(ctx, tx, "records")
	})
}

// buildPlan is the catalog and the load order for the input's objects.
func (l *Loader) buildPlan(ctx context.Context) (metadata.Snapshot, Plan, error) {
	cat, err := l.loadCatalog(ctx)
	if err != nil {
		return cat, Plan{}, err
	}
	names := make([]string, 0, len(l.in.Objects))
	for name := range l.in.Objects {
		names = append(names, name)
	}
	sort.Strings(names)
	plan, err := BuildPlan(cat, names)
	return cat, plan, err
}

// streamChunks reads file's rows after checkpoint and hands them to commit
// in chunks of the chunk size, then the remainder with final set. A row
// problem stops it before the final commit, so the step never looks done.
func (l *Loader) streamChunks(file *bundle.ObjectFile, checkpoint int64, commit func(rows []sourceRow, final bool) error) error {
	return streamChunksOf(l.chunkSize(), file, checkpoint, commit)
}

// streamChunksOf is streamChunks with an explicit chunk size.
func streamChunksOf(size int, file *bundle.ObjectFile, checkpoint int64, commit func(rows []sourceRow, final bool) error) error {
	batch := make([]sourceRow, 0, size)
	problems, err := file.Rows(func(n int, rec []string) error {
		if int64(n) <= checkpoint {
			return nil
		}
		batch = append(batch, sourceRow{int64(n), slices.Clone(rec)})
		if len(batch) < size {
			return nil
		}
		err := commit(batch, false)
		batch = batch[:0]
		return err
	})
	if err != nil {
		return err
	}
	if err := problemError(problems); err != nil {
		return err
	}
	return commit(batch, true)
}

// sourceRow is one input row, numbered from 1 per object.
type sourceRow struct {
	n     int64
	cells []string
}

// objectLoad is one records step in progress.
type objectLoad struct {
	personCol, accountCol int
	delta                 *deltaShape
	mirrorFields          []string
	mirrorColumns         []Column
	droppedColumns        []Column
	l                     *Loader
	step                  Step
	shape                 *rowShape
	checkpoint            int64
	counts                StepCounts
	canRead               map[string]bool
	access                *accessParent
}

// loadObject loads one step: adopts the source prefix before the first
// chunk, then streams the rows after the checkpoint in chunks.
func (l *Loader) loadObject(ctx context.Context, cat *metadata.Snapshot, plan Plan, step Step, file *bundle.ObjectFile) error {
	checkpoint, counts, done, found, err := l.readStep(ctx, step.Object)
	if err != nil || done {
		return err
	}
	o, err := cat.Object(step.Object)
	if err != nil {
		return err
	}
	if !found {
		reason, changed, err := l.adoptPrefix(ctx, o, file)
		if err != nil {
			return err
		}
		if changed {
			if *cat, err = l.loadCatalog(ctx); err != nil {
				return err
			}
			if o, err = cat.Object(step.Object); err != nil {
				return err
			}
		}
		if reason != "" {
			counts.PrefixNotAdopted = reason
			counts.Warnings[codePrefixNotAdopted] = 1
		}
	}
	header, problems := file.Header()
	if err := problemError(problems); err != nil {
		return err
	}
	shape := newRowShape(o, header, step.Deferred)
	counts.IgnoredColumns = shape.ignored
	ol := &objectLoad{l: l, step: step, shape: shape, checkpoint: checkpoint, counts: counts, canRead: map[string]bool{}}
	ol.personCol = colIndex(header, "IsPersonAccount")
	if ol.access, err = l.newAccessParent(o.Name, header); err != nil {
		return err
	}
	if l.isDelta() {
		ol.delta = newDeltaShape(o, header, cat.PersonAccounts)
	}
	if o.Name == "Contact" {
		ol.accountCol = colIndex(header, "AccountId")
		if cat.PersonAccounts {
			ol.mirrorFields = []string{"PersonContactId"}
			var deferred []string
			for _, s := range plan.Records {
				if s.Object == "Account" {
					deferred = s.Deferred
					break
				}
			}
			mirrored := map[string]bool{"AccountId": true}
			for _, pair := range metadata.PersonFieldMap(*cat) {
				mirrored[pair.Contact] = true
				// Pass two supplies deferred values after the Contact merge.
				if slices.Contains(deferred, pair.Account) {
					continue
				}
				if i := colIndex(header, pair.Contact); i >= 0 && pair.Contact != "MailingAddress" {
					field, err := cat.Field("Contact", pair.Contact)
					if err != nil {
						return err
					}
					ol.mirrorFields = append(ol.mirrorFields, pair.Account)
					ol.mirrorColumns = append(ol.mirrorColumns, Column{i, field})
				}
			}
			for _, col := range slices.Concat(shape.cols, shape.late) {
				if !mirrored[col.Field.Name] && PersonContactData(col.Field.Name) {
					ol.droppedColumns = append(ol.droppedColumns, col)
				}
			}
		}
	}
	return l.streamChunks(file, ol.checkpoint, func(rows []sourceRow, final bool) error { return ol.commit(ctx, rows, final) })
}

// commit runs one chunk in one records transaction. final marks the step
// done. A failed chunk leaves nothing: the caller reruns it from the
// checkpoint.
func (ol *objectLoad) commit(ctx context.Context, rows []sourceRow, final bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	l := ol.l
	ids := l.idMap()
	checkpoint := ol.checkpoint
	if len(rows) > 0 {
		checkpoint = rows[len(rows)-1].n
	}
	var counts StepCounts
	err := l.records.Within(ctx, l.principal(), func(tx pgx.Tx, ops *records.Tx) error {
		if l.delta.Rerun && len(rows) > 0 {
			if err := ol.delta.loadKept(ctx, tx, l, ol.step.Object, ol.checkpoint, checkpoint); err != nil {
				return err
			}
		}
		counts = ol.counts.clone()
		outs := make([]Outcome, 0, len(rows))
		b := &rowBuilder{tx: tx, ids: ids, shape: ol.shape, canRead: ol.canRead, actorID: l.actor.id, tenantID: l.run.Tenant}
		for _, r := range rows {
			o, warns, err := ol.row(ctx, tx, ops, b, r)
			if err != nil {
				return fmt.Errorf("row %d: %w", r.n, err)
			}
			counts.add(o, warns)
			outs = append(outs, o)
		}
		counts.addDerived(ops.DeferredTouches())
		counts.InputRows = checkpoint
		return l.saveStep(ctx, tx, ol.step.Object, checkpoint, counts, final, outs)
	})
	if err != nil {
		ids.Reset()
		return err
	}
	ol.counts, ol.checkpoint = counts, checkpoint
	if len(rows) > 0 {
		l.committed("records", ol.step.Object, fmt.Sprintf("records %s pass %d: %d rows committed\n", ol.step.Object, 1, checkpoint))
	}
	return nil
}

// row loads one row under a savepoint, so a failed row rolls back alone (as
// Plan 32's ingest does). An error is the chunk's, not the row's.
func (ol *objectLoad) row(ctx context.Context, tx pgx.Tx, ops *records.Tx, b *rowBuilder, r sourceRow) (Outcome, []warning, error) {
	s := ol.shape
	source := strings.TrimSpace(cell(r.cells, s.idCol))
	out := Outcome{Row: r.n, SourceID: source}
	fail := func(kind, code string, fields ...string) (Outcome, []warning, error) {
		out.Kind, out.Code, out.Fields = kind, code, fields
		return out, nil, nil
	}
	if ol.l.delta.Rerun && !ol.delta.kept[r.n] {
		out.Kind = kindUnchanged
		return out, nil, nil
	}
	if s.idCol < 0 {
		return fail(kindSkipped, codeIDColumnMissing)
	}
	if deleted := strings.ToLower(strings.TrimSpace(cell(r.cells, s.deletedCol))); deleted == "true" || deleted == "1" {
		return fail(kindSkipped, codeSourceDeleted)
	}
	key, ok := mapKey(source)
	if !ok {
		return fail(kindFailed, "MALFORMED_ID", "Id")
	}
	target, object, found, err := b.ids.Lookup(ctx, tx, key)
	if err != nil {
		return out, nil, err
	}
	if found && !ol.l.isDelta() {
		out.Kind = kindAlready
		return out, nil, nil
	}
	if found && object != s.object.Name {
		return fail(kindFailed, "INVALID_CROSS_REFERENCE_KEY", "Id")
	}
	person := personRow(r.cells, ol.personCol)
	if person && s.object.Name == "Contact" {
		if ol.mirrorFields == nil {
			return fail(kindFailed, "FEATURENOTENABLED", "IsPersonAccount")
		}
		return ol.mergePerson(ctx, tx, ops, b, r, key, target, out)
	}
	if found {
		return ol.deltaRow(ctx, tx, ops, b, r, key, target)
	}
	if ol.access != nil {
		code, err := ol.access.skip(ctx, tx, b.ids, b.tenantID, r.cells)
		if err != nil {
			return out, nil, err
		}
		if code != "" {
			return fail(kindSkipped, code)
		}
	}
	data, warns, fault, err := ol.buildRecord(ctx, b, r, false)
	if err != nil {
		return out, nil, err
	}
	if fault != nil {
		return fail(kindFailed, fault.Code, fault.Fields...)
	}
	id, reason, err := chooseID(ctx, tx, s.object, source)
	if err != nil {
		return out, nil, err
	}
	if reason != "" {
		warns = append(warns, warning{codeIDRemapped, reason})
	} else {
		data["Id"] = id
	}
	if _, err = tx.Exec(ctx, "SAVEPOINT load_row"); err != nil {
		return out, nil, err
	}
	target, err = ops.Create(ctx, s.object.Name, data)
	if err == nil {
		if err = b.ids.Put(ctx, tx, key, s.object.Name, target); err == nil {
			err = b.ids.TouchClean(ctx, tx, ops.TakeStamped())
		}
		if err != nil {
			return out, nil, errors.Join(err, rollbackRow(ctx, tx))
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
		return fail(kindFailed, api.Code, api.Fields...)
	}
	return out, nil, err
}

// buildRecord applies the same person account rules on inserts and updates.
func (ol *objectLoad) buildRecord(ctx context.Context, b *rowBuilder, r sourceRow, update bool) (map[string]any, []warning, *bulk.RowError, error) {
	cols := b.shape.cols
	if update {
		cols = ol.delta.cols
	}
	data, warns, fault, err := b.buildCells(ctx, r.cells, cols, update)
	if err != nil || fault != nil || b.shape.object.Name != "Account" || !personRow(r.cells, ol.personCol) {
		return data, warns, fault, err
	}
	mapped, _ := data["RecordTypeId"].(string)
	typ, err := PersonRecordType(ctx, b.tx, b.tenantID, mapped)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, &bulk.RowError{Code: "FEATURENOTENABLED", Fields: []string{"IsPersonAccount"}}, nil
	}
	if err != nil {
		return nil, nil, nil, err
	}
	delete(data, "Name")
	data["RecordTypeId"] = typ
	warns = slices.DeleteFunc(warns, func(w warning) bool { return w.code == codeUnresolved && w.detail == "RecordTypeId" })
	return data, warns, nil, nil
}

func rollbackRow(ctx context.Context, tx pgx.Tx) error {
	if _, err := tx.Exec(ctx, "ROLLBACK TO SAVEPOINT load_row"); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, "RELEASE SAVEPOINT load_row")
	return err
}
