package records

import (
	"context"
	"maps"
	"slices"

	"salescompel/internal/formula"
	"salescompel/internal/workflow"
)

// Stage names a step in record execution order.
type Stage string

const (
	StageAccess             Stage = "access"
	StagePrepare            Stage = "prepare"
	StageBeforeSaveFlows    Stage = "before-save-flows"
	StageBeforeTriggers     Stage = "before-triggers"
	StageSystemBefore       Stage = "system-before"
	StageValidate           Stage = "validate"
	StageDuplicateRules     Stage = "duplicate-rules"
	StageSave               Stage = "save"
	StageSystemAfter        Stage = "system-after"
	StageAfterTriggers      Stage = "after-triggers"
	StageAssignmentRules    Stage = "assignment-rules"
	StageAutoResponseRules  Stage = "auto-response-rules"
	StageWorkflowRules      Stage = "workflow-rules"
	StageEscalationRules    Stage = "escalation-rules"
	StageProcesses          Stage = "processes"
	StageAfterSaveFlows     Stage = "after-save-flows"
	StageEntitlementRules   Stage = "entitlement-rules"
	StageRollups            Stage = "rollups"
	StageSharing            Stage = "sharing"
	StagePostCommit         Stage = "post-commit"
	StageBeforeDeleteFlows  Stage = "before-delete-flows"
	StageAfterDeleteFlows   Stage = "after-delete-flows"
	StageAfterUndeleteFlows Stage = "after-undelete-flows"
)

var SaveStages = []Stage{
	StageAccess,
	StagePrepare,
	StageBeforeSaveFlows,
	StageBeforeTriggers,
	StageSystemBefore,
	StageValidate,
	StageDuplicateRules,
	StageSave,
	StageSystemAfter,
	StageAfterTriggers,
	StageAssignmentRules,
	StageAutoResponseRules,
	StageWorkflowRules,
	StageEscalationRules,
	StageProcesses,
	StageAfterSaveFlows,
	StageEntitlementRules,
	StageRollups,
	StageSharing,
	StagePostCommit,
}
var DeleteStages = []Stage{
	StageAccess,
	StageBeforeDeleteFlows,
	StageBeforeTriggers,
	StageSystemBefore,
	StageSave,
	StageSystemAfter,
	StageAfterTriggers,
	StageAfterDeleteFlows,
	StageRollups,
	StageSharing,
	StagePostCommit,
}
var UndeleteStages = []Stage{
	StageAccess,
	StageSave,
	StageSystemAfter,
	StageAfterTriggers,
	StageAfterUndeleteFlows,
	StageRollups,
	StageSharing,
}

type stageMask map[Stage]bool

func stagesMask(stages ...Stage) stageMask {
	m := stageMask{}
	for _, st := range stages {
		m[st] = true
	}
	return m
}

var (
	maskFull             = stagesMask(slices.Concat(SaveStages, DeleteStages, UndeleteStages)...)
	recursiveSaveSkipped = stagesMask(StageBeforeSaveFlows, StageAssignmentRules, StageAutoResponseRules, StageWorkflowRules, StageEscalationRules, StageProcesses, StageAfterSaveFlows, StageEntitlementRules)
	maskWorkflowResave   = stagesMask(StageBeforeTriggers, StageSystemBefore, StageValidate, StageSave, StageSystemAfter, StageAfterTriggers, StageRollups, StageSharing)
	maskMasterSave       = stagesMask(StageBeforeSaveFlows, StageBeforeTriggers, StageValidate, StageDuplicateRules, StageAfterTriggers, StageAssignmentRules, StageAutoResponseRules, StageWorkflowRules, StageEscalationRules, StageProcesses, StageAfterSaveFlows, StageEntitlementRules, StageRollups, StageSharing)
	// What a master's before-save flows set in its save after a roll-up. The
	// master save itself runs the triggers.
	maskMasterFlowWrite = stagesMask(StageSystemBefore, StageValidate, StageSave, StageSystemAfter, StageRollups, StageSharing)

	// System and setup writes calculate roll-ups, as insertRecord and
	// updateRecord did before the save stages.
	maskRecord = stagesMask(StagePrepare, StageValidate, StageSave, StageRollups)
	maskHooked = stagesMask(StagePrepare, StageSystemBefore, StageValidate, StageSave, StageSystemAfter, StageRollups)

	// The owner change of an assignment rule (D76-08): update triggers and
	// hooks run again, then sharing, which drops manual shares on a transfer.
	maskAssignmentResave = stagesMask(StageBeforeTriggers, StageSystemBefore, StageValidate, StageSave, StageSystemAfter, StageAfterTriggers, StageSharing)
)

type saveState struct {
	db                                  database
	p                                   Principal
	op, object, id                      string
	o                                   Object
	caller, data, extra, before, hidden map[string]any
	slotUserFields                      map[string]any
	automationFields                    map[string]bool
	supplied, slotOld                   map[string]any
	hook                                Hook
	mask                                stageMask
	mode                                SaveMode
	rules, slotChanged                  bool
	repeat                              bool
	resave                              bool   // the second save of an assignment or workflow rule
	systemRecordType                    string // set by a workflow rule, whatever the user may choose
	formulaDefaulted                    bool   // createDefaults evaluated the default formulas
	rollup                              *rollupWrite
	transfer                            func() error
	ctx                                 context.Context // may carry a blob removed from data in access
	translateErrors, setup              bool
	resultID, inputID                   string
	cols, casts, stamps                 []string
	values                              []any
	workflowRow                         map[string]any  // the record as last read, nil after an update
	workflowMatches                     map[string]bool // rule id: whether workflowRow meets its criteria
	workflowEnv                         formula.Env     // the instant, org zone and user rules are judged with
}

