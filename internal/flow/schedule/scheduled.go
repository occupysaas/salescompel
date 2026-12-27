package schedule

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/flow"
	"salescompel/internal/flow/run"
	"salescompel/internal/flow/runlog"
	"salescompel/internal/metadata"
	"salescompel/internal/recordid"
	"salescompel/internal/records"
)

const activeSchedules = ` FROM sc_catalog.flow_definitions d JOIN sc_catalog.flow_versions v
 ON (d.tenant_id,d.id,d.active_version)=(v.tenant_id,v.definition_id,v.version_number)
 LEFT JOIN sc_catalog.settings s ON s.tenant_id=d.tenant_id
 WHERE d.tenant_id=$1 AND v.trigger_type='Scheduled'`

type scheduleVersion struct {
	definition, version, user, zone string
	content                         []byte
}

func maintainSchedules(ctx context.Context, tx pgx.Tx, tenant string, now time.Time) error {
	// Serialize maintenance so concurrent observers create only one pending row.
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1,70))", tenant); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `WITH pruned AS (DELETE FROM sc_flow.process_cancellations c WHERE c.tenant_id=$1
 AND NOT EXISTS (SELECT FROM sc_flow.scheduled_items i WHERE i.tenant_id=c.tenant_id AND i.id=c.item_id AND i.state IN ('pending','running')))
 DELETE FROM sc_flow.scheduled_items i WHERE i.tenant_id=$1 AND i.kind='schedule'
 AND NOT EXISTS (SELECT 1`+activeSchedules+` AND (d.id,v.id)=(i.definition_id,i.version_id))`, tenant)
	if err != nil {
		return err
	}
	if err := advanceFailedSchedules(ctx, tx, tenant, now); err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT d.id,v.id,v.deployed_by,coalesce(s.time_zone_sid_key,'UTC'),v.content`+activeSchedules+`
 AND NOT EXISTS (SELECT 1 FROM sc_flow.scheduled_items i WHERE i.tenant_id=d.tenant_id AND i.kind='schedule' AND (i.definition_id,i.version_id)=(d.id,v.id)) ORDER BY d.id`, tenant)
	if err != nil {
		return err
	}
	missing, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (scheduleVersion, error) {
		var v scheduleVersion
		err := row.Scan(&v.definition, &v.version, &v.user, &v.zone, &v.content)
		return v, err
	})
	if err != nil || len(missing) == 0 {
		return err
	}
	catalog, err := metadata.Load(ctx, tx, tenant)
	if err != nil {
		return err
	}
	for _, v := range missing {
		g, r := flow.Compile(&catalog, v.content)
		if !r.Supported || g.Schedule == nil {
			continue
		}
		due, ok := flow.NextOccurrence(*g.Schedule, now.Add(-time.Nanosecond), flow.OrgLocation(v.zone))
		if !ok {
			continue
		}
		id, err := recordid.New("0SI")
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO sc_flow.scheduled_items (tenant_id,id,kind,definition_id,version_id,path_name,run_as,due_at,schedule_frequency,schedule_start_date,schedule_start_time)
 VALUES ($1,$2,'schedule',$3,$4,'',$5,$6,$7,$8,$9)`, tenant, id, v.definition, v.version, v.user, due, g.Schedule.Frequency, g.Schedule.StartDate, g.Schedule.StartTime)
		if err != nil {
			return err
		}
	}
	return nil
}

func (w *Worker) runSchedule(ctx context.Context, tenant, token string, k pathKey, it item) error {
	o := run.Origin{DefinitionID: k.definition, Source: "schedule"}
	var graph *flow.Graph
	var zone string
	var cadence flow.Schedule
	var selected, runnable bool
	err := w.scoped(ctx, tenant, func(tx pgx.Tx) error {
		var content []byte
		err := tx.QueryRow(ctx, `SELECT v.id,v.version_number,d.api_name,v.content,coalesce(s.time_zone_sid_key,'UTC'),i.schedule_frequency,i.schedule_start_date,i.schedule_start_time,i.schedule_records IS NOT NULL,
 EXISTS (SELECT 1 FROM sc_setup.users u WHERE u.tenant_id=i.tenant_id AND u.id=i.run_as AND u.is_active)
 FROM sc_flow.scheduled_items i JOIN sc_catalog.flow_versions v ON (v.tenant_id,v.definition_id,v.id)=(i.tenant_id,i.definition_id,i.version_id)
 JOIN sc_catalog.flow_definitions d ON (d.tenant_id,d.id,d.active_version)=(v.tenant_id,v.definition_id,v.version_number)
 LEFT JOIN sc_catalog.settings s ON s.tenant_id=d.tenant_id
 WHERE i.tenant_id=$1 AND i.id=$2 AND i.lease_owner=$3 FOR UPDATE OF i`, tenant, it.id, token).Scan(&o.VersionID, &o.Version, &o.FlowName, &content, &zone, &cadence.Frequency, &cadence.StartDate, &cadence.StartTime, &selected, &runnable)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		failStart := func(message, lastError string) error {
			now := w.now()
			f := o.Failure(0, "", run.Error{StatusCode: faultCode, Message: message}, now)
			f.RunAs = k.user
			if err := runlog.Record(ctx, tx, tenant, []records.FlowFailure{f}, w.ErrorMail); err != nil {
				return err
			}
			return finishSchedule(ctx, tx, tenant, it.id, cadence, zone, lastError, now)
		}
		if !runnable {
			const reason = "The active flow deployer is not available"
			return failStart(reason, faultCode+": "+reason)
		}
		catalog, err := metadata.Load(ctx, tx, tenant)
		if err != nil {
			return err
		}
		g, r := flow.Compile(&catalog, content)
		if !r.Supported || g.Schedule == nil {
			fault := fmt.Sprintf("active Scheduled flow %s: %v", k.definition, r.Reasons)
			return failStart(fault, fault)
		}
		graph = g
		return nil
	})
	if err != nil || graph == nil {
		return err
	}

	now := w.now()
	object := graph.Schedule.Object
	if object != "" && !selected {
		err = w.Records.Within(ctx, tenant, k.user, func(tx *records.Tx) error {
			_, a := tx.Automation(ctx)
			db := a.FlowTx()
			ids, err := ownedIDs(ctx, db, tenant, token, []item{it})
			if err != nil || len(ids) == 0 {
				return err
			}
			matches, err := scheduleRecordIDs(ctx, tx, graph, now)
			if err != nil {
				return err
			}
			_, err = db.Exec(ctx, `UPDATE sc_flow.scheduled_items SET schedule_records=$3,last_error=NULL,lease_until=$4 WHERE tenant_id=$1 AND id=$2`, tenant, it.id, matches, w.now().Add(w.leaseDuration()))
			return err
		})
		if err != nil {
			return err
		}
	}
	if graph.Callouts {
		return w.runScheduleCallouts(ctx, tenant, token, k, it, graph, o, cadence, zone, now)
	}

	for {
		final := false
		err = w.Records.Within(ctx, tenant, k.user, func(tx *records.Tx) error {
			ctx, a := tx.Automation(ctx)
			db := a.FlowTx()
			var ids []string
			err := db.QueryRow(ctx, `SELECT i.schedule_records[i.schedule_offset+1:i.schedule_offset+200],
 coalesce(i.schedule_offset+200>=cardinality(i.schedule_records),true)
 FROM sc_flow.scheduled_items i WHERE i.tenant_id=$1 AND i.id=$2 AND i.lease_owner=$3
 AND EXISTS (SELECT 1`+activeSchedules+` AND (d.id,v.id)=(i.definition_id,i.version_id)) FOR UPDATE OF i`, tenant, it.id, token).Scan(&ids, &final)
			if errors.Is(err, pgx.ErrNoRows) {
				final = true
				return nil
			}
			if err != nil {
				return err
			}

			fault, err := executeScheduleBatch(ctx, tx, a, graph, o, ids, now)
			if err != nil {
				return err
			}
			completed := w.now()
			if !final {
				_, err = db.Exec(ctx, `UPDATE sc_flow.scheduled_items SET schedule_offset=schedule_offset+200,
 last_error=coalesce(NULLIF($3,''),last_error),lease_until=$4 WHERE tenant_id=$1 AND id=$2`, tenant, it.id, fault, completed.Add(w.leaseDuration()))
				return err
			}
			return finishSchedule(ctx, db, tenant, it.id, cadence, zone, fault, completed)
		})
		if err != nil || final {
			return err
		}
	}
}

func finishSchedule(ctx context.Context, db pgx.Tx, tenant, id string, cadence flow.Schedule, zone, fault string, completed time.Time) error {
	if cadence.Frequency == "Once" {
		return deleteItem(ctx, db, tenant, id)
	}
	next, ok := flow.NextOccurrence(cadence, completed, flow.OrgLocation(zone))
	if !ok {
		return fmt.Errorf("no next occurrence for schedule %s", id)
	}
	_, err := db.Exec(ctx, `UPDATE sc_flow.scheduled_items SET due_at=$3,state='pending',
 last_error=CASE WHEN schedule_offset=0 THEN NULLIF($4,'') ELSE coalesce(NULLIF($4,''),last_error) END,
 schedule_offset=0,schedule_records=NULL,reclaims=0,lease_owner=NULL,lease_until=NULL,updated_at=$5 WHERE tenant_id=$1 AND id=$2`, tenant, id, next, fault, completed)
	return err
}

// Select the occurrence's membership before executing any flow writes. Page the
// system-mode read independently of the governor budget for each interview batch.
func scheduleRecordIDs(ctx context.Context, tx *records.Tx, g *flow.Graph, now time.Time) ([]string, error) {
	fields := []string{"Id"}
	if len(g.Schedule.Filters) > 0 {
		for ref, f := range g.Fields {
			if strings.HasPrefix(ref, "$Record.") && !slices.Contains(fields, f.Name) {
				fields = append(fields, f.Name)
			}
		}
		slices.Sort(fields)
	}
	selectFrom := "SELECT " + strings.Join(fields, ",") + " FROM " + g.Schedule.Object
	ids := []string{}
	var after string
	for {
		pageCtx, a := tx.Automation(records.BeginUnit(ctx))
		q := selectFrom
		if after != "" {
			q += " WHERE Id > '" + after + "'"
		}
		rs, err := a.Query(pageCtx, records.ModeSystem, q+" ORDER BY Id LIMIT 1000")
		if err != nil {
			return nil, err
		}
		for _, rec := range rs.Records {
			after = rec["Id"].(string)
			ok, err := run.ScheduleMatches(pageCtx, a, g, rec, now)
			if err != nil {
				return nil, err
			}
			if ok {
				ids = append(ids, after)
			}
		}
		if len(rs.Records) < 1000 {
			return ids, nil
		}
	}
}

func executeScheduleBatch(ctx context.Context, tx *records.Tx, a *records.Automation, graph *flow.Graph, o run.Origin, ids []string, now time.Time) (string, error) {
	object := graph.Schedule.Object
	var recs []map[string]any
	if object == "" {
		recs = []map[string]any{nil}
	}
	for _, id := range ids {
		rec, err := a.StoredRecord(ctx, object, id)
		var api *records.APIError
		if errors.As(err, &api) && api.Status == 404 || rec["IsDeleted"] == true {
			continue
		}
		if err != nil {
			return "", err
		}
		o.RecordIDs = append(o.RecordIDs, id)
		recs = append(recs, rec)
	}

	if len(recs) > 0 {
		results, err := run.RunScheduled(ctx, tx, graph, o, recs, now)
		if err != nil {
			return "", err
		}
		for _, r := range results {
			if len(r.Errors) > 0 {
				f := r.Errors[0]
				return f.StatusCode + ": " + f.Message, nil
			}
		}
	}
	return "", nil
}
