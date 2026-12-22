package run

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"time"

	"salescompel/internal/flow"
	"salescompel/internal/records"
)

// waitEnd is what a process's run decided about its scheduled actions: the wait
// it ended at, if any, and the waits whose actions the record no longer
// qualifies for.
type waitEnd struct {
	reached *flow.Wait
	cancel  []string
}

func (i *interview) waitEnd(tr *flow.Trigger) waitEnd {
	end := waitEnd{reached: i.wait}
	names := i.values[tr.CancelVar]
	for n := range names.Len() {
		if name, ok := names.Item(n).Param().(string); ok {
			end.cancel = append(end.cancel, name)
		}
	}
	return end
}

// settleWaits cancels and queues what the run decided, where no run on newer
// values of the record has decided already.
func (f triggerFlow) settleWaits(ctx context.Context, a *records.Automation, row records.SlotRow, run *records.ProcessRun, end waitEnd, now time.Time) error {
	queue := end.reached != nil && run.Decide(end.reached.Name)
	if row.Op() == "update" { // a new record has nothing to cancel
		var drop []string
		for _, wait := range end.cancel {
			if run.Decide(wait) {
				drop = append(drop, wait)
			}
		}
		if queue {
			drop = append(drop, end.reached.Name) // the new items replace the old
		}
		if err := a.CancelProcessWaits(ctx, f.definitionID, row.ID(), drop); err != nil {
			return err
		}
	}
	if !queue {
		return nil
	}
	// The run's own actions may have changed the dates.
	rec, err := liveRecord(ctx, a, row)
	if err != nil || rec == nil {
		return err
	}
	var dates []string
	for _, event := range end.reached.Events {
		dates = append(dates, event.Source)
	}
	if err = calculate(ctx, a, row.Object(), nil, dates, now, rec); err != nil {
		return err
	}
	var items []records.ScheduledItem
	for _, event := range end.reached.Events {
		items = append(items, records.ScheduledItem{Kind: "process", DefinitionID: f.definitionID, VersionID: f.versionID, RecordID: row.ID(),
			PathName: end.reached.PathName(event.Name), DueAt: f.eventDue(event, rec, now)})
	}
	return a.QueueProcessItems(ctx, now, items)
}

// eventDue is zero without a date, and now for a time already past.
func (f triggerFlow) eventDue(event flow.ScheduledPath, rec map[string]any, now time.Time) time.Time {
	due, ok := flow.DueAt(event, rec, now, f.location)
	if ok && due.Before(now) {
		return now
	}
	return due
}

// liveRecord reads the record as now stored, nil if automation deleted it.
func liveRecord(ctx context.Context, a *records.Automation, row records.SlotRow) (map[string]any, error) {
	rec, err := a.StoredRecord(ctx, row.Object(), row.ID())
	var api *records.APIError
	if errors.As(err, &api) && api.Status == 404 || rec["IsDeleted"] == true {
		return nil, nil
	}
	return rec, err
}

// waitDates lists the date fields that waiting actions on the object may be due
// from, whatever version queued them.
func (l *triggeredFlows) waitDates(object string) []string {
	var dates []string
	for _, f := range l.waiting {
		if !strings.EqualFold(f.graph.Trigger.Object, object) {
			continue
		}
		for _, w := range f.graph.Trigger.Waits {
			for _, event := range w.Events {
				if event.Source != "" && !slices.Contains(dates, event.Source) {
					dates = append(dates, event.Source)
				}
			}
		}
	}
	return dates
}

// retimeWaits moves the record's waiting actions when the save, or an action it
// ran, changed the date they are due from. Deactivated processes have theirs
// moved too. An action whose date stayed keeps the time of its next retry.
func retimeWaits(ctx context.Context, a *records.Automation, row records.SlotRow, now time.Time) error {
	if row.Op() != "update" {
		return nil
	}
	list, err := activeFlows(ctx, a)
	if err != nil {
		return err
	}
	// Parked items cannot reach the worker to report a compile failure.
	for _, f := range list.invalidWaits[strings.ToLower(row.Object())] {
		if err := a.FailParkedProcessItems(ctx, row.ID(), f.versionID, f.problem); err != nil {
			return err
		}
	}
	dates := list.waitDates(row.Object())
	if len(dates) == 0 {
		return nil
	}
	rec, err := liveRecord(ctx, a, row)
	if err != nil || rec == nil {
		return err
	}
	prior := priorValues(row, rec)
	if err = calculate(ctx, a, row.Object(), nil, dates, now, rec, prior); err != nil {
		return err
	}
	moved := func(date string) bool { return date != "" && !reflect.DeepEqual(prior[date], rec[date]) }
	if !slices.ContainsFunc(dates, moved) {
		return nil
	}
	items, err := a.WaitingProcessItems(ctx, row.ID())
	if err != nil {
		return err
	}
	for _, item := range items {
		f, known := list.waiting[item.VersionID]
		if !known {
			continue // its version no longer compiles; the worker reports that
		}
		if event, ok := f.graph.WaitEvent(item.PathName); ok && moved(event.Source) {
			if err := a.RetimeProcessItem(ctx, item, now, f.eventDue(event, rec, now)); err != nil {
				return processError(f.label, err, false)
			}
		}
	}
	return nil
}
