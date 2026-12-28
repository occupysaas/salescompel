package schedule

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/callout"
	"salescompel/internal/flow"
	"salescompel/internal/flow/run"
	"salescompel/internal/metadata"
	"salescompel/internal/records"
)

// Queued and scheduled items of a callout graph (Plan 105, "Callout graphs
// and the segment driver", "Entry points"; D105-17). Each interview runs
// alone in a segment driver, outside any retry: a callout runs with no
// transaction held, and none is repeated in-process.

// Segmented is what Records offers when the worker can run callout graphs.
// Segments runs one interview as records.Segments.Run does: work in the first
// segment and on after each callout, then finish in the last segment with
// work's error. renew runs before each callout
// (records.SegmentOptions.BeforeCallout); current checks after each callout
// that the graph compiled from catalog is still the one running, or returns
// an error wrapping records.ErrCatalogChanged. When finish returns an error,
// nothing of the last segment commits. finish's rtx is nil when the first
// segment never reached work.
type Segmented interface {
	Segments(ctx context.Context, tenant, user string,
		renew func(ctx context.Context, tx pgx.Tx, timeout time.Duration) error,
		current func(ctx context.Context, tx pgx.Tx, catalog *metadata.Snapshot) error,
		work func(ctx context.Context, rtx *records.Tx, tx pgx.Tx) error,
		finish func(ctx context.Context, rtx *records.Tx, tx pgx.Tx, err error) error) error
}

var (
	// errItemFailed is what the work of an item returns for an interview
	// that failed, so that the segment's writes roll back while its failure
	// log is kept.
	errItemFailed = errors.New("schedule: the flow interview failed")
	// errLeaseLost ends the run of an item that is no longer this worker's:
	// nothing of the last segment commits, and the new owner runs it.
	errLeaseLost = errors.New("schedule: the item's lease was lost")
)

// calloutLeaseMargin is how long an item's lease outlasts the timeout of the
// callout it is renewed for.
const calloutLeaseMargin = 60 * time.Second

// interviewFailed is the fault of an item whose driver failed; it holds no
// text of the error.
var interviewFailed = run.Error{StatusCode: faultCode, Message: "The interview failed."}

// runCalloutItems runs the items of a path of a callout graph one after
// another, each as one interview in a segment driver of its own.
func (w *Worker) runCalloutItems(ctx context.Context, tenant, token, user string, k pathKey, path *flow.ScheduledPath, o run.Origin, items []item) error {
	segs, ok := w.Records.(Segmented)
	if !ok {
		return w.scoped(ctx, tenant, func(tx pgx.Tx) error {
			return w.failGroup(ctx, tx, tenant, token, &o, k.user, items, records.ErrCalloutsOff.Error())
		})
	}
	current := pathCurrent(k, o, path.Graph.Fingerprint())
	for _, it := range items {
		// Every item of the token, so that later items keep their lease
		// while this one runs; one that outlasts it is reclaimed, and
		// ownedNoLock and ownedIDs keep it from running twice.
		if err := w.scoped(ctx, tenant, func(tx pgx.Tx) error { return w.renewLease(ctx, tx, tenant, token) }); err != nil {
			return err
		}
		err := w.runCalloutItem(ctx, segs, tenant, token, user, k, path, o, it, current)
		if err != nil && err != errItemFailed && !errors.Is(err, errLeaseLost) {
			return err
		}
	}
	return nil
}

