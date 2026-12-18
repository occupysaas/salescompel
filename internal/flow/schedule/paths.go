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
	"salescompel/internal/metadata"
	"salescompel/internal/records"
)

func (w *Worker) process(ctx context.Context, tenant, token string, k pathKey, items []item) error {
	var path *flow.ScheduledPath
	var user string
	e := w.scoped(ctx, tenant, func(tx pgx.Tx) error {
		var content []byte
		e := tx.QueryRow(ctx, `SELECT v.content,coalesce(u.id,v.deployed_by) FROM sc_catalog.flow_definitions d JOIN sc_catalog.flow_versions v
 ON (d.tenant_id,d.id,d.active_version)=(v.tenant_id,v.definition_id,v.version_number)
 LEFT JOIN sc_setup.users u ON u.tenant_id=d.tenant_id AND u.id=$3 AND u.is_active
 WHERE d.tenant_id=$1 AND d.id=$2`, tenant, k.definition, k.user).Scan(&content, &user)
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
				return fmt.Errorf("active flow %s: %v", k.definition, r.Reasons)
			}
			if g.Trigger != nil {
				for _, p := range g.Trigger.Paths {
					if p.Async && k.kind == "async" || !p.Async && k.kind == "path" && p.Name == k.path {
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
	for chunk := range slices.Chunk(items, path.BatchSize) {
		e = w.Records.Within(ctx, tenant, user, func(tx *records.Tx) error {
			ctx, a := tx.Automation(ctx)
			db := a.FlowTx()
			var ids []string
			for _, it := range chunk {
				ids = append(ids, it.id)
			}
			// Hold the fenced queue rows until their record effects commit. A reclaimer
			// skips these locks, and an old owner ignores rows already reclaimed.
			rows, e := db.Query(ctx, `SELECT id FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND lease_owner=$2 AND id=ANY($3) ORDER BY id FOR UPDATE`, tenant, token, ids)
			if e != nil {
				return e
			}
			locked, e := pgx.CollectRows(rows, pgx.RowTo[string])
			if e != nil {
				return e
			}
			owned := make(map[string]bool, len(locked))
			for _, id := range locked {
				owned[id] = true
			}
			var recs []map[string]any
			var live []item
			active := map[string]bool{}
			for _, it := range chunk {
				if !owned[it.id] {
					continue
				}
				rec, e := a.StoredRecord(ctx, path.Graph.Trigger.Object, it.record)
				var api *records.APIError
				if errors.As(e, &api) && api.Status == 404 || rec["IsDeleted"] == true {
					if e := deleteItem(ctx, db, tenant, it.id); e != nil {
						return e
					}
					continue
				}
				if e != nil {
					return e
				}
				recs = append(recs, rec)
				live = append(live, it)
				active[it.record] = true
			}
			if len(live) == 0 {
				return nil
			}
			if path.Async {
				ctx = records.WithRunningAsync(ctx, k.definition, active)
			}
			results, e := run.RunScheduled(ctx, tx, path.Graph, recs, w.now())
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
		if e != nil {
			return e
		}
	}
	return nil
}
func deleteItem(ctx context.Context, tx pgx.Tx, tenant, id string) error {
	_, e := tx.Exec(ctx, "DELETE FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND id=$2", tenant, id)
	return e
}
func failItem(ctx context.Context, tx pgx.Tx, tenant string, it item, fault run.Error, now time.Time) error {
	msg := fault.StatusCode + ": " + fault.Message
	if it.attempts >= 5 {
		_, e := tx.Exec(ctx, `UPDATE sc_flow.scheduled_items SET state='failed',last_error=$3,lease_owner=NULL,lease_until=NULL,updated_at=$4 WHERE tenant_id=$1 AND id=$2`, tenant, it.id, msg, now)
		return e
	}
	due := now.Add((15 * time.Minute) << it.attempts)
	return setPending(ctx, tx, tenant, it.id, "last_error=$3,attempts=attempts+1,due_at=$4,updated_at=$5", msg, due, now)
}

// A concurrent save may already occupy the unique pending slot. Preserve both
// interviews in that case, including their independent due times and users.
func setPending(ctx context.Context, tx pgx.Tx, tenant, id, changes string, values ...any) error {
	args := append([]any{tenant, id}, values...)
	query := "UPDATE sc_flow.scheduled_items SET state='pending',lease_owner=NULL,lease_until=NULL," + changes
	const where = " WHERE tenant_id=$1 AND id=$2"
	err := pgx.BeginFunc(ctx, tx, func(sp pgx.Tx) error { _, err := sp.Exec(ctx, query+where, args...); return err })
	var conflict *pgconn.PgError
	if errors.As(err, &conflict) && conflict.Code == "23505" && conflict.ConstraintName == "scheduled_items_pending_path" {
		_, err = tx.Exec(ctx, query+",pending_slot=id"+where, args...)
	}
	return err
}
