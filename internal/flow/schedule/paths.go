package schedule

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"salescompel/internal/flow"
	"salescompel/internal/flow/run"
	"salescompel/internal/flow/runlog"
	"salescompel/internal/metadata"
	"salescompel/internal/records"
)

func (w *Worker) process(ctx context.Context, tenant, token string, k pathKey, items []item) error {
	if k.kind == "schedule" {
		for _, it := range items {
			if err := w.runSchedule(ctx, tenant, token, k, it); err != nil {
				return err
			}
		}
		return nil
	}
	if k.kind == "process" {
		return w.runProcess(ctx, tenant, token, k, items)
	}
	var path *flow.ScheduledPath
	o := run.Origin{DefinitionID: k.definition, Source: "scheduled-path"}
	var user string
	e := w.scoped(ctx, tenant, func(tx pgx.Tx) error {
		var content []byte
		e := tx.QueryRow(ctx, `SELECT v.id,v.version_number,d.api_name,v.content,coalesce(u.id,deployer.id,'') FROM sc_catalog.flow_definitions d JOIN sc_catalog.flow_versions v
 ON (d.tenant_id,d.id,d.active_version)=(v.tenant_id,v.definition_id,v.version_number)
 LEFT JOIN sc_setup.users u ON u.tenant_id=d.tenant_id AND u.id=$3 AND u.is_active
 LEFT JOIN sc_setup.users deployer ON deployer.tenant_id=d.tenant_id AND deployer.id=v.deployed_by AND deployer.is_active
 WHERE d.tenant_id=$1 AND d.id=$2`, tenant, k.definition, k.user).Scan(&o.VersionID, &o.Version, &o.FlowName, &content, &user)
		if e != nil && !errors.Is(e, pgx.ErrNoRows) {
			return e
		}
		if e == nil {
			c, e := metadata.Load(ctx, tx, tenant)
			if e != nil {
				return e
			}
			g, r := flow.Compile(&c, content)
			if !r.Supported {
				return w.failGroup(ctx, tx, tenant, token, &o, k.user, items, fmt.Sprintf("active flow %s: %v", k.definition, r.Reasons))
			}
			if g.Trigger != nil {
				for _, p := range g.Trigger.Paths {
					if p.Async && k.kind == "async" || !p.Async && k.kind == "path" && p.Name == k.path {
						if user == "" {
							return w.failGroup(ctx, tx, tenant, token, &o, k.user, items, "Neither the queued user nor the active flow deployer is available")
						}
						path = &p
						return nil
					}
				}
			}
		}
		_, e = tx.Exec(ctx, `DELETE FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND lease_owner=$2 AND definition_id=$3 AND path_name=$4 AND run_as=$5 AND kind=$6`, tenant, token, k.definition, k.path, k.user, k.kind)
		return e
	})
	if e != nil || path == nil {
		return e
	}
	return w.runPath(ctx, tenant, token, user, k, path, o, items)
}

// runPath runs the items in batches, each in one transaction with the removal
// or retry of its items. A path of a callout graph runs each item alone in a
// segment driver instead (runCalloutItems); a process never calls out.
func (w *Worker) runPath(ctx context.Context, tenant, token, user string, k pathKey, path *flow.ScheduledPath, o run.Origin, items []item) error {
	if k.kind != "process" && path.Graph.Callouts {
		return w.runCalloutItems(ctx, tenant, token, user, k, path, o, items)
	}
	for chunk := range slices.Chunk(items, path.BatchSize) {
		e := w.scoped(ctx, tenant, func(tx pgx.Tx) error { return w.renewLease(ctx, tx, tenant, token) })
		if e != nil {
			return e
		}
		e = w.runPathChunk(ctx, tenant, token, user, k, path, o, chunk)
		if e != nil {
			return e
		}
	}
	return nil
}