func newSaveState(db database, p Principal, op, object, id string, data map[string]any, mask stageMask) *saveState {
	s := &saveState{
		db: db, p: p, op: op, object: object, id: id, inputID: id,
		caller: data, data: data, mask: mask, rules: true,
	}
	if mask[StageSystemBefore] {
		s.hook = hooks[object]
	}
	return s
}

func (s *saveState) hasHook() bool {
	return s.hook.Before != nil || s.hook.After != nil || s.hook.ValidationError != nil
}

func (s *saveState) run(ctx context.Context) (string, error) {
	err := runStages(ctx, s, SaveStages)
	if err != nil && s.translateErrors {
		if s.op == "update" {
			err = deletedTarget(s.ctx, s.db, s.p, s.object, s.inputID, err)
		}
		err = deletedLookup(s.ctx, s.db, s.p, s.object, s.caller, err)
	}
	return s.resultID, err
}

// stageObserved is a test observer. It is set and read under the slots lock.
var stageObserved func(ctx context.Context, st Stage, s *saveState)

func observer() func(context.Context, Stage, *saveState) {
	slots.RLock()
	defer slots.RUnlock()
	return stageObserved
}

// setObserver installs fn and returns the observer it replaces.
func setObserver(fn func(context.Context, Stage, *saveState)) func(context.Context, Stage, *saveState) {
	slots.Lock()
	defer slots.Unlock()
	old := stageObserved
	stageObserved = fn
	return old
}

// workflowObserved is a test observer of the rules that fired in a save, told
// after their actions ran. It is set and read under the slots lock.
var workflowObserved func(s *saveState, rules []workflow.Rule)

func workflowObserver() func(*saveState, []workflow.Rule) {
	slots.RLock()
	defer slots.RUnlock()
	return workflowObserved
}

// setWorkflowObserver installs fn and returns the observer it replaces.
func setWorkflowObserver(fn func(*saveState, []workflow.Rule)) func(*saveState, []workflow.Rule) {
	slots.Lock()
	defer slots.Unlock()
	old := workflowObserved
	workflowObserved = fn
	return old
}

func runStages(ctx context.Context, s *saveState, stages []Stage) error {
	return runStageSequence(ctx, s, stages, s.runSaveStage)
}

func (s *saveState) runSaveStage(ctx context.Context, st Stage) error {
	var err error
	switch st {
	case StageAccess:
		err = s.access(ctx)
	case StagePrepare:
		err = s.prepare(ctx)
	case StageSystemBefore:
		err = s.systemBefore(ctx)
	case StageValidate:
		err = s.validate(ctx)
	case StageSave:
		err = s.save(ctx)
	case StageSystemAfter:
		err = s.systemAfter(ctx)
	case StageRollups:
		if s.op == "update" {
			return finishRollupUpdate(ctx, s.db, s.p, s.rollup, s.o, s.id, s.data)
		}
		return s.rollup.finish(ctx, s.db, s.p)
	case StageSharing:
		err = s.share(ctx)
	case StageDuplicateRules:
		if err = s.duplicateRules(ctx); err == nil {
			err = s.runSlots(ctx, st)
		}
	case StageWorkflowRules:
		if err = s.workflow(ctx); err == nil {
			err = s.runSlots(ctx, st)
		}
	case StageAssignmentRules:
		if err = s.assign(ctx); err == nil {
			err = s.runSlots(ctx, st)
		}
	default:
		err = s.runSlots(ctx, st)
	}
	return err
}

func runStageSequence(ctx context.Context, s *saveState, stages []Stage, run func(context.Context, Stage) error) error {
	processSave, _ := ctx.Value(processSaveKey{}).(bool)
	if processSave {
		// Automation started by this save gets its own provenance.
		ctx = context.WithValue(ctx, processSaveKey{}, false)
	}
	s.ctx = transactionContext(ctx, s.db)
	if unit(s.ctx) == nil {
		s.ctx = BeginUnit(s.ctx)
	}
	// D65-07 counts entries at after-triggers. Freeze the mask before any
	// stage runs so an earlier entry also suppresses before-save flows.
	u := unit(s.ctx)
	if s.op == "update" && len(u.entries) > 0 {
		if id, err := normalizeID(s.p, s.object, s.id); err == nil && u.entries[id] > 0 {
			s.repeat = processSave
			s.mask = maps.Clone(s.mask)
			for st := range recursiveSaveSkipped {
				if s.repeat && st == StageProcesses {
					continue
				}
				delete(s.mask, st)
			}
		}
	}
	// Every save, delete, undelete and master save passes here, with its
	// hooks, roll-ups and sharing writes. Marked before the first stage, so a
	// save refused before it writes still counts: that fails closed (Plan 105).
	u.markWritten()
	for i, st := range stages {
		if !s.mask[st] || (st == StageAccess && s.mode == ModeSystem) {
			continue
		}
		// A resave is part of the save that entered (D76-08, D73-03).
		if st == StageAfterTriggers && (s.op == "create" || s.op == "update") && !s.resave {
			u.entered(s.id)
		}
		if observe := observer(); observe != nil {
			observe(s.ctx, st, s)
		}
		if st == StageSave {
			if err := s.snapshotForAfterSlots(s.ctx, stages[i+1:]); err != nil {
				return err
			}
		}
		err := run(s.ctx, st)
		if err != nil || s.setup {
			return err
		}
	}
	return nil
}
