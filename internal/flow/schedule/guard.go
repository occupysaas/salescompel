package schedule

import (
	"context"
	"fmt"
	"log"
	"runtime/debug"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/flow"
)

// processGuarded runs one claimed group. A panic in it (a flow or runtime bug)
// is logged with its stack and fails the group's items the way a fault does:
// path items retry with backoff, a schedule moves to its next occurrence.
func (w *Worker) processGuarded(ctx context.Context, tenant, token string, k pathKey, items []item) (err error) {
	defer func() {
		r := recover()
		if r == nil {
			return
		}
		log.Printf("schedule worker %s: panic in %s work of flow %s: %v\n%s", w.Name, k.kind, k.definition, r, debug.Stack())
		cleanup, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		message := fmt.Sprintf("internal error: %v", r)
		err = w.scoped(cleanup, tenant, func(tx pgx.Tx) error {
			if k.kind == "schedule" {
				return w.faultSchedules(cleanup, tx, tenant, token, items, faultCode+": "+message)
			}
			return w.failGroup(cleanup, tx, tenant, token, nil, "", items, message)
		})
	}()
	return w.process(ctx, tenant, token, k, items)
}

const faultCode = "CANNOT_EXECUTE_FLOW_TRIGGER"

func (w *Worker) faultSchedules(ctx context.Context, tx pgx.Tx, tenant, token string, items []item, fault string) error {
	ids, err := ownedIDs(ctx, tx, tenant, token, items)
	if err != nil {
		return err
	}
	for _, id := range ids {
		cadence, zone, err := scheduleCadence(ctx, tx, tenant, id)
		if err != nil {
			return err
		}
		if err := finishSchedule(ctx, tx, tenant, id, cadence, zone, fault, w.now()); err != nil {
			return err
		}
	}
	return nil
}

func scheduleCadence(ctx context.Context, tx pgx.Tx, tenant, id string) (flow.Schedule, string, error) {
	var c flow.Schedule
	var zone string
	err := tx.QueryRow(ctx, `SELECT coalesce(i.schedule_frequency,''),coalesce(i.schedule_start_date,''),coalesce(i.schedule_start_time,''),coalesce(s.time_zone_sid_key,'UTC')
 FROM sc_flow.scheduled_items i LEFT JOIN sc_catalog.settings s ON s.tenant_id=i.tenant_id WHERE i.tenant_id=$1 AND i.id=$2`, tenant, id).Scan(&c.Frequency, &c.StartDate, &c.StartTime, &zone)
	return c, zone, err
}

// advanceFailedSchedules moves a failed recurring schedule row to its next
// occurrence, keeping its error, so the schedule keeps running. A failed Once
// row stays failed: it has no next occurrence.
func advanceFailedSchedules(ctx context.Context, tx pgx.Tx, tenant string, now time.Time) error {
	rows, err := tx.Query(ctx, `SELECT id FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND kind='schedule' AND state='failed' AND schedule_frequency<>'Once' ORDER BY id`, tenant)
	if err != nil {
		return err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return err
	}
	for _, id := range ids {
		cadence, zone, err := scheduleCadence(ctx, tx, tenant, id)
		if err != nil {
			return err
		}
		next, ok := flow.NextOccurrence(cadence, now, flow.OrgLocation(zone))
		if !ok {
			continue
		}
		_, err = tx.Exec(ctx, `UPDATE sc_flow.scheduled_items SET state='pending',due_at=$3,schedule_offset=0,schedule_records=NULL,
 reclaims=0,attempts=0,lease_owner=NULL,lease_until=NULL,updated_at=$4 WHERE tenant_id=$1 AND id=$2`, tenant, id, next, now)
		if err != nil {
			return err
		}
	}
	return nil
}