// Retry a stale source snapshot in a new transaction, without charging an
// interview attempt or a lease reclaim. Leave other path kinds unchanged.
func (w *Worker) runPathChunk(ctx context.Context, tenant, token, user string, k pathKey, path *flow.ScheduledPath, o run.Origin, chunk []item) error {
	for reruns := 0; ; reruns++ {
		e := w.Records.Within(ctx, tenant, user, func(tx *records.Tx) error {
			ctx, a := tx.Automation(ctx)
			db := a.FlowTx()
			own := ownedItems
			if k.kind == "process" {
				own = ownedProcessItems
			}
			live, recs, e := own(ctx, a, tenant, token, path.Graph.Trigger.Object, chunk)
			if e != nil {
				return e
			}
			if len(live) == 0 {
				return nil
			}
			o.RecordIDs = nil
			active := map[string]bool{}
			for _, it := range live {
				o.RecordIDs = append(o.RecordIDs, it.record)
				active[it.record] = true
			}
			switch {
			case k.kind == "process":
				ctx = records.WithProcessSources(ctx, path.Graph.Trigger.Object, recs)
				ctx = records.WithRunningProcess(records.WithProcessSaves(ctx), k.definition, k.path, active)
			case path.Async:
				ctx = records.WithRunningAsync(ctx, k.definition, active)
			}
			results, e := run.RunScheduled(ctx, tx, path.Graph, o, recs, w.now())
			if e != nil {
				return e
			}
			for i, result := range results {
				it := live[i]
				if result.OK {
					e = deleteItem(ctx, db, tenant, it.id)
				} else {
					e = failItem(ctx, db, tenant, it, result.Errors[0], w.now())
				}
				if e != nil {
					return e
				}
			}
			return nil
		})
		if k.kind != "process" || !errors.Is(e, records.ErrProcessSourceChanged) {
			return e
		}
		if reruns == 3 {
			return w.scoped(ctx, tenant, func(tx pgx.Tx) error {
				return deferProcessChunk(ctx, tx, tenant, token, chunk, w.now())
			})
		}
	}
}

func deferProcessChunk(ctx context.Context, tx pgx.Tx, tenant, token string, chunk []item, now time.Time) error {
	ids, err := lockProcessItems(ctx, tx, tenant, token, chunk)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := setPending(ctx, tx, tenant, id, "due_at=$3,updated_at=$4", now.Add(5*time.Second), now); err != nil {
			return err
		}
	}
	return nil
}

// ownedItems locks the chunk's items and reads their records. It deletes an
// item whose record is gone.
func ownedItems(ctx context.Context, a *records.Automation, tenant, token, object string, chunk []item) (live []item, recs []map[string]any, err error) {
	locked, err := ownedIDs(ctx, a.FlowTx(), tenant, token, chunk)
	if err != nil {
		return nil, nil, err
	}
	for _, it := range chunk {
		if !slices.Contains(locked, it.id) {
			continue
		}
		rec, err := storedRecord(ctx, a, object, it.record)
		if err != nil {
			return nil, nil, err
		}
		if rec == nil {
			if err := deleteItem(ctx, a.FlowTx(), tenant, it.id); err != nil {
				return nil, nil, err
			}
			continue
		}
		live, recs = append(live, it), append(recs, rec)
	}
	return live, recs, nil
}

// storedRecord is nil for a deleted record.
func storedRecord(ctx context.Context, a *records.Automation, object, id string) (map[string]any, error) {
	rec, err := a.StoredRecord(ctx, object, id)
	var api *records.APIError
	if errors.As(err, &api) && api.Status == 404 || rec["IsDeleted"] == true {
		return nil, nil
	}
	return rec, err
}

// renewLease passes over an item that a save holds: waiting for the save would
// keep the other items locked, and later saves would pass over those.
func (w *Worker) renewLease(ctx context.Context, tx pgx.Tx, tenant, token string) error {
	_, err := tx.Exec(ctx, "UPDATE sc_flow.scheduled_items SET lease_until=$3 WHERE tenant_id=$1 AND id IN (SELECT id FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND lease_owner=$2 FOR UPDATE SKIP LOCKED)", tenant, token, w.now().Add(w.leaseDuration()))
	return err
}

