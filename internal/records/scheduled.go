package records

import (
	"context"
	"time"

	"salescompel/internal/recordid"
)

type ScheduledItem struct {
	Kind, DefinitionID, VersionID, PathName, RecordID, RunAs string
	DueAt                                                    time.Time
}

const insertScheduled = `INSERT INTO sc_flow.scheduled_items
 (tenant_id,id,kind,definition_id,version_id,path_name,record_id,run_as,due_at)
 VALUES ($1,$2,$3,$4,$5,$6,nullif($7,''),$8,$9)
 ON CONFLICT (tenant_id,definition_id,record_id,path_name,kind,pending_slot) WHERE state='pending'
 DO UPDATE SET due_at=excluded.due_at, updated_at=now()`

func (a *Automation) writeScheduled(ctx context.Context, item ScheduledItem, query string) error {
	id, err := recordid.New("0SI")
	if err != nil {
		return err
	}
	if item.RunAs == "" {
		item.RunAs = a.principal.User
	}
	a.wrote(ctx)
	_, err = a.db.Exec(ctx, query, a.principal.Tenant, id, item.Kind, item.DefinitionID, item.VersionID, item.PathName, item.RecordID, item.RunAs, item.DueAt)
	return err
}

type asyncItemsKey struct{}
type asyncItems struct {
	definition string
	records    map[string]bool
}

// WithRunningAsync marks the async records executing in this save unit, including retry savepoints.
func WithRunningAsync(ctx context.Context, definition string, ids map[string]bool) context.Context {
	return context.WithValue(ctx, asyncItemsKey{}, asyncItems{definition, ids})
}

func (a *Automation) QueueScheduled(ctx context.Context, items []ScheduledItem) error {
	active, _ := ctx.Value(asyncItemsKey{}).(asyncItems)
	for _, item := range items {
		if item.Kind == "async" && item.DefinitionID == active.definition && active.records[item.RecordID] {
			return invalid("SELF_RESCHEDULING_ASYNC_PATH", "SELF_RESCHEDULING_ASYNC_PATH: an asynchronous path cannot schedule itself for the same record")
		}
		err := a.writeScheduled(ctx, item, insertScheduled+`, version_id=excluded.version_id, run_as=excluded.run_as,
 attempts=0, reclaims=0, last_error=NULL, lease_owner=NULL, lease_until=NULL`)
		if err != nil {
			return err
		}
	}
	return nil
}

func (a *Automation) CancelScheduled(ctx context.Context, definitionID, recordID string) error {
	a.wrote(ctx)
	_, err := a.db.Exec(ctx, `DELETE FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND definition_id=$2 AND record_id=$3 AND state='pending'`, a.principal.Tenant, definitionID, recordID)
	return err
}

// RetimeScheduled preserves the original queuing user on an existing item.
// A zero due time removes the pending path.
func (a *Automation) RetimeScheduled(ctx context.Context, definitionID, recordID, pathName string, due time.Time, versionID string) error {
	a.wrote(ctx)
	if due.IsZero() {
		_, err := a.db.Exec(ctx, `DELETE FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND definition_id=$2 AND record_id=$3 AND path_name=$4 AND kind='path' AND state='pending'`, a.principal.Tenant, definitionID, recordID, pathName)
		return err
	}
	// A save racing a running interview may leave more than one pending
	// occurrence. Move all of them, preserving their individual owners.
	tag, err := a.db.Exec(ctx, `UPDATE sc_flow.scheduled_items SET due_at=$5,updated_at=now()
 WHERE tenant_id=$1 AND definition_id=$2 AND record_id=$3 AND path_name=$4 AND kind='path' AND state='pending'`, a.principal.Tenant, definitionID, recordID, pathName, due)
	if err != nil || tag.RowsAffected() > 0 {
		return err
	}
	return a.writeScheduled(ctx, ScheduledItem{Kind: "path", DefinitionID: definitionID, VersionID: versionID, RecordID: recordID, PathName: pathName, DueAt: due}, insertScheduled)
}
