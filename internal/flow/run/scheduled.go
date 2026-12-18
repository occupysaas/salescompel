package run

import (
	"context"
	"reflect"
	"time"

	"salescompel/internal/flow"
	"salescompel/internal/records"
)

func (f triggerFlow) schedulePaths(ctx context.Context, a *records.Automation, id string, rec, prior map[string]any, now time.Time, matches, entered bool) error {
	if prior != nil && !matches {
		return a.CancelScheduled(ctx, f.definitionID, id)
	}
	var items []records.ScheduledItem
	for _, path := range f.graph.Trigger.Paths {
		due, ok := flow.DueAt(path, rec, now, f.location)
		if prior != nil && path.Source != "" && !reflect.DeepEqual(prior[path.Source], rec[path.Source]) {
			newDue := due
			if !ok || !due.After(now) {
				newDue = time.Time{}
			}
			if err := a.RetimeScheduled(ctx, f.definitionID, id, path.Name, newDue, f.versionID); err != nil {
				return err
			}
		}
		if !entered || !ok {
			continue
		}
		name, kind := path.Name, "path"
		if path.Async {
			name, kind = "AsyncAfterCommit", "async"
		}
		items = append(items, records.ScheduledItem{Kind: kind, DefinitionID: f.definitionID, VersionID: f.versionID, RecordID: id, PathName: name, DueAt: due})
	}
	return a.QueueScheduled(ctx, items)
}

type scheduledTimeKey struct{}

// Nested trigger slots share the clock of the scheduled interview.
func triggerTime(ctx context.Context) time.Time {
	if now, ok := ctx.Value(scheduledTimeKey{}).(time.Time); ok {
		return now
	}
	return time.Now()
}