// Row locks fence queue transitions and record effects against a new owner.
func ownedIDs(ctx context.Context, tx pgx.Tx, tenant, token string, items []item) ([]string, error) {
	ids := make([]string, 0, len(items))
	for _, it := range items {
		ids = append(ids, it.id)
	}
	rows, err := tx.Query(ctx, `SELECT id FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND lease_owner=$2 AND id=ANY($3) ORDER BY id FOR UPDATE`, tenant, token, ids)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}
func (w *Worker) failGroup(ctx context.Context, tx pgx.Tx, tenant, token string, o *run.Origin, user string, items []item, message string) error {
	ids, err := ownedIDs(ctx, tx, tenant, token, items)
	if err != nil {
		return err
	}
	byID := make(map[string]item, len(items))
	for _, it := range items {
		byID[it.id] = it
	}
	fault := run.Error{StatusCode: faultCode, Message: message}
	now := w.now()
	// Before execution starts, the queue item identifies the interview across retries.
	// Its attempt count can include failures from earlier executions.
	logged := map[string]bool{}
	if o != nil {
		rows, err := tx.Query(ctx, `SELECT interview_guid FROM sc_flow.interview_failures
WHERE tenant_id=$1 AND definition_id=$2 AND source='scheduled-path' AND interview_guid=ANY($3)`, tenant, o.DefinitionID, ids)
		if err != nil {
			return err
		}
		previous, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		for _, id := range previous {
			logged[id] = true
		}
	}
	var failures []records.FlowFailure
	for _, id := range ids {
		it := byID[id]
		if o != nil && !logged[id] {
			o.RecordIDs = []string{it.record}
			f := o.Failure(0, id, fault, now)
			f.RunAs = user
			failures = append(failures, f)
		}
		if err := failItem(ctx, tx, tenant, it, fault, now); err != nil {
			return err
		}
	}
	return runlog.Record(ctx, tx, tenant, failures, w.ErrorMail)
}
func deleteItem(ctx context.Context, tx pgx.Tx, tenant, id string) error {
	_, e := tx.Exec(ctx, "DELETE FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND id=$2", tenant, id)
	return e
}
func failItem(ctx context.Context, tx pgx.Tx, tenant string, it item, fault run.Error, now time.Time) error {
	if it.kind == "workflow" || it.kind == "process" {
		if removed, err := dropReplaced(ctx, tx, tenant, it.id); err != nil || removed {
			return err
		}
	}
	msg := fault.StatusCode + ": " + fault.Message
	if it.attempts >= 5 {
		_, e := tx.Exec(ctx, `UPDATE sc_flow.scheduled_items SET state='failed',last_error=$3,lease_owner=NULL,lease_until=NULL,updated_at=$4 WHERE tenant_id=$1 AND id=$2`, tenant, it.id, msg, now)
		return e
	}
	due := now.Add((15 * time.Minute) << it.attempts)
	return setPending(ctx, tx, tenant, it.id, "last_error=$3,attempts=attempts+1,due_at=$4,updated_at=$5", msg, due, now)
}

// A concurrent save may already occupy the unique pending slot. Preserve both
// flow interviews. A replacement workflow item supersedes the claimed one.
func setPending(ctx context.Context, tx pgx.Tx, tenant, id, changes string, values ...any) error {
	args := append([]any{tenant, id}, values...)
	query := "UPDATE sc_flow.scheduled_items SET state='pending',lease_owner=NULL,lease_until=NULL," + changes
	const where = " WHERE tenant_id=$1 AND id=$2"
	err := pgx.BeginFunc(ctx, tx, func(sp pgx.Tx) error { _, err := sp.Exec(ctx, query+where, args...); return err })
	var conflict *pgconn.PgError
	if errors.As(err, &conflict) && conflict.Code == "23505" && conflict.ConstraintName == "scheduled_items_pending_path" {
		tag, delErr := tx.Exec(ctx, "DELETE FROM sc_flow.scheduled_items"+where+" AND kind='workflow'", tenant, id)
		if delErr != nil || tag.RowsAffected() != 0 {
			return delErr
		}
		_, err = tx.Exec(ctx, query+",pending_slot=id"+where, args...)
	}
	return err
}
