package metadata

import (
	"strings"

	"salescompel/internal/fieldtype"
)

// Plan 75 approval objects (docs/compat/plan-75-approval-processes.md,
// D75-06): the read-only ProcessDefinition over the deployed processes, and
// the request state the runtime writes. They are setup objects: no API write
// creates or deletes them, and their rows follow the target record's sharing
// (soql approval clause). Migration 0039 repeats these definitions for
// existing tenants; TestCatalogSeedParity keeps them in step.

// ProcessStatuses are the status values of an instance and a step.
var ProcessStatuses = []string{"Approved", "Fault", "Held", "NoResponse", "Pending", "Reassigned", "Rejected", "Removed", "Started"}

var approvalObjects = map[string]bool{"processdefinition": true, "processinstance": true, "processinstancestep": true,
	"processinstanceworkitem": true, "processinstancehistory": true}

// IsApprovalObject reports whether name is one of the approval objects.
func IsApprovalObject(name string) bool { return approvalObjects[strings.ToLower(name)] }

// IsApprovalWorkitem reports ProcessInstanceWorkitem, whose ActorId an admin
// or the current approver changes to reassign it (D75-12).
func IsApprovalWorkitem(name string) bool { return strings.EqualFold(name, "ProcessInstanceWorkitem") }

func approvalSetupObjects() []Object {
	id := Field{Name: "Id", Column: "id", Options: Options{Kind: fieldtype.Id}}
	ro := func(field, label, column string, k fieldtype.Kind, length int, nillable bool) Field {
		return setupField(field, label, column, k, length, nillable, false)
	}
	pick := func(field, label, column string, values []string, nillable bool) Field {
		f := setupPicklist(field, label, column, values, false)
		f.Nillable = nillable
		return f
	}
	user := func(field, label, column, relationship string, nillable bool) Field {
		return setupLookup(field, label, column, "User", relationship, "", "Restrict", nillable, false, false)
	}
	elapsed := func() []Field {
		var out []Field
		for _, unit := range []string{"Days", "Hours", "Minutes"} {
			f := ro("ElapsedTimeIn"+unit, "Elapsed Time In "+unit, "elapsed_time_in_"+strings.ToLower(unit), fieldtype.Number, 0, true)
			f.Precision, f.Scale = 18, 2
			out = append(out, f)
		}
		return out
	}
	audit := func() []Field {
		return []Field{
			ro("CreatedDate", "Created Date", "created_date", fieldtype.DateTime, 0, false),
			user("CreatedById", "Created By ID", "created_by_id", "CreatedBy", false),
			ro("LastModifiedDate", "Last Modified Date", "last_modified_date", fieldtype.DateTime, 0, false),
			user("LastModifiedById", "Last Modified By ID", "last_modified_by_id", "LastModifiedBy", false),
			ro("SystemModstamp", "System Modstamp", "system_modstamp", fieldtype.DateTime, 0, false),
		}
	}
	target := func(child string, nillable bool) Field {
		// The target list is every record object (resolvePolymorphic).
		return setupLookup("TargetObjectId", "Target Object ID", "target_object_id", "Account", "TargetObject", child, "", nillable, false, false)
	}
	instance := func(child string) Field {
		return setupLookup("ProcessInstanceId", "Process Instance ID", "process_instance_id", "ProcessInstance", "ProcessInstance", child, "Cascade", false, false, false)
	}
	actor := func(update bool) []Field {
		a := setupLookup("ActorId", "Actor ID", "actor_id", "User", "Actor", "", "Restrict", false, false, update)
		return []Field{a, setupLookup("OriginalActorId", "Original Actor ID", "original_actor_id", "User", "OriginalActor", "", "Restrict", false, false, false)}
	}
	comments := ro("Comments", "Comments", "comments", fieldtype.TextArea, 4000, true)

	name := ro("Name", "Name", "name", fieldtype.Text, 255, false)
	name.NameField = true
	definition := []Field{id, name,
		ro("DeveloperName", "Unique Name", "developer_name", fieldtype.Text, 80, false),
		ro("Description", "Description", "description", fieldtype.TextArea, 3000, true),
		pick("TableEnumOrId", "Related Object", "table_enum_or_id", nil, false),
		pick("State", "State", "state", []string{"Active", "Inactive", "Obsolete"}, false),
		pick("LockType", "Lock Type", "lock_type", []string{"Total", "Admin", "Owner", "Workitem", "Node", "none"}, false),
		pick("Type", "Type", "type", []string{"Approval", "State"}, false),
		ro("CreatedDate", "Created Date", "created_date", fieldtype.DateTime, 0, false),
		ro("LastModifiedDate", "Last Modified Date", "last_modified_date", fieldtype.DateTime, 0, false),
	}
	// TableEnumOrId names any object; its values are not listed.
	definition[4].PicklistValues, definition[4].RestrictedPicklist = nil, false
	processInstance := append([]Field{id,
		setupLookup("ProcessDefinitionId", "Approval Process ID", "process_definition_id", "ProcessDefinition", "ProcessDefinition", "", "Restrict", false, false, false),
		target("ProcessInstances", false),
		pick("Status", "Status", "status", ProcessStatuses, false),
		user("SubmittedById", "Submitted By ID", "submitted_by_id", "SubmittedBy", true),
		user("LastActorId", "Last Actor ID", "last_actor_id", "LastActor", true),
		ro("CompletedDate", "Completed Date", "completed_date", fieldtype.DateTime, 0, true),
	}, append(elapsed(), audit()...)...)
	step := append(append([]Field{id, instance("Steps")}, actor(false)...),
		pick("StepStatus", "Status", "step_status", ProcessStatuses, true), comments)
	step = append(step, append(elapsed(), audit()...)...)
	workitem := append(append([]Field{id, instance("Workitems")}, actor(true)...), elapsed()...)
	workitem = append(workitem, audit()...)
	pending := ro("IsPending", "Is Pending", "is_pending", fieldtype.Checkbox, 0, false)
	history := append(append([]Field{id, instance("StepsAndWorkitems")}, actor(false)...),
		comments, pending,
		pick("StepStatus", "Status", "step_status", ProcessStatuses, true),
		target("ProcessSteps", true),
		ro("RemindersSent", "Reminders Sent", "reminders_sent", fieldtype.Number, 0, true))
	history[len(history)-1].Type, history[len(history)-1].Digits = "int", 9
	history = append(history, append(elapsed(), audit()...)...)
	object := func(name, label, plural, table, prefix string, fields []Field, update bool) Object {
		return Object{Name: name, Label: label, PluralLabel: plural, Table: table, Prefix: prefix, Fields: fields, Updateable: update}
	}
	return []Object{
		object("ProcessDefinition", "Approval Process", "Approval Processes", "process_definitions", "04a", definition, false),
		object("ProcessInstance", "Approval Request", "Approval Requests", "process_instances", "04g", processInstance, false),
		object("ProcessInstanceStep", "Approval Step", "Approval Steps", "process_instance_steps", "04h", step, false),
		object("ProcessInstanceWorkitem", "Approval Work Item", "Approval Work Items", "process_instance_workitems", "04i", workitem, true),
		object("ProcessInstanceHistory", "Approval History", "Approval Histories", "process_instance_history", "", history, false),
	}
}
