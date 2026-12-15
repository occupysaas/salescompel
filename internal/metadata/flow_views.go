package metadata

import (
	"strings"

	"salescompel/internal/fieldtype"
)

// Flow views (Plan 66). FlowDefinitionView and FlowVersionView are read-only
// query objects over sc_catalog.flow_definitions and flow_versions
// (migration 0032). No stored definition carries them: the catalog adds them
// when it loads, as it adds RecentlyViewed (view_dates.go), and their query
// source is in internal/soql (source_flow_views.go). The fields are the ones
// this plan can fill, from D3 and D4 of
// docs/compat/plan-66-flow-storage-activation.md; the others are gaps there.

// API names of the flow views.
const (
	FlowDefinitionViewObject = "FlowDefinitionView"
	FlowVersionViewObject    = "FlowVersionView"
)

// IsFlowView reports FlowDefinitionView and FlowVersionView.
func IsFlowView(name string) bool {
	return strings.EqualFold(name, FlowDefinitionViewObject) || strings.EqualFold(name, FlowVersionViewObject)
}

// The tables the views read (migration 0032).
const (
	flowViewsSchema      = "sc_catalog"
	flowDefinitionsTable = "flow_definitions"
	flowVersionsTable    = "flow_versions"
)

// Field sizes of the view fields.
const (
	flowViewTextLength    = 255
	flowViewIDLength      = 18
	flowViewNumberDigits  = 9
	flowViewVersionLength = 40
)

func flowText(name, label, column string, length int) Field {
	return Complete(setupField(name, label, column, fieldtype.Text, length, true, false))
}

func flowNumber(name, label, column string) Field {
	f := setupField(name, label, column, fieldtype.Number, 0, true, false)
	f.Type, f.Digits = "int", flowViewNumberDigits
	return Complete(f)
}

func flowCheckbox(name, label, column string) Field {
	return Complete(setupField(name, label, column, fieldtype.Checkbox, 0, false, false))
}

func flowID(label string) Field {
	return Complete(Field{Name: "Id", Label: label, Column: "id", Options: Options{Kind: fieldtype.Id}})
}

// FlowDefinitionViewFields lists the FlowDefinitionView fields (D3).
func FlowDefinitionViewFields() []Field {
	return []Field{
		flowID("Flow Definition View ID"),
		flowText("DurableId", "Durable Identifier", "durable_id", flowViewIDLength),
		flowText("ApiName", "API Name", "api_name", flowViewTextLength),
		flowText("Label", "Label", "label", flowViewTextLength),
		Complete(setupField("Description", "Description", "description", fieldtype.TextArea, flowViewTextLength, true, false)),
		flowText("ActiveVersionId", "Active Version ID", "active_version_id", flowViewIDLength),
		flowText("LatestVersionId", "Latest Version ID", "latest_version_id", flowViewIDLength),
		flowCheckbox("IsActive", "Is Active", "is_active"),
		flowCheckbox("IsOutOfDate", "Is Out of Date", "is_out_of_date"),
		flowText("ProcessType", "Process Type", "process_type", flowViewVersionLength),
		flowText("TriggerType", "Trigger Type", "trigger_type", flowViewVersionLength),
		flowText("RecordTriggerType", "Record Trigger Type", "record_trigger_type", flowViewVersionLength),
		flowNumber("TriggerOrder", "Trigger Order", "trigger_order"),
		flowNumber("VersionNumber", "Version Number", "version_number"),
		flowText("ApiVersion", "API Version", "api_version", flowViewVersionLength),
	}
}

// FlowVersionViewFields lists the FlowVersionView fields (D4).
// FlowDefinitionViewId is an ID with no relationship.
func FlowVersionViewFields() []Field {
	return []Field{
		flowID("Flow Version View ID"),
		flowText("DurableId", "Durable Identifier", "durable_id", flowViewIDLength),
		Complete(setupField("FlowDefinitionViewId", "Flow Definition View ID", "flow_definition_view_id", fieldtype.Id, flowViewIDLength, false, false)),
		flowNumber("VersionNumber", "Version Number", "version_number"),
		flowText("Status", "Status", "status", flowViewVersionLength),
		flowText("Label", "Label", "label", flowViewTextLength),
		Complete(setupField("Description", "Description", "description", fieldtype.TextArea, flowViewTextLength, true, false)),
		flowText("ProcessType", "Process Type", "process_type", flowViewVersionLength),
		flowText("RunInMode", "Run In Mode", "run_in_mode", flowViewVersionLength),
		flowText("ApiVersion", "API Version", "api_version", flowViewVersionLength),
	}
}

// FlowViews returns the two flow view objects of tenant. They are queryable
// and nothing else: no key prefix, no search, no writes, no retrieve by ID
// (O1: describe says retrieveable false), no child relationships.
// Object.Retrieveable is set only here; nil leaves it out of describe.
func FlowViews(tenant string) []Object {
	no := false
	view := func(id, name, label, table string, fields []Field) Object {
		return Object{
			ID: id, Tenant: tenant, Name: name, Label: label, PluralLabel: label,
			Standard: true, Queryable: true, Retrieveable: &no, Prefix: "",
			Schema: flowViewsSchema, Table: table, Fields: fields,
		}
	}
	return []Object{
		view("flow-definition-view", FlowDefinitionViewObject, "Flow Definition View", flowDefinitionsTable, FlowDefinitionViewFields()),
		view("flow-version-view", FlowVersionViewObject, "Flow Version View", flowVersionsTable, FlowVersionViewFields()),
	}
}

// addFlowViews gives the loaded catalog the flow views it does not have yet.
func addFlowViews(s *Snapshot) {
	for _, o := range FlowViews(s.Tenant) {
		if _, err := s.Object(o.Name); err == nil {
			continue
		}
		s.Objects = append(s.Objects, o)
	}
}