// runCalloutItem runs the interview of one item as user. Its work reads the
// item without a lock, since a lock or a write would refuse the callout;
// finish locks the item and settles it in the last segment.
func (w *Worker) runCalloutItem(ctx context.Context, segs Segmented, tenant, token, user string, k pathKey, path *flow.ScheduledPath, o run.Origin, it item, current func(context.Context, pgx.Tx, *metadata.Snapshot) error) error {
	var res run.Result
	var ran, gone bool
	budget := callout.NewBudget()
	work := func(ctx context.Context, rtx *records.Tx, tx pgx.Tx) error {
		if owned, err := ownedNoLock(ctx, tx, tenant, token, it.id); err != nil || !owned {
			return err
		}
		ctx, a := rtx.Automation(ctx)
		rec, err := storedRecord(ctx, a, path.Graph.Trigger.Object, it.record)
		if err != nil {
			return err
		}
		if rec == nil {
			gone = true
			return nil
		}
		if path.Async {
			ctx = records.WithRunningAsync(ctx, k.definition, map[string]bool{it.record: true})
		}
		o.RecordIDs = []string{it.record}
		ran = true
		if res, err = run.RunScheduledInterview(ctx, rtx, path.Graph, o, rec, budget, w.now()); err != nil {
			return err
		}
		if !res.OK {
			return errItemFailed
		}
		return nil
	}
	finish := func(ctx context.Context, _ *records.Tx, tx pgx.Tx, err error) error {
		ids, e := ownedIDs(ctx, tx, tenant, token, []item{it})
		if e != nil {
			return e
		}
		if len(ids) == 0 {
			return errLeaseLost
		}
		switch {
		case err == nil && (gone || ran):
			return deleteItem(ctx, tx, tenant, it.id)
		case err == nil: // not this worker's when work read it
			return nil
		}
		fault := firstError(res)
		if err != errItemFailed {
			log.Printf("schedule worker %s: item %s: %v", w.Name, it.id, err)
			fault = interviewFailed
		}
		if budget.Count() > 0 {
			return failCalledOut(ctx, tx, tenant, it.id, fault, w.now())
		}
		return failItem(ctx, tx, tenant, it, fault, w.now())
	}
	err := segs.Segments(ctx, tenant, user, w.renewItem(tenant, token, it.id), current, work, finish)
	if !w.unsettled(err, budget) {
		return err
	}
	// finish or the last commit failed after a callout: fail the item
	// for good now, so that releasing the token's items doesn't run it
	// again.
	return errors.Join(err, w.settleCalledOut(ctx, tenant, token, it, func(ctx context.Context, tx pgx.Tx) (bool, error) {
		return true, failCalledOut(ctx, tx, tenant, it.id, interviewFailed, w.now())
	}))
}

// unsettled reports whether a driver error may have left an item that
// called out unsettled: finish or the commit of the last segment failed.
func (w *Worker) unsettled(err error, budget *callout.Budget) bool {
	return err != nil && err != errItemFailed && !errors.Is(err, errLeaseLost) && budget.Count() > 0
}

// settleCalledOut settles an item whose driver failed after a callout, in a
// transaction of its own that outlives a cancelled run for at most 10 s, as
// the release of a failed group does, and only while the item is still this
// worker's. settle reports whether it changed the item.
func (w *Worker) settleCalledOut(ctx context.Context, tenant, token string, it item, settle func(context.Context, pgx.Tx) (bool, error)) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	settled := false
	err := w.scoped(ctx, tenant, func(tx pgx.Tx) error {
		ids, err := ownedIDs(ctx, tx, tenant, token, []item{it})
		if err != nil || len(ids) == 0 {
			return err
		}
		settled, err = settle(ctx, tx)
		return err
	})
	switch {
	case err != nil:
		log.Printf("schedule worker %s: item %s: settling after a failed callout run failed: %v", w.Name, it.id, err)
	case settled:
		log.Printf("schedule worker %s: item %s: settled after a failed callout run", w.Name, it.id)
	}
	return err
}

// runScheduleCallouts runs an occurrence of a schedule-triggered callout
// graph one record at a time, each as one interview in a segment driver of
// its own, and moves the item's offset past each record in that record's
// last segment: a crash or a lost lease runs at most the record in hand again.
func (w *Worker) runScheduleCallouts(ctx context.Context, tenant, token string, k pathKey, it item, graph *flow.Graph, o run.Origin, cadence flow.Schedule, zone string, now time.Time) error {
	segs, ok := w.Records.(Segmented)
	if !ok {
		return w.scoped(ctx, tenant, func(tx pgx.Tx) error {
			return w.failGroup(ctx, tx, tenant, token, &o, k.user, []item{it}, records.ErrCalloutsOff.Error())
		})
	}
	current := scheduleCurrent(o, graph.Fingerprint())
	for {
		if err := w.scoped(ctx, tenant, func(tx pgx.Tx) error { return w.renewLease(ctx, tx, tenant, token) }); err != nil {
			return err
		}
		final, err := w.runScheduleRecord(ctx, segs, tenant, token, k, it, graph, o, cadence, zone, now, current)
		switch {
		case errors.Is(err, errLeaseLost):
			return nil
		case err != nil && err != errItemFailed:
			return err
		case final:
			return nil
		}
	}
}

