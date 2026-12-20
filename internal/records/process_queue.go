package records

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/recordid"
)

// A scheduled action of a process is an item of kind "process". Its path is
// "<wait>.<event>", its version the one that queued it, and no due time parks
// it until an edit gives it one.
//
// A worker locks the item and then the record. A save already holds the record,
// so nothing here may wait for an item: what another transaction has locked is
// its to run, and is skipped. An item that is only leased is still the save's
// to delete or move; its worker then finds that it no longer owns it.

type runningProcessKey struct{}
type runningProcess struct {
	definition, path string
	records          map[string]bool
}

// WithRunningProcess marks the event a worker is running for these records.
// Saves the event causes leave its items to the worker, which holds them, and
// may queue it for the same record only for later.
func WithRunningProcess(ctx context.Context, definitionID, pathName string, recordIDs map[string]bool) context.Context {
	return context.WithValue(ctx, runningProcessKey{}, runningProcess{definitionID, pathName, recordIDs})
}

// runningEvent is the process and path running for the record, or empty.
func runningEvent(ctx context.Context, recordID string) (definitionID, pathName string) {
	if r, _ := ctx.Value(runningProcessKey{}).(runningProcess); r.records[recordID] {
		return r.definition, r.path
	}
	return "", ""
}

// processItems selects a record's waiting actions, without those that the
// transaction itself is running.
const processItems = ` FROM sc_flow.scheduled_items i WHERE tenant_id=$1 AND record_id=$2 AND kind='process' AND state IN ('pending','running')
 AND NOT (state='running' AND definition_id=$3 AND path_name=$4)`

// ProcessItem identifies a waiting action of a process.
type ProcessItem struct{ ID, DefinitionID, VersionID, PathName string }

// CancelProcessWaits deletes the record's waiting actions of these waits,
// whichever version of the process queued them.
func (a *Automation) CancelProcessWaits(ctx context.Context, definitionID, recordID string, waits []string) error {
	if len(waits) == 0 {
		return nil
	}
	definition, path := runningEvent(ctx, recordID)
	_, err := a.db.Exec(ctx, `WITH gone AS (SELECT id`+processItems+` AND definition_id=$5 AND split_part(path_name,'.',1)=ANY($6) FOR UPDATE SKIP LOCKED)
 DELETE FROM sc_flow.scheduled_items s USING gone WHERE s.tenant_id=$1 AND s.id=gone.id`, a.principal.Tenant, recordID, definition, path, definitionID, waits)
	return err
}

// WaitingProcessItems locks and returns the record's waiting actions. Of two
// for the same event, which a save leaves when it passes over a locked one, it
// returns the newer: moving both to one time could run the event twice.
func (a *Automation) WaitingProcessItems(ctx context.Context, recordID string) ([]ProcessItem, error) {
	definition, path := runningEvent(ctx, recordID)
	rows, err := a.db.Query(ctx, `SELECT id,definition_id,version_id,path_name`+processItems+`
 AND NOT EXISTS (SELECT FROM sc_flow.scheduled_items n WHERE (n.tenant_id,n.record_id,n.kind,n.definition_id,n.path_name)=(i.tenant_id,i.record_id,i.kind,i.definition_id,i.path_name)
 AND n.state IN ('pending','running') AND n.created_at>i.created_at)
 ORDER BY id FOR UPDATE OF i SKIP LOCKED`, a.principal.Tenant, recordID, definition, path)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[ProcessItem])
}

// RetimeProcessItem moves an item that WaitingProcessItems locked. A zero time
// parks it. The new time is a fresh start: earlier failures no longer count.
func (a *Automation) RetimeProcessItem(ctx context.Context, itemID string, due time.Time) error {
	_, err := a.db.Exec(ctx, `UPDATE sc_flow.scheduled_items SET due_at=$3,state='pending',attempts=0,reclaims=0,last_error=NULL,
 lease_owner=NULL,lease_until=NULL,updated_at=now() WHERE tenant_id=$1 AND id=$2 AND kind='process'`, a.principal.Tenant, itemID, dueOrParked(due))
	return err
}

// QueueProcessItems queues actions as seen at now. The caller has cancelled the
// wait's earlier ones.
func (a *Automation) QueueProcessItems(ctx context.Context, now time.Time, items []ScheduledItem) error {
	for _, item := range items {
		definition, path := runningEvent(ctx, item.RecordID)
		if item.DefinitionID == definition && item.PathName == path && !item.DueAt.IsZero() && !item.DueAt.After(now) {
			return invalid("SELF_RESCHEDULING_ASYNC_PATH", "SELF_RESCHEDULING_ASYNC_PATH: a scheduled action cannot schedule itself to run at once for the same record")
		}
		id, err := recordid.New("0SI")
		if err != nil {
			return err
		}
		if item.RunAs == "" {
			item.RunAs = a.principal.User
		}
		// The record's lock already keeps two saves from queueing at once. Each
		// item has its own pending slot, because a shared one would make this
		// insert wait for a worker that is returning the old item to pending.
		// The clock, unlike now(), orders the items of successive saves.
		if _, err = a.db.Exec(ctx, `INSERT INTO sc_flow.scheduled_items
 (tenant_id,id,kind,definition_id,version_id,path_name,record_id,run_as,due_at,pending_slot,created_at)
 VALUES ($1,$2::text,'process',$3,$4,$5,$6,$7,$8,$2::text,clock_timestamp())`, a.principal.Tenant, id, item.DefinitionID, item.VersionID, item.PathName, item.RecordID, item.RunAs, dueOrParked(item.DueAt)); err != nil {
			return err
		}
	}
	return nil
}

func dueOrParked(due time.Time) *time.Time {
	if due.IsZero() {
		return nil
	}
	return &due
}
