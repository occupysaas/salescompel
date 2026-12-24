package records

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"strings"
	"sync"
)

// SlotRow exposes the values of the record currently passing through a slot.
type SlotRow interface {
	Writable() bool
	LoadSnapshot(context.Context) error
	Object() string
	Op() string
	ID() string
	New(field string) any
	Old(field string) any
	Set(field string, value any) error
	// SetAutomation writes an automation-supplied value during a writable slot.
	SetAutomation(field string, value any) error
	// MasterSave reports the master save after a roll-up, which writes only
	// what before-save flows set.
	MasterSave() bool
	// Repeat reports a process-made save of a record that already entered.
	Repeat() bool
}

type SlotFunc func(context.Context, *Automation, SlotRow) error

type slotKey struct {
	stage  Stage
	object string
}

// SlotOption configures preparation of the row passed to a slot.
type SlotOption int

// DeferredSnapshot lets a before-save or before-delete slot call LoadSnapshot
// after it has found applicable automation, avoiding a record read on
// unrelated updates and deletes.
const DeferredSnapshot SlotOption = 1

// SnapshotNeed decides, before the write, whether an after-stage slot needs
// the pre-write row of this object and operation.
type SnapshotNeed func(ctx context.Context, a *Automation, object, op string) (bool, error)

type registeredSlot struct {
	run              SlotFunc
	deferredSnapshot bool
	need             SnapshotNeed
}

var slots = struct {
	sync.RWMutex
	byKey map[slotKey][]registeredSlot
}{byKey: make(map[slotKey][]registeredSlot)}

var (
	nonSlotStages    = stagesMask(StageAccess, StagePrepare, StageSystemBefore, StageValidate, StageSave, StageSystemAfter, StageRollups, StageSharing)
	maskSystemInsert = maskRecord
	maskSystemUpdate = maskRecord
	maskSetupWrite   = maskRecord
	maskLeadConvert  = nonSlotStages
	maskQuoteSync    = nonSlotStages
	maskFileWrite    = nonSlotStages
)

// RegisterSlot adds automation for one object or "*" for every object.
func RegisterSlot(stage Stage, object string, fn SlotFunc, options ...SlotOption) {
	if !maskFull[stage] || nonSlotStages[stage] {
		panic(fmt.Sprintf("invalid automation stage %q", stage))
	}
	slots.Lock()
	defer slots.Unlock()
	key := slotKey{stage, object}
	slot := registeredSlot{run: fn}
	for _, opt := range options {
		if opt != DeferredSnapshot || (stage != StageBeforeSaveFlows && stage != StageBeforeDeleteFlows) {
			panic("invalid slot option")
		}
		slot.deferredSnapshot = true
	}
	slots.byKey[key] = append(slots.byKey[key], slot)
}

// RegisterSlotSnapshot adds after-stage automation whose need for the
// pre-write row is asked before the write, so unrelated updates read nothing.
func RegisterSlotSnapshot(stage Stage, object string, fn SlotFunc, need SnapshotNeed) {
	RegisterSlot(stage, object, fn)
	slots.Lock()
	defer slots.Unlock()
	group := slots.byKey[slotKey{stage, object}]
	group[len(group)-1].need = need
}

// errMasterRowReadOnly refuses a slot's Set during a master save, outside its
// before-save flows.
var errMasterRowReadOnly = errors.New("the master record saved after a roll-up is read-only; automation cannot set its fields")

func resetSlotsForTest() {
	slots.Lock()
	defer slots.Unlock()
	clear(slots.byKey)
}

type slotRow struct {
	s        *saveState
	writable bool
}

func (r *slotRow) LoadSnapshot(ctx context.Context) error { return r.s.slotSnapshot(ctx) }

func (r *slotRow) Writable() bool   { return r.writable }
func (r *slotRow) Repeat() bool     { return r.s.repeat }
func (r *slotRow) MasterSave() bool { return !r.s.mask[StageSave] }
func (r *slotRow) Object() string   { return r.s.object }
func (r *slotRow) Op() string       { return r.s.op }
func (r *slotRow) ID() string       { return r.s.id }
func (r *slotRow) Old(field string) any {
	return r.s.priorRow()[field]
}
func (r *slotRow) New(field string) any {
	s := r.s
	if len(s.extra) > 0 {
		for _, f := range s.o.Fields {
			if f.Name == field {
				if v, ok := s.extra[f.Column]; ok {
					return v
				}
				break
			}
		}
	}
	if v, ok := s.data[field]; ok {
		return v
	}
	if field == "Id" && s.id != "" {
		return s.id
	}
	return r.Old(field)
}
func (r *slotRow) Set(name string, value any) error {
	return r.set(name, value, false)
}

func (r *slotRow) SetAutomation(name string, value any) error {
	return r.set(name, value, true)
}

