package records

import (
	"context"
	"fmt"
	"github.com/jackc/pgx/v5"
	"maps"
	"salescompel/internal/metadata"
	"salescompel/internal/recordid"
	"strings"
	"time"
)

func (s *saveState) access(ctx context.Context) error {
	o, err := writeAccess(s.p, s.object, s.op, s.data)
	if err != nil {
		return err
	}
	return s.initializeWrite(ctx, o)
}

func (s *saveState) initializeWrite(ctx context.Context, o Object) error {
	var err error
	s.o, s.object = o, o.Name
	s.hook = hooks[o.Name]
	if metadata.IsSetupObject(o.Name) {
		s.setup = true
		s.resultID, err = setupWrite(withoutRules(ctx), s.db, s.p, s.op, o.Name, s.id, s.data)
		return err
	}
	if s.op == "create" {
		s.data = maps.Clone(s.data)
		s.ctx = takeBlob(ctx, o, s.data)
		if s.id, err = takeLoadID(s.p, o, s.data); err != nil {
			return err
		}
		if err = ownerOnCreate(s.ctx, s.db, s.p, o, s.data); err != nil {
			return err
		}
	} else {
		if _, ok := metadata.BlobField(o.Name); ok {
			s.data = maps.Clone(s.data)
			s.ctx = takeBlob(ctx, o, s.data)
			s.caller = s.data
		}
		s.transfer, err = checkUpdate(s.ctx, s.db, s.p, o, s.id, s.data)
		if err == nil {
			err = approvalLockOnUpdate(s.ctx, s.db, s.p, o, s.id)
		}
	}
	s.translateErrors = true
	return err
}

func (s *saveState) prepare(ctx context.Context) error {
	if !s.hasHook() {
		return s.prepareRecord(ctx)
	}
	return s.prepareHook(ctx)
}

// Canonicalize the values passed to Before. A workflow resave skips the
// initial field validation and validates the merged values in validate.
func (s *saveState) prepareHook(ctx context.Context) error {
	var err error
	s.o, err = s.p.Catalog.Object(s.object)
	if err != nil {
		return err
	}
	if s.op == "update" {
		if s.id, err = normalizeID(s.p, s.object, s.id); err != nil {
			return dbError(pgx.ErrNoRows)
		}
	}
	if s.object == "Account" && !s.p.Catalog.PersonAccounts {
		for key := range s.data {
			if strings.EqualFold(key, "LastName") || strings.EqualFold(key, "FirstName") {
				return invalid("FEATURENOTENABLED", "Person accounts are not enabled for this organization.")
			}
		}
	}
	if s.data, err = canonicalFields(s.p, s.object, s.data); err != nil {
		return err
	}
	if s.data, err = normalizeReferences(s.p, s.object, s.data); err != nil {
		return err
	}
	if s.op == "create" {
		if err = s.createDefaults(ctx); err != nil {
			return err
		}
		defaultCurrency(s.p, s.o, s.data)
	}
	if s.mask[StagePrepare] {
		if err = s.validateHookInput(ctx); err != nil {
			if s.hook.ValidationError != nil {
				return s.hook.ValidationError(s.data, err)
			}
			return err
		}
	}
	s.supplied = maps.Clone(s.data)
	maps.Copy(s.data, s.hidden)
	s.extra = map[string]any{}
	return nil
}

func (s *saveState) systemBefore(ctx context.Context) error {
	if !s.hasHook() {
		return nil
	}
	// A workflow resave can enter here with caller values and no prepare stage.
	if !s.mask[StagePrepare] {
		if err := s.prepareHook(ctx); err != nil {
			return err
		}
	}
	if s.hook.Before != nil {
		id := s.id
		if s.op == "create" {
			id = ""
		}
		if err := s.hook.Before(ctx, s.db, s.p, s.op, id, s.data, s.extra); err != nil {
			return err
		}
	}
	// The generated Account name still participates in final required-field validation.
	if s.object == "Account" && s.p.Catalog.PersonAccounts && s.data["Name"] != nil {
		s.supplied["Name"] = s.data["Name"]
	}
	// Install the mirror only for enabled tenants so other Account saves
	// avoid both hook snapshots. Preserve any explicitly registered After.
	if s.object == "Account" && s.p.Catalog.PersonAccounts && s.hook.After == nil {
		s.hook.After = accountAfter
	}
	// Before acquires parent locks before the snapshot locks a child row.
	if s.op == "update" && s.hook.After != nil {
		var err error
		if s.before, err = hookRow(ctx, s.db, s.p, s.o, s.id, true); err != nil {
			return err
		}
	}
	for _, f := range s.o.Fields {
		v, exists := s.data[f.Name]
		if _, supplied := s.supplied[f.Name]; !exists || supplied {
			continue
		}
		value, _, err := coerce(f, v)
		if err != nil {
			return err
		}
		s.extra[f.Column] = value
		delete(s.data, f.Name)
	}
	return nil
}