// runScheduleRecord runs the interview of the record at the item's offset,
// or the one interview of a flow without an object. final is set when no
// record follows it.
func (w *Worker) runScheduleRecord(ctx context.Context, segs Segmented, tenant, token string, k pathKey, it item, graph *flow.Graph, o run.Origin, cadence flow.Schedule, zone string, now time.Time, current func(context.Context, pgx.Tx, *metadata.Snapshot) error) (final bool, err error) {
	var found bool
	var offset int // the item's offset when work read it
	budget := callout.NewBudget()
	var fault string
	work := func(ctx context.Context, rtx *records.Tx, tx pgx.Tx) error {
		var id *string
		err := tx.QueryRow(ctx, `SELECT i.schedule_records[i.schedule_offset+1],coalesce(i.schedule_offset,0),
 coalesce(i.schedule_offset+1>=cardinality(i.schedule_records),true)
 FROM sc_flow.scheduled_items i WHERE i.tenant_id=$1 AND i.id=$2 AND i.lease_owner=$3
 AND EXISTS (SELECT 1`+activeSchedules+` AND (d.id,v.id)=(i.definition_id,i.version_id))`, tenant, it.id, token).Scan(&id, &offset, &final)
		if errors.Is(err, pgx.ErrNoRows) {
			final = true
			return nil
		}
		if err != nil {
			return err
		}
		found = true
		var rec map[string]any
		if object := graph.Schedule.Object; object == "" {
			final = true
		} else {
			if id == nil {
				return nil // no record left
			}
			var a *records.Automation
			ctx, a = rtx.Automation(ctx)
			if rec, err = storedRecord(ctx, a, object, *id); err != nil || rec == nil {
				return err // a deleted record is passed over
			}
			o.RecordIDs = []string{*id}
		}
		res, err := run.RunScheduledInterview(ctx, rtx, graph, o, rec, budget, now)
		if err != nil {
			return err
		}
		if !res.OK {
			e := firstError(res)
			fault = e.StatusCode + ": " + e.Message
			return errItemFailed
		}
		return nil
	}
	finish := func(ctx context.Context, _ *records.Tx, tx pgx.Tx, err error) error {
		if !found {
			// Not this worker's, no longer active, or the segment failed
			// before the record was read: nothing ran, so nothing is
			// settled and the record keeps its place.
			return err
		}
		ids, e := ownedIDs(ctx, tx, tenant, token, []item{it})
		if e != nil {
			return e
		}
		if len(ids) == 0 {
			return errLeaseLost
		}
		if err != nil && err != errItemFailed {
			log.Printf("schedule worker %s: item %s: %v", w.Name, it.id, err)
			fault = interviewFailed.StatusCode + ": " + interviewFailed.Message
		}
		completed := w.now()
		if final {
			return finishSchedule(ctx, tx, tenant, it.id, cadence, zone, fault, completed)
		}
		_, e = tx.Exec(ctx, `UPDATE sc_flow.scheduled_items SET schedule_offset=schedule_offset+1,
 last_error=coalesce(NULLIF($3,''),last_error),lease_until=$4 WHERE tenant_id=$1 AND id=$2`, tenant, it.id, fault, completed.Add(w.leaseDuration()))
		return e
	}
	err = segs.Segments(ctx, tenant, k.user, w.renewItem(tenant, token, it.id), current, work, finish)
	if !w.unsettled(err, budget) {
		return final, err
	}
	// finish or the last commit failed after a callout: move past the
	// record now, unless finish did (the offset moved or the occurrence
	// ended), so that it isn't run again.
	failed := interviewFailed.StatusCode + ": " + interviewFailed.Message
	return final, errors.Join(err, w.settleCalledOut(ctx, tenant, token, it, func(ctx context.Context, tx pgx.Tx) (bool, error) {
		var at int
		if err := tx.QueryRow(ctx, `SELECT coalesce(schedule_offset,0) FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND id=$2`, tenant, it.id).Scan(&at); err != nil || at != offset {
			return false, err // finish moved past the record already
		}
		completed := w.now()
		if final {
			return true, finishSchedule(ctx, tx, tenant, it.id, cadence, zone, failed, completed)
		}
		_, err := tx.Exec(ctx, `UPDATE sc_flow.scheduled_items SET schedule_offset=schedule_offset+1,
 last_error=coalesce(NULLIF($3,''),last_error),lease_until=$4 WHERE tenant_id=$1 AND id=$2`, tenant, it.id, failed, completed.Add(w.leaseDuration()))
		return err == nil, err
	}))
}

