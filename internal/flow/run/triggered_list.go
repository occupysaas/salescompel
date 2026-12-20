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

// flowsByObject maps a lower-case object name to its flows in D68-02a order.
type flowsByObject map[string][]triggerFlow

// triggeredFlows is the one listing of active record-triggered flows that
// before-save, after-save and before-delete slots share per transaction and
// catalog.
type triggeredFlows struct {
	before, after, deleting flowsByObject
	catalog                 *metadata.Snapshot
	children                map[string]childDefinition
}

func (f triggerFlow) runsOn(op string) bool {
	return !(op == "create" && f.op == "Update" || op == "update" && f.op == "Create")
}

func activeFlows(ctx context.Context, a *records.Automation) (*triggeredFlows, error) {
	cached, err := a.FlowDefinitions(func(c *metadata.Snapshot) (any, error) {
		rows, err := a.FlowTx().Query(ctx, `SELECT d.api_name,v.version_number,coalesce(v.label,''),v.trigger_object,v.record_trigger_type,v.trigger_type,v.content,d.id,v.id,coalesce(s.time_zone_sid_key,'UTC')
 FROM sc_catalog.flow_definitions d JOIN sc_catalog.flow_versions v
 ON (d.tenant_id,d.id,d.active_version)=(v.tenant_id,v.definition_id,v.version_number)
 LEFT JOIN sc_catalog.settings s ON s.tenant_id=d.tenant_id
 WHERE d.tenant_id=$1 AND v.process_type='AutoLaunchedFlow' AND v.trigger_type IN ('RecordBeforeSave','RecordAfterSave','RecordBeforeDelete')
 ORDER BY CASE WHEN v.trigger_order<=1000 THEN 0 WHEN v.trigger_order IS NULL THEN 1 ELSE 2 END,
 v.trigger_order, CASE WHEN v.trigger_order IS NULL THEN v.deployed_at END, lower(d.api_name COLLATE "C") COLLATE "C"`, c.Tenant)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		list := &triggeredFlows{catalog: c, children: map[string]childDefinition{}, before: flowsByObject{}, after: flowsByObject{}, deleting: flowsByObject{}}
		for rows.Next() {
			var f triggerFlow
			var name, object, trigger, zone string
			var version int
			var content []byte
			if err := rows.Scan(&name, &version, &f.label, &object, &f.op, &trigger, &content, &f.definitionID, &f.versionID, &zone); err != nil {
				return nil, err
			}
			f.name, f.version = name, version
			f.key = fmt.Sprintf("%s#%d", name, version)
			g, report := flow.Compile(c, content)
			f.graph = g
			if report.Supported && g.Trigger != nil && len(g.Trigger.Paths) > 0 {
				f.location = flow.OrgLocation(zone)
			}
			if !report.Supported {
				var reasons []string
				for _, r := range report.Reasons {
					reasons = append(reasons, r.Message)
				}
				f.problem = "The flow can't run: " + strings.Join(reasons, "; ")
			}
			object = strings.ToLower(object)
			target := list.before
			switch trigger {
			case "RecordAfterSave":
				target = list.after
			case "RecordBeforeDelete":
				target = list.deleting
			}
			target[object] = append(target[object], f)
		}
		return list, rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return cached.(*triggeredFlows), nil
}