// createDefaults applies the defaults of a create to s.data and keeps those
// of fields p can't read in s.hidden. Default formulas are evaluated once per
// save, before the first defaults: a later pass (a hooked create, or a slot
// that changed a value) must not evaluate them again, since a field a Before
// hook or a slot set or removed is no longer as the caller sent it.
func (s *saveState) createDefaults(ctx context.Context) error {
	given := maps.Clone(s.data) // the fields so far, before any default
	if !s.formulaDefaulted {
		s.formulaDefaulted = true
		if err := formulaDefaults(ctx, s.db, s.p, s.o, s.data); err != nil {
			return err
		}
	}
	s.hidden = defaultsFor(s.p, s.o, s.data, given)
	// A mirrored checkbox defaults to false. On business Accounts omit
	// implicit person defaults, leaving explicit values for the hook to refuse.
	if s.object == "Account" && s.p.Catalog.PersonAccounts {
		var defaults []string
		for _, f := range metadata.PersonFieldMap(*s.p.Catalog) {
			if _, sent := given[f.Account]; sent {
				continue
			}
			_, visible := s.data[f.Account]
			_, hidden := s.hidden[f.Account]
			if visible || hidden {
				defaults = append(defaults, f.Account)
			}
		}
		if len(defaults) > 0 {
			person, err := personAccountCreateType(ctx, s.db, s.p, s.data)
			if err != nil || person {
				return err
			}
			for _, name := range defaults {
				delete(s.data, name)
				delete(s.hidden, name)
			}
		}
	}
	return nil
}

// writeFields exposes automation-supplied values to field validation and storage.
func (s *saveState) writeFields() Principal {
	p := s.p
	if len(s.automationFields) != 0 {
		p.Perms = p.Perms.WithFieldRead(s.object, s.automationFields)
	}
	return p
}

func (s *saveState) prepareRecord(ctx context.Context) error {
	db, p, object := s.db, s.writeFields(), s.object
	create := s.op == "create"
	var err error
	if !create {
		if !s.hasHook() {
			s.resultID = s.id
		}
		if s.id, err = normalizeID(p, object, s.id); err != nil {
			return dbError(pgx.ErrNoRows)
		}
	}
	if s.data, err = canonicalFields(p, object, s.data); err != nil {
		return err
	}
	if id, _ := s.data["RecordTypeId"].(string); id == "" || id != s.systemRecordType {
		if err = applyRecordType(ctx, db, p, object, s.data, create); err != nil {
			return err
		}
	}
	if s.data, err = normalizeReferences(p, object, s.data); err != nil {
		return err
	}
	if create {
		if s.o, err = p.Catalog.Object(object); err != nil {
			return err
		}
		if err = s.createDefaults(ctx); err != nil {
			return err
		}
		if s.extra, err = createCurrency(ctx, db, p, s.o, s.data, s.extra); err != nil {
			return err
		}
	}
	if err = Validate(p, object, s.data, create); err != nil {
		return err
	}
	if create {
		if s.extra, err = withHidden(s.o, s.extra, s.hidden); err != nil {
			return err
		}
	}
	if owner, ok := s.data["OwnerId"].(string); ok && (!create || hasOwner(s.o)) {
		if err = checkOwner(ctx, db, p, object, owner); err != nil {
			return err
		}
	}
	if err = checkLookups(ctx, db, p, object, s.data); err != nil {
		return err
	}
	if !create {
		if s.o, err = p.Catalog.Object(object); err != nil {
			return err
		}
		return updateCurrency(ctx, db, p, s.o, s.id, s.data)
	}
	return nil
}

