package run

import (
	"context"

	"salescompel/internal/records"
)

func init() {
	records.RegisterSlotSnapshot(records.StageProcesses, "*", processes, savedSnapshotNeed(records.StageProcesses))
}

func processes(ctx context.Context, a *records.Automation, row records.SlotRow) error {
	return runSavedFlows(ctx, a, row, records.StageProcesses)
}

// startProcesses numbers the stage's runs before any of them acts. An action can
// save the record again and run the same process on the newer values. Those runs
// must outrank the ones here, even those that haven't begun.
func startProcesses(a *records.Automation, row records.SlotRow, flows []triggerFlow) map[string]*records.ProcessRun {
	runs := make(map[string]*records.ProcessRun, len(flows))
	for _, f := range flows {
		if f.problem != "" {
			continue // it fails the save
		}
		if run, admitted := f.startProcess(a, row); admitted {
			runs[f.definitionID] = run
		}
	}
	return runs
}

func (f triggerFlow) startProcess(a *records.Automation, row records.SlotRow) (*records.ProcessRun, bool) {
	if row.Repeat() && !f.graph.Trigger.Repeat {
		return nil, false
	}
	return a.StartProcessRun(f.definitionID, row.ID())
}
