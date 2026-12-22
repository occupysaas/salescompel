package records

import (
	"context"
	"strings"

	"salescompel/internal/policy"
	"salescompel/internal/recordid"
)

// Load mode (Plan 45, spec "Load mode") is policy.Principal.Load, set only by
// internal/load. It relaxes exactly these rules, and nothing else:
//
//   - Id on insert is kept when it is a valid ID of the object (takeLoadID);
//   - CreatedDate, CreatedById, LastModifiedDate and LastModifiedById are
//     accepted on insert (refuseAuditFields, stampCreate);
//   - an update accepts LastModifiedDate and LastModifiedById (Plan 84);
//   - an inactive owner, or one who can't read the object (checkOwner);
//   - OpportunityHistory is insertable with source values (loadSystemWrite);
//   - converted lead fields and the stage-derived opportunity fields are
//     accepted as data (loadWritable);
//   - each hook's side effects follow its LoadBehavior.
//
// The roll-up step of a write or a delete (rollup_write.go, rollup_delete.go)
// is not a hook, so HookLoadBehaviors does not list it. Its load behavior is
// LoadDefer: under a collector it records each master in DeferredTouches and
// locks and calculates nothing; RecomputeDerived locks and calculates them.

// LoadBehavior is what a record hook does on a data load. A hook that does
// several things is declared by the most consequential: defer when any work
// waits for the derived phase, else skip when any effect is left out, else
// keep. The compatibility doc lists each effect.
type LoadBehavior int

const (
	LoadUnset LoadBehavior = iota
	// LoadKeep: the hook runs as on any write (derived values, invariants).
	LoadKeep
	// LoadSkip: a business action the insert would trigger doesn't run; its
	// effect comes from the source data.
	LoadSkip
	// LoadDefer: derived work is skipped per row and run once per parent by
	// Tx.RecomputeDerived.
	LoadDefer
)

func (b LoadBehavior) String() string {
	return [...]string{"unset", "keep", "skip", "defer"}[b]
}

// HookLoadBehaviors maps each object with a registered hook to its behavior.
func HookLoadBehaviors() map[string]LoadBehavior {
	out := make(map[string]LoadBehavior, len(hooks))
	for object, h := range hooks {
		out[object] = h.Load
	}
	return out
}

// loadAuditField keeps creation fields insert-only. SystemModstamp and
// IsDeleted always stay server-controlled.
func loadAuditField(name string, create bool) bool {
	switch strings.ToLower(name) {
	case "createddate", "createdbyid":
		return create
	case "lastmodifieddate", "lastmodifiedbyid":
		return true
	}
	return false
}

// loadWritable reports whether load mode lets a write set a field the
// catalog marks read-only. name is canonical.
func loadWritable(p Principal, object, name string, create bool) bool {
	if !p.Load {
		return false
	}
	switch {
	case loadAuditField(name, create):
		return true
	case create && policy.SystemWrittenObject(object):
		// History rows load with their source values. SystemModstamp is set by
		// the write, and an export carries it, so it is left to the load to drop.
		return name != "Id" && name != "SystemModstamp"
	case object == "Opportunity":
		// Stage-derived values: the source's are kept, blanks come from the
		// stage (opportunityBefore).
		return create && (name == "IsClosed" || name == "IsWon" || name == "ForecastCategoryName")
	case object == "Event":
		switch name {
		case "AccountId", "EndDate", "WhoCount", "WhatCount":
			return true
		}
	case object == "Task":
		switch name {
		case "AccountId", "IsClosed", "CompletedDateTime", "IsHighPriority", "WhoCount", "WhatCount":
			return true
		}
	case object == "Lead":
		// Converted leads load as data; no conversion runs. The lookups may
		// be set later by the load's references phase, an update.
		switch name {
		case "ConvertedAccountId", "ConvertedContactId", "ConvertedOpportunityId":
			return true
		case "IsConverted", "ConvertedDate":
			return create
		}
	}
	return false
}

// LoadCreateable reports whether a load-mode insert into object accepts f:
// a createable field, or one load mode makes writable (audit fields, the
// stage-derived and converted-lead fields, system-written objects). Id is
// passed separately and is not createable here.
func LoadCreateable(object string, f Field) bool {
	if f.Name == "Id" {
		return false
	}
	return f.Createable || loadWritable(Principal{Load: true}, object, f.Name, true)
}

// LoadUpdateable reports whether a load-mode update accepts f: an updateable
// field, or one load mode makes writable on update, including last-modified
// fields and the converted-lead lookups the references phase sets.
func LoadUpdateable(object string, f Field) bool {
	return f.Updateable || loadWritable(Principal{Load: true}, object, f.Name, false)
}

// loadSystemWrite lets a load-mode insert write a system-written object
// (OpportunityHistory) that no request can.
func loadSystemWrite(p Principal, o Object, op string) bool {
	return p.Load && op == "create" && policy.SystemWrittenObject(o.Name)
}

// takeLoadID removes Id from a load-mode create and returns it in its
// 18-character form. It must be an ID of the object (its key prefix, a valid
// checksum); the loader remaps any other before calling. Outside load mode
// Id stays in data, for Validate to refuse.
func takeLoadID(p Principal, o Object, data map[string]any) (string, error) {
	if !p.Load {
		return "", nil
	}
	for k, v := range data {
		if !strings.EqualFold(k, "Id") {
			continue
		}
		delete(data, k)
		if v == nil || v == "" {
			return "", nil
		}
		text, _ := v.(string)
		id, err := recordid.Normalize(o.Prefix, text)
		if err != nil {
			return "", fieldProblem("MALFORMED_ID", "Id: id value of incorrect type: "+text, "Id")
		}
		return id, nil
	}
	return "", nil
}

// blankValue is a value the source left empty.
func blankValue(v any) bool { return v == nil || v == "" }

// touchKey carries the *touchSet of a load-mode Tx through the hooks, as
// mirroringKey carries a mirrored price.
type touchKey struct{}

// touchSet is the parents whose derived work a load deferred, each once, in
// the order first seen.
type touchSet struct {
	seen map[DerivedTouch]bool
	list []DerivedTouch
}

func (s *touchSet) add(object string, ids ...string) {
	if s.seen == nil {
		s.seen = map[DerivedTouch]bool{}
	}
	for _, id := range ids {
		t := DerivedTouch{object, id}
		if id == "" || s.seen[t] {
			continue
		}
		s.seen[t] = true
		s.list = append(s.list, t)
	}
}

// deferDerived records the parents for the derived phase and reports true
// when p is in load mode under a collector; the hook then skips the work.
// Without a collector (a load-mode write outside a Tx) the work runs inline,
// so nothing is ever lost.
func deferDerived(ctx context.Context, p Principal, object string, ids ...string) bool {
	s, ok := ctx.Value(touchKey{}).(*touchSet)
	if !p.Load || !ok {
		return false
	}
	s.add(object, ids...)
	return true
}

// loadContext gives a load-mode Tx's writes its collectors.
func (t *Tx) loadContext(ctx context.Context) context.Context {
	if !t.principal.Load {
		return ctx
	}
	if t.touches == nil {
		t.touches = &touchSet{}
	}
	return t.withStamps(context.WithValue(ctx, touchKey{}, t.touches))
}