// failCalledOut fails an item whose interview called out, with no later
// attempt: a retry would repeat its callouts (spec "No replay").
func failCalledOut(ctx context.Context, tx pgx.Tx, tenant, id string, fault run.Error, now time.Time) error {
	_, err := tx.Exec(ctx, `UPDATE sc_flow.scheduled_items SET state='failed',last_error=$3,lease_owner=NULL,lease_until=NULL,updated_at=$4 WHERE tenant_id=$1 AND id=$2`,
		tenant, id, fault.StatusCode+": "+fault.Message, now)
	return err
}

// renewItem returns the hook that, before a callout of timeout, makes the
// item's lease outlast the callout. One statement: when the item is no
// longer this worker's, it writes nothing and refuses the callout with
// errLeaseLost.
func (w *Worker) renewItem(tenant, token, id string) func(context.Context, pgx.Tx, time.Duration) error {
	return func(ctx context.Context, tx pgx.Tx, timeout time.Duration) error {
		tag, err := tx.Exec(ctx, `UPDATE sc_flow.scheduled_items SET lease_until=GREATEST(lease_until,$4) WHERE tenant_id=$1 AND id=$2 AND lease_owner=$3`,
			tenant, id, token, w.now().Add(timeout+calloutLeaseMargin))
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return errLeaseLost
		}
		return nil
	}
}

// ownedNoLock reports whether token holds the item's lease, reading it
// without a row lock.
func ownedNoLock(ctx context.Context, tx pgx.Tx, tenant, token, id string) (bool, error) {
	var one int
	err := tx.QueryRow(ctx, `SELECT 1 FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND id=$2 AND lease_owner=$3`, tenant, id, token).Scan(&one)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

// pathCurrent checks, after a callout, that the path k of the flow's active
// version compiled from catalog is still a callout graph with fingerprint.
func pathCurrent(k pathKey, o run.Origin, fingerprint [32]byte) func(context.Context, pgx.Tx, *metadata.Snapshot) error {
	return func(ctx context.Context, tx pgx.Tx, catalog *metadata.Snapshot) error {
		g, err := activeGraph(ctx, tx, o, catalog)
		if err != nil {
			return err
		}
		if g != nil && g.Trigger != nil {
			for _, p := range g.Trigger.Paths {
				if p.Async && k.kind == "async" || !p.Async && k.kind == "path" && p.Name == k.path {
					if p.Graph.Callouts && p.Graph.Fingerprint() == fingerprint {
						return nil
					}
					break
				}
			}
		}
		return changedFlow(o)
	}
}

// scheduleCurrent checks, after a callout, that the flow's active version
// compiled from catalog is still a scheduled callout graph with fingerprint.
func scheduleCurrent(o run.Origin, fingerprint [32]byte) func(context.Context, pgx.Tx, *metadata.Snapshot) error {
	return func(ctx context.Context, tx pgx.Tx, catalog *metadata.Snapshot) error {
		g, err := activeGraph(ctx, tx, o, catalog)
		if err != nil {
			return err
		}
		if g != nil && g.Schedule != nil && g.Callouts && g.Fingerprint() == fingerprint {
			return nil
		}
		return changedFlow(o)
	}
}

// activeGraph compiles the flow's active version from catalog. It is nil
// when that version is no longer the one the item runs, or doesn't compile.
func activeGraph(ctx context.Context, tx pgx.Tx, o run.Origin, catalog *metadata.Snapshot) (*flow.Graph, error) {
	v, found, err := flow.Active(ctx, tx, o.FlowName)
	if err != nil || !found || v.ID != o.VersionID {
		return nil, err
	}
	g, report := flow.Compile(catalog, v.Content)
	if !report.Supported {
		return nil, nil
	}
	return g, nil
}

func changedFlow(o run.Origin) error {
	return fmt.Errorf("flow %s: what it uses changed: %w", o.FlowName, records.ErrCatalogChanged)
}

// firstError is the fault of a failed interview's result.
func firstError(res run.Result) run.Error {
	if len(res.Errors) > 0 {
		return res.Errors[0]
	}
	return interviewFailed
}
