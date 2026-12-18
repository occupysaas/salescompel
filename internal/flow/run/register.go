package run

import "salescompel/internal/flow"

func init() {
	flow.RegisterType("AutoLaunchedFlow", "")
	flow.RegisterType("AutoLaunchedFlow", "RecordBeforeSave")
	flow.RegisterType("AutoLaunchedFlow", "RecordAfterSave")
	for _, kind := range []string{"start", "variables", "constants", "formulas", "textTemplates", "assignments", "decisions", "loops", "recordCreates", "recordUpdates", "recordDeletes", "recordLookups"} {
		flow.Register(kind)
	}
}
