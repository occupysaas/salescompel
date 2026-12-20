package run

import (
	"context"
	"fmt"
	"strings"
	"time"

	"salescompel/internal/flow"
	"salescompel/internal/metadata"
	"salescompel/internal/records"
)

type triggerFlow struct {
	name                    string
	version                 int
	key, label, op, problem string
	definitionID, versionID string
	location                *time.Location
	graph                   *flow.Graph
}

// flowsByObject maps a lower-case object name to definitions in execution order.
type flowsByObject map[string][]triggerFlow

// triggeredFlows is the one listing of active record-triggered flows and processes that
// the save stages share per transaction and catalog.
type triggeredFlows struct {
	before, after, deleting, processes flowsByObject
	catalog                            *metadata.Snapshot
	children                           map[string]childDefinition
	// By version id, the processes with waits that are active or have actions
	// waiting. The list outlives a save, so an active one counts before it has any.
	waiting      map[string]triggerFlow
	invalidWaits flowsByObject
}

func (f triggerFlow) runsOn(op string) bool {
	return !(op == "create" && f.op == "Update" || op == "update" && f.op == "Create")
}

func activeFlows(ctx context.Context, a *records.Automation) (*triggeredFlows, error) {
	cached, err := a.FlowDefinitions(func(c *metadata.Snapshot) (any, error) {
		rows, err := a.FlowTx().Query(ctx, `SELECT d.api_name,v.version_number,coalesce(v.label,''),
 coalesce(v.trigger_object,''),coalesce(v.record_trigger_type,''),coalesce(v.trigger_type,''),
 v.process_type,v.content,d.id,v.id,coalesce(s.time_zone_sid_key,'UTC'),v.version_number IS NOT DISTINCT FROM d.active_version
 FROM sc_catalog.flow_definitions d JOIN sc_catalog.flow_versions v
 ON (d.tenant_id,d.id)=(v.tenant_id,v.definition_id)
 LEFT JOIN sc_catalog.settings s ON s.tenant_id=d.tenant_id
 WHERE d.tenant_id=$1 AND (v.version_number=d.active_version AND (v.process_type='Workflow' OR (v.process_type='AutoLaunchedFlow' AND v.trigger_type IN ('RecordBeforeSave','RecordAfterSave','RecordBeforeDelete')))
 OR v.process_type='Workflow' AND v.id IN (SELECT version_id FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND kind='process' AND state IN ('pending','running')))
 ORDER BY CASE WHEN v.process_type='Workflow' THEN lower(d.api_name COLLATE "C") END,
 CASE WHEN v.trigger_order<=1000 THEN 0 WHEN v.trigger_order IS NULL THEN 1 ELSE 2 END,
 v.trigger_order, CASE WHEN v.trigger_order IS NULL THEN v.deployed_at END, lower(d.api_name COLLATE "C") COLLATE "C"`, c.Tenant)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		list := &triggeredFlows{catalog: c, invalidWaits: flowsByObject{}, children: map[string]childDefinition{}, waiting: map[string]triggerFlow{}, before: flowsByObject{}, after: flowsByObject{}, deleting: flowsByObject{}, processes: flowsByObject{}}
		for rows.Next() {
			var f triggerFlow
			var object, trigger, processType, zone string
			var content []byte
			var active bool
			if err := rows.Scan(&f.name, &f.version, &f.label, &object, &f.op, &trigger, &processType, &content, &f.definitionID, &f.versionID, &zone, &active); err != nil {
				return nil, err
			}
			f.key = fmt.Sprintf("%s#%d", f.name, f.version)
			g, report := flow.Compile(c, content)
			f.graph = g
			if report.Supported && g.Trigger != nil && len(g.Trigger.Paths)+len(g.Trigger.Waits) > 0 {
				f.location = flow.OrgLocation(zone)
				if len(g.Trigger.Waits) > 0 {
					list.waiting[f.versionID] = f
				}
			}
			if !report.Supported {
				var reasons []string
				for _, r := range report.Reasons {
					reasons = append(reasons, r.Message)
				}
				f.problem = "The flow can't run: " + strings.Join(reasons, "; ")
			}
			target := list.before
			switch {
			case processType == "Workflow":
				target = list.processes
				if report.Supported {
					object = g.Trigger.Object
					if !g.Trigger.OnUpdate {
						f.op = "Create"
					}
				} else {
					var createOnly, hasWaits bool
					object, createOnly, hasWaits = flow.StoredProcessTrigger(content)
					if createOnly {
						f.op = "Create"
					}
					if hasWaits {
						key := strings.ToLower(object)
						list.invalidWaits[key] = append(list.invalidWaits[key], f)
					}
				}
			case trigger == "RecordAfterSave":
				target = list.after
			case trigger == "RecordBeforeDelete":
				target = list.deleting
			}
			if active {
				object = strings.ToLower(object)
				target[object] = append(target[object], f)
			}
		}
		return list, rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return cached.(*triggeredFlows), nil
}
