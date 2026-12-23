package records

import (
	"context"
	"maps"
	"sync"
)

// The before-save flows of a master saved after a roll-up change (#156,
// observation 7 of Plan 68). Their changes are validated with the rest of the
// master and then written, before the stages that follow a save.

// FlowFields lists the fields that the active before-save flows of an object
// can set on an updated record.
type FlowFields func(ctx context.Context, a *Automation, object string) ([]string, error)

var flowFields struct {
	sync.RWMutex
	list FlowFields
}

// RegisterFlowFields installs the listing that lock planning asks.
func RegisterFlowFields(fn FlowFields) {
	flowFields.Lock()
	defer flowFields.Unlock()
	flowFields.list = fn
}

// flowReach adds to fields, those a write may set on master o, the ones its
// before-save flows may set, so that the masters above o are locked before o
// is. It asks only when a roll-up summarizes o.
func flowReach(ctx context.Context, db database, p Principal, o Object, fields map[string]any) (map[string]any, error) {
	flowFields.RLock()
	list := flowFields.list
	flowFields.RUnlock()
	if list == nil || p.Load || len(p.Catalog.RollupsOver(o.Name)) == 0 {
		return fields, nil
	}
	ctx = transactionContext(ctx, db)
	if unit(ctx) == nil {
		return fields, nil
	}
	names, err := list(ctx, &Automation{db: db, principal: p, unit: unit(ctx)}, o.Name)
	if err != nil || len(names) == 0 {
		return fields, err
	}
	all := maps.Clone(fields)
	if all == nil {
		all = map[string]any{}
	}
	for _, name := range names {
		all[name] = nil
	}
	return all, nil
}

// masterFlows runs the before-save flows of a master save. A failed flow fails
// the rows that caused the save. The numbers the flows set are rounded as the
// write stores them, so that validation judges what is stored.
func (s *saveState) masterFlows(ctx context.Context) error {
	if err := s.runSlots(ctx, StageBeforeSaveFlows); err != nil {
		return &masterUpdateError{err}
	}
	for _, f := range s.o.Fields {
		_, set := s.slotUserFields[f.Name]
		if !set && !s.automationFields[f.Name] || !f.Kind().Numeric() || s.data[f.Name] == nil {
			continue
		}
		// The write refuses a value that is out of range.
		if stored, _, err := coerce(f, s.data[f.Name]); err == nil {
			s.data[f.Name] = stored
		}
	}
	return nil
}

// writeMasterFlows stores what the flows set, in a savepoint: a refused value
// fails only the rows that caused the save. s then holds the written values.
func (t *Tx) writeMasterFlows(ctx context.Context, s *saveState) error {
	data := map[string]any{}
	for name := range s.automationFields {
		data[name] = s.data[name]
	}
	for name := range s.slotUserFields {
		data[name] = s.data[name]
	}
	if len(data) == 0 {
		return nil
	}
	var written *saveState
	err := t.isolated(ctx, func(inner *Tx) error {
		outer := s.db
		s.db = inner.db
		defer func() { s.db = outer }()
		var err error
		written, err = s.systemWrite(ctx, masterRef{Object: s.o, ID: s.id}, data, maskMasterFlowWrite)
		return err
	})
	if err != nil {
		return &masterUpdateError{err}
	}
	extra := maps.Clone(s.extra)
	if extra == nil {
		extra = map[string]any{}
	}
	for _, f := range s.o.Fields {
		if v, ok := written.data[f.Name]; ok {
			s.data[f.Name] = v
			delete(extra, f.Column)
		}
	}
	maps.Copy(extra, written.extra) // values the object's hook derived
	s.extra = extra
	return nil
}
