package records

import (
	"context"
	"maps"
	"slices"
)

type processSaveKey struct{}

// WithProcessSaves marks saves made by the calling process or a flow it launches.
func WithProcessSaves(ctx context.Context) context.Context {
	return context.WithValue(ctx, processSaveKey{}, true)
}

type processRecord struct{ definitionID, recordID string }

type processRuns struct {
	started int
	counted []int
	waits   map[string]int // wait name to the latest run that decided it
}

const maxProcessRuns = 6

// ProcessRun identifies one invocation for a process and record. Look up its
// ledger through the unit because a nested rollback can replace the ledger.
type ProcessRun struct {
	unit   *saveContext
	key    processRecord
	number int
}

// StartProcessRun admits a run until six have reached an action or wait. Runs
// are numbered in this order, so call it when the run's values are read: a run
// on newer values must get the higher number (see Decide).
func (a *Automation) StartProcessRun(definitionID, recordID string) (*ProcessRun, bool) {
	key := processRecord{definitionID, recordID}
	runs := a.unit.processes[key]
	if runs == nil {
		if a.unit.processes == nil {
			a.unit.processes = make(map[processRecord]*processRuns)
		}
		runs = &processRuns{}
		a.unit.processes[key] = runs
	}
	if len(runs.counted) >= maxProcessRuns {
		return nil, false
	}
	runs.started++
	return &ProcessRun{a.unit, key, runs.started}, true
}

// Admitted reports whether the run may still go ahead. Runs that began after it
// was numbered can have used up the limit.
func (r *ProcessRun) Admitted() bool {
	return len(r.unit.processes[r.key].counted) < maxProcessRuns
}

// Count charges the run once, when it reaches its first action or wait.
func (r *ProcessRun) Count() {
	runs := r.unit.processes[r.key]
	if !slices.Contains(runs.counted, r.number) {
		runs.counted = append(runs.counted, r.number)
	}
}

// Decide records this run's decision unless a newer run already decided the wait.
func (r *ProcessRun) Decide(wait string) bool {
	runs := r.unit.processes[r.key]
	if runs.waits[wait] > r.number {
		return false
	}
	if runs.waits == nil {
		runs.waits = make(map[string]int)
	}
	runs.waits[wait] = r.number
	return true
}

// clone preserves both the recursive stage mask's inputs and the process runs
// that survive a rollback.
func (h recordHistory) clone() recordHistory {
	h.entries = maps.Clone(h.entries)
	h.processes = maps.Clone(h.processes)
	for key, runs := range h.processes {
		h.processes[key] = &processRuns{
			started: runs.started,
			counted: slices.Clone(runs.counted),
			waits:   maps.Clone(runs.waits),
		}
	}
	return h
}
