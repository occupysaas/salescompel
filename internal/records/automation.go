package records

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/policy"
	"salescompel/internal/soql"
)

// Automation runs slot operations in the current transaction and save unit.
type Automation struct {
	db        database
	principal Principal
	unit      *saveContext
	// segments is the driver whose handle db is (callout.go); nil elsewhere.
	segments *Segments
}

type automationCallerKey struct{}

func (a *Automation) caller(mode SaveMode) (Principal, error) {
	switch mode {
	case ModeUser:
		return a.principal, nil
	case ModeSystemWithSharing:
		p := a.principal
		p.Perms = p.Perms.WithRecordPermissions()
		return p, nil
	case ModeSystem:
		return systemPrincipal(a.principal), nil
	}
	return Principal{}, fmt.Errorf("unknown save mode %d", mode)
}

// systemPrincipal is p as a system-mode save runs: the same user, with
// Modify All Data added. Automation in system mode and the owner resave of an
// assignment rule use it.
func systemPrincipal(p Principal) Principal {
	sys := p.Perms.System()
	sys.ModifyAllData = true
	p.Perms = policy.Union(policy.PermissionSet{System: sys})
	return p
}

func (a *Automation) Query(ctx context.Context, mode SaveMode, text string) (soql.Result, error) {
	p, err := a.caller(mode)
	if err != nil {
		return soql.Result{}, err
	}
	if err = a.unit.countQuery(0); err != nil {
		return soql.Result{}, err
	}
	return a.query(ctx, p, text)
}

func (a *Automation) query(ctx context.Context, p Principal, text string) (soql.Result, error) {
	result, err := a.uncountedQuery(ctx, p, text, soql.Options{MaxResultRows: maxQueryRows - a.unit.queryRows + 1})
	if err != nil {
		return soql.Result{}, err
	}
	rows := result.TotalSize
	for _, record := range result.Records {
		for _, value := range record {
			if child, ok := value.(map[string]any); ok {
				if children, ok := child["records"].([]map[string]any); ok {
					rows += len(children)
				}
			}
		}
	}
	if err = a.unit.countQueryRows(rows); err != nil {
		return soql.Result{}, err
	}
	return result, nil
}

func (a *Automation) uncountedQuery(ctx context.Context, p Principal, text string, opts soql.Options) (soql.Result, error) {
	db, ok := a.db.(pgx.Tx)
	if !ok {
		return soql.Result{}, fmt.Errorf("automation query requires a record transaction")
	}
	execution, err := policy.ForAPI(p, "65.0")
	if err != nil {
		return soql.Result{}, err
	}
	return Bind(db, execution, *p.Catalog).Query(ctx, text, opts)
}

func (a *Automation) Save(ctx context.Context, mode SaveMode, object, id string, data map[string]any) (string, error) {
	op := "update"
	if id == "" {
		op = "create"
	}
	return a.write(ctx, mode, op, object, id, data)
}
func (a *Automation) Delete(ctx context.Context, mode SaveMode, object, id string) error {
	_, err := a.write(ctx, mode, "delete", object, id, nil)
	return err
}

func (a *Automation) write(ctx context.Context, mode SaveMode, op, object, id string, data map[string]any) (string, error) {
	p, err := a.caller(mode)
	if err != nil {
		return "", err
	}
	if err = a.unit.countDML(1); err != nil {
		return "", err
	}
	return a.writeRow(ctx, p, mode, op, object, id, data)
}

func (a *Automation) writeRow(ctx context.Context, p Principal, mode SaveMode, op, object, id string, data map[string]any) (string, error) {
	leave, err := a.unit.enter()
	if err != nil {
		return "", err
	}
	defer leave()
	ctx = context.WithValue(ctx, saveContextKey{}, a.unit)
	ctx = context.WithValue(ctx, automationCallerKey{}, a.principal)
	ctx = context.WithValue(ctx, withoutRulesKey{}, false)
	ctx = context.WithValue(ctx, systemWriteKey{}, false)
	s := newSaveState(a.db, p, op, object, id, data, maskFull)
	s.mode = mode
	s.ctx = ctx
	d := deleteState{saveState: s}
	if mode == ModeSystem {
		o, err := p.Catalog.Object(object)
		if err != nil {
			return "", err
		}
		if op == "delete" {
			err = d.initializeDelete(ctx, o)
		} else {
			err = s.initializeWrite(ctx, o)
		}
		if err != nil || s.setup {
			return s.resultID, err
		}
		ctx = s.ctx
	}
	if op == "delete" {
		err := runStageSequence(ctx, s, DeleteStages, d.runStage)
		if !d.checked {
			err = deletedTarget(ctx, a.db, p, object, id, err)
		}
		return "", err
	}
	return s.run(ctx)
}

// EnteredAfterSave reports how often this record reached the after-save stages.
func (a *Automation) EnteredAfterSave(id string) int { return a.unit.entries[id] }

// NormalizeID returns the record ID in its stored 18-character form.
func (a *Automation) NormalizeID(object, id string) (string, error) {
	return normalizeID(a.principal, object, id)
}

// EnterDelete marks the record as running its before-delete automation, so
// that automation can't delete the same record again. ok is false when it
// already is; otherwise leave ends the mark.
func (a *Automation) EnterDelete(id string) (leave func(), ok bool) {
	if a.unit.deleting[id] {
		return nil, false
	}
	if a.unit.deleting == nil {
		a.unit.deleting = map[string]bool{}
	}
	a.unit.deleting[id] = true
	return func() { delete(a.unit.deleting, id) }, true
}

// StoredRecord reads a record's stored values by field name, in the form
// slots see as a row's old values.
func (a *Automation) StoredRecord(ctx context.Context, object, id string) (map[string]any, error) {
	o, err := a.principal.Catalog.Object(object)
	if err != nil {
		return nil, err
	}
	if id, err = normalizeID(a.principal, object, id); err != nil {
		return nil, err
	}
	return hookRow(ctx, a.db, a.principal, o, id, false)
}

// RelatedRecord reads fields of the record a lookup names, with system access
// and outside the governor limits. It queries them, because a formula field
// has no stored value. The result is nil when the record is missing or deleted.
func (a *Automation) RelatedRecord(ctx context.Context, object, id string, fields []string, now soql.Clock) (map[string]any, error) {
	o, err := a.principal.Catalog.Object(object)
	if err != nil {
		return nil, err
	}
	if id, err = normalizeID(a.principal, o.Name, id); err != nil {
		return nil, nil // an Id that no record of the object can have
	}
	text := "SELECT " + strings.Join(fields, ",") + " FROM " + o.Name
	result, err := a.uncountedQuery(ctx, systemPrincipal(a.principal), text, soql.Options{RestrictIDs: []string{id}, MaxResultRows: 1, Now: now})
	if err != nil || len(result.Records) == 0 {
		return nil, err
	}
	return result.Records[0], nil
}

// RunningUserModifyAllData reports the caller's permission before applying flow run mode.
func (a *Automation) RunningUserModifyAllData() bool { return a.principal.Perms.System().ModifyAllData }
