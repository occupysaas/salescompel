// Package cutover rehearses a whole cutover from Salesforce, step by step,
// and reports how long each step took and what went wrong. It holds no
// database code: the steps are functions its caller passes in.
package cutover

import (
	"encoding/json"
	"io"
)

// The steps, in order.
const (
	StepExtract      = "extract"
	StepDryRun       = "dry-run"
	StepLoad         = "load"
	StepDeltaExtract = "delta-extract"
	StepDeltaLoad    = "delta-load"
	StepReconcile    = "reconcile"
)

var stepNames = []string{StepExtract, StepDryRun, StepLoad, StepDeltaExtract, StepDeltaLoad, StepReconcile}

// The states of a step.
const (
	Done           = "done"
	DoneWithLosses = "done-with-losses"
	Blocked        = "blocked"
	Failed         = "failed"
	NotRun         = "not-run"
)

// Step is one step of the rehearsal. Exit is the exit code that the step's
// own command would give.
type Step struct {
	Name    string  `json:"name"`
	State   string  `json:"state"`
	Seconds float64 `json:"seconds"`
	Exit    int     `json:"exit"`
	// Error is for the report. Err is the whole error, which can hold record
	// values.
	Error   string       `json:"error,omitempty"`
	Err     error        `json:"-"`
	Objects []ObjectTime `json:"objects,omitempty"`
}

func (s Step) finished() bool { return s.State == Done || s.State == DoneWithLosses }

// Report is the result of a rehearsal. It holds counts, names and times,
// never record values.
type Report struct {
	Format             string `json:"format"`
	Version            int    `json:"version"`
	SalesCompelVersion string `json:"salescompelVersion"`
	Tenant             string `json:"tenant"`
	StartedAt          string `json:"startedAt"`
	Steps              []Step `json:"steps"`
	Window             Window `json:"freezeWindow"`
	// Blockers counts the full copy's blockers by code, and DeltaBlockers the
	// delta's. AcceptedBlockers says that the rehearsal went on in spite of
	// them.
	Blockers         map[string]int `json:"blockers"`
	DeltaBlockers    map[string]int `json:"deltaBlockers"`
	AcceptedBlockers bool           `json:"acceptedBlockers"`
	// Failed and Skipped count the rows of both loads, by code.
	Failed      map[string]int64 `json:"failed"`
	Skipped     map[string]int64 `json:"skipped"`
	Unexplained int64            `json:"unexplainedDifferences"`
	Explained   int64            `json:"explainedDifferences"`
	// Differences counts what reconcile found, by code.
	Differences map[string]int64 `json:"differences"`
	Commands    []string         `json:"commands"`
}

// New is the report of a rehearsal that has not run a step yet. source holds
// the extract command's arguments that name the org, if there is one.
func New(tenant, version string, source []string, acceptBlockers bool) Report {
	r := Report{Format: "salescompel-cutover-rehearsal", Version: 1, SalesCompelVersion: version, Tenant: tenant,
		Blockers: map[string]int{}, DeltaBlockers: map[string]int{}, AcceptedBlockers: acceptBlockers, Failed: map[string]int64{}, Skipped: map[string]int64{},
		Differences: map[string]int64{}, Commands: commands(source, acceptBlockers)}
	for _, name := range stepNames {
		r.Steps = append(r.Steps, Step{Name: name, State: NotRun})
	}
	r.Window = Project(r.Steps, 0)
	return r
}

// ExitCode is 0 for a clean rehearsal and 4 for one with lost rows or
// unexplained differences. A stopped one gives 2 for blockers, 3 for invalid
// input and 1 for anything else.
func (r Report) ExitCode() int {
	losses := r.Unexplained > 0
	for _, s := range r.Steps {
		switch s.State {
		case Blocked:
			return 2
		case Failed:
			if s.Exit == 3 {
				return 3
			}
			return 1
		case DoneWithLosses:
			losses = true
		}
	}
	if losses {
		return 4
	}
	return 0
}

// WriteJSON writes the report as JSON.
func (r Report) WriteJSON(w io.Writer) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(r)
}
