package run

import (
	"context"
	"fmt"
	"strings"

	"salescompel/internal/flow"
	"salescompel/internal/metadata"
	"salescompel/internal/records"
)

type beforeFlow struct {
	key, label, op, problem string
	graph                   *flow.Graph
}
type beforeFlows map[string][]beforeFlow

func activeBefore(ctx context.Context, a *records.Automation) (beforeFlows, error) {
	cached, err := a.FlowDefinitions(func(c *metadata.Snapshot) (any, error) {
		rows, err := a.FlowTx().Query(ctx, `SELECT d.api_name,v.version_number,coalesce(v.label,''),v.trigger_object,v.record_trigger_type,v.content
 FROM sc_catalog.flow_definitions d JOIN sc_catalog.flow_versions v
 ON (d.tenant_id,d.id,d.active_version)=(v.tenant_id,v.definition_id,v.version_number)
 WHERE d.tenant_id=$1 AND v.process_type='AutoLaunchedFlow' AND v.trigger_type='RecordBeforeSave'
 ORDER BY CASE WHEN v.trigger_order<=1000 THEN 0 WHEN v.trigger_order IS NULL THEN 1 ELSE 2 END,
 v.trigger_order, CASE WHEN v.trigger_order IS NULL THEN v.deployed_at END, lower(d.api_name COLLATE "C") COLLATE "C"`, c.Tenant)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		list := beforeFlows{}
		for rows.Next() {
			var f beforeFlow
			var name, object string
			var version int
			var content []byte
			if err := rows.Scan(&name, &version, &f.label, &object, &f.op, &content); err != nil {
				return nil, err
			}
			f.key = fmt.Sprintf("%s#%d", name, version)
			g, report := flow.Compile(c, content)
			f.graph = g
			if !report.Supported {
				var reasons []string
				for _, r := range report.Reasons {
					reasons = append(reasons, r.Message)
				}
				f.problem = "The flow can't run: " + strings.Join(reasons, "; ")
			}
			object = strings.ToLower(object)
			list[object] = append(list[object], f)
		}
		return list, rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return cached.(beforeFlows), nil
}
