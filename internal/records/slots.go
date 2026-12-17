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
	Object() string
	Op() string
	ID() string
	New(field string) any
	Old(field string) any
	Set(field string, value any) error
	// SetAutomation writes an automation-supplied value during a writable slot.
	SetAutomation(field string, value any) error
}

type SlotFunc func(context.Context, *Automation, SlotRow) error

type slotKey struct {
	stage  Stage
	object string
}

var slots = struct {
	sync.RWMutex
	byKey map[slotKey][]SlotFunc
}{byKey: make(map[slotKey][]SlotFunc)}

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
func RegisterSlot(stage Stage, object string, fn SlotFunc) {
	if !maskFull[stage] || nonSlotStages[stage] {
		panic(fmt.Sprintf("invalid automation stage %q", stage))
	}
	slots.Lock()
	defer slots.Unlock()
	key := slotKey{stage, object}
	slots.byKey[key] = append(slots.byKey[key], fn)
}

// errMasterRowReadOnly refuses a slot's Set during a master save, which does
// not write the master record.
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

func (r *slotRow) Object() string { return r.s.object }
func (r *slotRow) Op() string     { return r.s.op }
func (r *slotRow) ID() string     { return r.s.id }
func (r *slotRow) Old(field string) any {
	if r.s.before != nil {
		return r.s.before[field]
	}
	return r.s.slotOld[field]
}
func (r *slotRow) New(field string) any {
	s := r.s
	for _, f := range s.o.Fields {
		if f.Name == field {
			if v, ok := s.extra[f.Column]; ok {
				return v
			}
			break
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
	if err := s.slotSnapshot(ctx); err != nil {
		return err
	}
	// A save without a save stage (the master save after a roll-up) writes
	// nothing, so its before-save row is read-only too.
	row := &slotRow{s: s, writable: s.mask[StageSave] && s.op != "delete" && (stage == StageBeforeTriggers || stage == StageBeforeSaveFlows)}
	defer func() { row.writable = false }()
	a := &Automation{db: s.db, principal: s.p, unit: unit(ctx)}
	if caller, ok := ctx.Value(automationCallerKey{}).(Principal); ok {
		a.principal = caller
	}
	for _, group := range [][]SlotFunc{specific, all} {
		for _, fn := range group {
			err := fn(ctx, a, row)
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
	slots.RLock()
	needed := false
	for _, st := range remaining {
		if s.mask[st] && (len(slots.byKey[slotKey{st, s.object}]) != 0 || len(slots.byKey[slotKey{st, "*"}]) != 0) {
			needed = true
			break
		}
	}
	slots.RUnlock()
	if needed {
		return s.slotSnapshot(ctx)
	}
	return nil
}
