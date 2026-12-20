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

func (f triggerFlow) startProcess(a *records.Automation, row records.SlotRow) (*records.ProcessRun, bool) {
	if row.Repeat() && !f.graph.Trigger.Repeat {
		return nil, false
	}
	return a.StartProcessRun(f.definitionID, row.ID())
}