// validate takes roll-up master locks, and those the object's workflow rules
// may need, before enforceWrite locks the detail row, preserving Plan 63's
// master-before-detail lock order. Preparing audit stamps,
// the record ID and columns and running the update precondition here keeps them
// ahead of the rule check, as required by the existing write order (D30-23, D62-16).
func (s *saveState) validate(ctx context.Context) error {
	if len(s.slotUserFields) > 0 {
		if err := fieldWriteAccess(s.p, s.o, s.slotUserFields); err != nil {
			return err
		}
	}
	if s.slotChanged || s.hasHook() || !s.mask[StagePrepare] {
		if err := s.prepareRecord(ctx); err != nil {
			return err
		}
	}
	db, p, o := s.db, s.p, s.o
	create := s.op == "create"
	var err error
	if s.mask[StageRollups] {
		if create {
			s.rollup, err = beginRollupInsert(ctx, db, p, o, s.data, s.mask[StageWorkflowRules])
		} else {
			s.rollup, err = beginRollupUpdate(ctx, db, p, o, s.id, s.data, s.mask[StageWorkflowRules])
		}
		if err != nil {
			return err
		}
	}
	if metadata.Recyclable(o) {
		user, err := auditUser(ctx, db, p)
		if err != nil {
			return err
		}
		s.extra = maps.Clone(s.extra)
		if s.extra == nil {
			s.extra = map[string]any{}
		}
		if create {
			stampCreate(user, s.extra, s.data)
		} else {
			s.stamps = stampUpdate(p, user, s.extra)
		}
	}
	ruleID := s.id
	if create {
		ruleID = ""
		if s.id == "" {
			if s.id, err = recordid.New(o.Prefix); err != nil {
				return dbError(err)
			}
		}
	}
	if s.cols, s.values, s.casts, err = columns(s.writeFields(), s.object, s.data); err != nil {
		return err
	}
	// D30-23: after field validation, before validation rules and the write.
	if !create {
		if err = runPrecondition(ctx, db, p, s.object, s.id); err != nil {
			return err
		}
	}
	if s.rules {
		return enforceWrite(ctx, db, p, o, ruleID, s.before, s.data, s.extra)
	}
	return nil
}

func (s *saveState) save(ctx context.Context) error {
	if s.op == "create" {
		return s.insert(ctx)
	}
	return s.update(ctx)
}

func (s *saveState) insert(ctx context.Context) error {
	db, p, object, id, extra := s.db, s.p, s.object, s.id, s.extra
	cols, values, casts := s.cols, s.values, s.casts
	numbers, err := allocateAutoNumbers(ctx, db, p, object, time.Now())
	if err != nil {
		return err
	}
	for _, n := range numbers {
		cols, values, casts = append(cols, pgx.Identifier{n.column}.Sanitize()), append(values, n.value), append(casts, "")
	}
	cols, values, casts = appendExtra(cols, values, casts, extra)
	cols = append([]string{"tenant_id", "id"}, cols...)
	values = append([]any{p.Tenant, id}, values...)
	casts = append([]string{"", ""}, casts...)
	marks := make([]string, len(values))
	for i := range marks {
		marks[i] = fmt.Sprintf("$%d%s", i+1, casts[i])
	}
	if _, err = db.Exec(ctx, "INSERT INTO "+table(p, object)+" ("+strings.Join(cols, ",")+") VALUES ("+strings.Join(marks, ",")+")", values...); err != nil {
		err = dbError(err)
	} else {
		err = dbError(syncSearch(ctx, db, p, object, id))
	}
	if err == nil || !s.hasHook() {
		s.resultID = id
	}
	return err
}

func (s *saveState) update(ctx context.Context) error {
	db, p, object, id, extra := s.db, s.p, s.object, s.id, s.extra
	cols, values, casts := s.cols, s.values, s.casts
	cols, values, casts = appendExtra(cols, values, casts, extra)
	sets := []string{}
	for i, c := range cols {
		sets = append(sets, fmt.Sprintf("%s=$%d%s", c, i+3, casts[i]))
	}
	sets = append(sets, s.stamps...)
	if len(sets) == 0 {
		sets = append(sets, "id=id")
	}
	values = append([]any{p.Tenant, id}, values...)
	tag, err := db.Exec(ctx, "UPDATE "+table(p, object)+" SET "+strings.Join(sets, ",")+" WHERE tenant_id=$1 AND id=$2", values...)
	if err != nil {
		return dbError(err)
	}
	if tag.RowsAffected() == 0 {
		return dbError(pgx.ErrNoRows)
	}
	// A submit may have won the row lock after the access stage.
	if err = checkApprovalLock(ctx, db, p, s.o, id); err != nil {
		return err
	}
	return dbError(syncSearch(ctx, db, p, object, id))
}

func (s *saveState) systemAfter(ctx context.Context) error {
	if s.hook.After != nil {
		row, err := hookRow(ctx, s.db, s.p, s.o, s.id, false)
		if err == nil {
			err = s.hook.After(ctx, s.db, s.p, s.op, s.id, s.before, row)
		}
		if err != nil {
			s.resultID = ""
			return err
		}
	}
	if s.hasHook() {
		s.resultID = s.id
	}
	return nil
}

func (s *saveState) share(ctx context.Context) error {
	id := s.id
	if s.op == "update" {
		s.translateErrors = false
		id = s.inputID
	}
	if err := touched(ctx, s.db, s.p, s.o, id); err != nil {
		return err
	}
	if s.transfer != nil {
		if err := s.transfer(); err != nil {
			return err
		}
	}
	// Plan 82 (D82-08): the active territory rules place a saved account.
	if s.o.Name == "Account" && !s.p.Load {
		return assignTerritories(ctx, s.db, s.p, id)
	}
	return nil
}
