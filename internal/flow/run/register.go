package run

import "salescompel/internal/flow"

func init() {
	flow.RegisterType("Workflow", "")
	flow.RegisterType("InvocableProcess", "")
	flow.RegisterType("Flow", "")
	flow.RegisterType("AutoLaunchedFlow", "")
	flow.RegisterType("AutoLaunchedFlow", "RecordBeforeSave")
	flow.RegisterType("AutoLaunchedFlow", "RecordAfterSave")
	flow.RegisterType("AutoLaunchedFlow", "RecordBeforeDelete")
	flow.RegisterType("AutoLaunchedFlow", "Scheduled")
	for _, kind := range []string{"waits", "screens", "choices", "dynamicChoiceSets", "actionCalls", "subflows", "start", "variables", "constants", "formulas", "textTemplates", "assignments", "decisions", "loops", "recordCreates", "recordUpdates", "recordDeletes", "recordLookups", "customErrors"} {
		flow.Register(kind)
	}
}