func (r *slotRow) set(name string, value any, automation bool) error {
	if !r.writable {
		if !r.s.mask[StageSave] {
			return fmt.Errorf("%w: %s.%s", errMasterRowReadOnly, r.s.object, name)
		}
		return fmt.Errorf("slot row is read-only")
	}
	s := r.s
	p := s.p
	if automation {
		p.Perms = p.Perms.WithRecordPermissions()
	}
	f, err := field(p, s.object, name)
	if err != nil {
		return err
	}
	if automation {
		if s.automationFields == nil {
			s.automationFields = make(map[string]bool)
		}
		s.automationFields[f.Name] = true
		delete(s.slotUserFields, f.Name)
	} else {
		delete(s.automationFields, f.Name)
		if s.slotUserFields == nil {
			s.slotUserFields = make(map[string]any)
		}
		s.slotUserFields[f.Name] = value
	}
	if s.data == nil {
		s.data = map[string]any{}
	}
	if !s.slotChanged {
		s.caller = maps.Clone(s.caller)
	}
	if !automation && s.caller != nil {
		key := f.Name
		for supplied := range s.caller {
			if strings.EqualFold(supplied, f.Name) {
				key = supplied
				break
			}
		}
		s.caller[key] = value
	}
	s.data[f.Name] = value
	if s.supplied != nil {
		s.supplied[f.Name] = value
	}
	delete(s.extra, f.Column)
	s.slotChanged = true
	return nil
}

func (s *saveState) runSlots(ctx context.Context, stage Stage) error {
	if s.p.Load {
		return nil
	}
	slots.RLock()
	specific := slots.byKey[slotKey{stage, s.object}]
	all := slots.byKey[slotKey{stage, "*"}]
	slots.RUnlock()
	if len(specific)+len(all) == 0 {
		return nil
	}
	if s.op == "undelete" && s.data == nil {
		var err error
		s.data, err = hookRow(ctx, s.db, s.p, s.o, s.id, false)
		if err != nil {
			return err
		}
	}
	// The master save after a roll-up has no save stage. It stores what its
	// before-save flows set (master_flow.go), and nothing else.
	row := &slotRow{s: s, writable: s.op != "delete" && (stage == StageBeforeSaveFlows || stage == StageBeforeTriggers && s.mask[StageSave])}
	defer func() { row.writable = false }()
	a := s.automation(ctx)
	for _, group := range [][]registeredSlot{specific, all} {
		for _, slot := range group {
			// A slot with a SnapshotNeed got its row before the write, if it needed one.
			if !slot.deferredSnapshot && slot.need == nil {
				if err := row.LoadSnapshot(ctx); err != nil {
					return err
				}
			}
			err := slot.run(ctx, a, row)
			var limit *LimitError
			if errors.As(err, &limit) {
				a.unit.limit = limit
			}
			if a.unit.limit != nil {
				return a.unit.limit
			}
			if err != nil {
				return err
			}
		}
	}
	return nil
}

// priorRow is the row as it was before this save, nil on a create or when no
// stage needed it.
func (s *saveState) priorRow() map[string]any {
	if s.before != nil {
		return s.before
	}
	return s.slotOld
}

func (s *saveState) slotSnapshot(ctx context.Context) error {
	if (s.op != "update" && s.op != "delete") || s.before != nil || s.slotOld != nil {
		return nil
	}
	if s.o.Name == "" {
		var err error
		s.o, err = s.p.Catalog.Object(s.object)
		if err != nil {
			return err
		}
	}
	id, err := normalizeID(s.p, s.object, s.id)
	if err != nil {
		return err
	}
	// Leave parent and detail locking to the existing system and validation stages.
	s.slotOld, err = hookRow(ctx, s.db, s.p, s.o, id, false)
	return err
}

// A callback first registered on an after stage still needs the pre-write row.
func (s *saveState) snapshotForAfterSlots(ctx context.Context, remaining []Stage) error {
	if s.p.Load || s.before != nil || s.slotOld != nil || (s.op != "update" && s.op != "delete") {
		return nil
	}
	// Workflow rules are judged on the prior values and follow moved dates.
	if s.mask[StageWorkflowRules] && s.o.HasWorkflow && s.op == "update" {
		return s.slotSnapshot(ctx)
	}
	// An assignment rule's formulas read prior values (ISCHANGED, PRIORVALUE).
	if s.mask[StageAssignmentRules] && s.assignmentApplies(ctx) {
		return s.slotSnapshot(ctx)
	}
	slots.RLock()
	var pending []registeredSlot
	for _, st := range remaining {
		if s.mask[st] {
			pending = append(append(pending, slots.byKey[slotKey{st, s.object}]...), slots.byKey[slotKey{st, "*"}]...)
		}
	}
	slots.RUnlock()
	for _, slot := range pending {
		needed := slot.need == nil
		if !needed {
			var err error
			if needed, err = slot.need(ctx, s.automation(ctx), s.object, s.op); err != nil {
				return err
			}
		}
		if needed {
			return s.slotSnapshot(ctx)
		}
	}
	return nil
}

func (s *saveState) automation(ctx context.Context) *Automation {
	a := &Automation{db: s.db, principal: s.p, unit: unit(ctx)}
	if caller, ok := ctx.Value(automationCallerKey{}).(Principal); ok {
		a.principal = caller
	}
	return a
}
