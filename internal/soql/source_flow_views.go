package soql

import (
	"strings"

	"salescompel/internal/metadata"
)

// Flow view sources (Plan 66). FlowDefinitionView and FlowVersionView read
// sc_catalog.flow_definitions and flow_versions (migration 0032). Like every
// other source, each row carries tenant_id and id; the compiled query keeps
// only the running tenant's rows, and the tables' row-level security applies
// as well. Each column is named as the field's Column in
// internal/metadata/flow_views.go. The values follow the design's
// "SOQL: FlowDefinitionView and FlowVersionView" (G5, G8):
//
//   - a definition's latest version is its highest number;
//   - ActiveVersionId is the version whose number is active_version, or null;
//   - IsActive: a version runs and it is the latest; IsOutOfDate: a version
//     runs and it is not the latest;
//   - Label and Description come from the definition, else the latest version;
//   - a version's Status is Active when it runs, else Draft.

const flowDefinitionViewSource = `(SELECT d.tenant_id,d.id,d.id AS durable_id,d.api_name,
 coalesce(d.label,l.label) AS label,coalesce(d.description,l.description) AS description,
 a.id AS active_version_id,l.id AS latest_version_id,
 coalesce(d.active_version IS NOT NULL AND d.active_version=l.version_number,false) AS is_active,
 coalesce(d.active_version IS NOT NULL AND d.active_version<>l.version_number,false) AS is_out_of_date,
 l.process_type,l.trigger_type,l.record_trigger_type,l.trigger_order,l.version_number,l.api_version
 FROM sc_catalog.flow_definitions d
 LEFT JOIN LATERAL (SELECT v.id,v.version_number,v.label,v.description,v.process_type,v.trigger_type,
  v.record_trigger_type,v.trigger_order,v.api_version FROM sc_catalog.flow_versions v
  WHERE v.tenant_id=d.tenant_id AND v.definition_id=d.id ORDER BY v.version_number DESC LIMIT 1) l ON true
 LEFT JOIN sc_catalog.flow_versions a ON a.tenant_id=d.tenant_id AND a.definition_id=d.id AND a.version_number=d.active_version)`

const flowVersionViewSource = `(SELECT v.tenant_id,v.id,v.id AS durable_id,v.definition_id AS flow_definition_view_id,
 v.version_number,CASE WHEN d.active_version=v.version_number THEN 'Active' ELSE 'Draft' END AS status,
 v.label,v.description,v.process_type,v.run_in_mode,v.api_version
 FROM sc_catalog.flow_versions v
 JOIN sc_catalog.flow_definitions d ON d.tenant_id=v.tenant_id AND d.id=v.definition_id)`

// flowViewSource is the source of a flow view, by its API name.
func flowViewSource(name string) string {
	if strings.EqualFold(name, metadata.FlowVersionViewObject) {
		return flowVersionViewSource
	}
	return flowDefinitionViewSource
}
