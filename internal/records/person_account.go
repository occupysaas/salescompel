package records

import (
	"context"
	"maps"
	"salescompel/internal/fieldtype"
	"salescompel/internal/metadata"
	"salescompel/internal/recordid"
	"strings"
)

func isPersonRecordType(ctx context.Context, db database, p Principal, id string) (bool, error) {
	if !p.Catalog.PersonAccounts || id == "" {
		return false, nil
	}
	var person bool
	err := db.QueryRow(ctx, "SELECT EXISTS(SELECT FROM sc_setup.record_types WHERE tenant_id=$1 AND id=$2 AND sobject_type='Account' AND is_person_type)", p.Tenant, id).Scan(&person)
	if err != nil {
		return false, dbError(err)
	}
	return person, nil
}

// Validate caller fields before flows. Account.Before supplies the final Name
// from the post-flow values, so defer its required check to prepareRecord.
func (s *saveState) validateHookInput(ctx context.Context) error {
	d := s.data
	if s.object == "Contact" && s.p.Catalog.PersonAccounts && d["IsPersonAccount"] == true {
		return directPersonContactError()
	}
	if s.object == "Account" && s.op == "create" && s.p.Catalog.PersonAccounts && d["Name"] == nil {
		person, err := personAccountCreateType(ctx, s.db, s.p, d)
		if err != nil {
			return err
		}
		if person {
			name := personName(d)
			if name == "" {
				return fieldProblem("REQUIRED_FIELD_MISSING", "Required value is missing", "LastName")
			}
			d = maps.Clone(d)
			d["Name"] = name
		}
	}
	return Validate(s.p, s.object, d, s.op == "create")
}

func personName(d map[string]any) string {
	first, _ := d["FirstName"].(string)
	last, _ := d["LastName"].(string)
	return strings.TrimSpace(first + " " + last)
}

func accountBefore(ctx context.Context, db database, p Principal, op, id string, data, extra map[string]any) error {
	if err := accountTree.before(ctx, db, p, op, id, data, extra); err != nil {
		return err
	}
	return personAccountBefore(ctx, db, p, op, id, data, extra)
}

// Resolve the profile default without marking it as caller-supplied.
func personAccountCreateType(ctx context.Context, db database, p Principal, data map[string]any) (bool, error) {
	if data["RecordTypeId"] == nil {
		data = map[string]any{}
		if err := applyRecordType(ctx, db, p, "Account", data, true); err != nil {
			return false, err
		}
	}
	typ, _ := data["RecordTypeId"].(string)
	return isPersonRecordType(ctx, db, p, typ)
}

// Only a field update from the approval itself may edit a locked pair.
// System resaves can bypass the ordinary access stage.
type approvalPersonTargetKey struct{}

func checkPersonLock(ctx context.Context, db database, tenant, id string) error {
	var locked bool
	if err := db.QueryRow(ctx, `SELECT EXISTS(SELECT FROM sc_setup.process_instance_rows WHERE tenant_id=$1 AND target_object_id=$2 AND locked)`, tenant, id).Scan(&locked); err != nil {
		return dbError(err)
	}
	if locked {
		return errEntityLocked
	}
	return nil
}

func personAccountBefore(ctx context.Context, db database, p Principal, op, id string, data, extra map[string]any) error {
	if !p.Catalog.PersonAccounts {
		return nil
	}
	var old map[string]any
	var person bool
	var err error
	if op == "update" {
		old, err = hookRow(ctx, db, p, accountObject(p), id, true)
		if err != nil {
			return err
		}
		person = old["IsPersonAccount"] == true
		if person && ctx.Value(approvalPersonTargetKey{}) != id {
			if err = checkPersonLock(ctx, db, p.Tenant, id); err != nil {
				return err
			}
		}
		if rt, set := data["RecordTypeId"]; set {
			typ, _ := rt.(string)
			target, e := isPersonRecordType(ctx, db, p, typ)
			if e != nil {
				return e
			}
			if target != person {
				return fieldProblem("FIELD_INTEGRITY_EXCEPTION", "Cannot change the record type between business and person accounts.", "RecordTypeId")
			}
		}
	} else {
		person, err = personAccountCreateType(ctx, db, p, data)
		if err != nil {
			return err
		}
	}
	refuse := func(name string) error {
		return fieldProblem("INVALID_FIELD_FOR_INSERT_UPDATE", "Unable to create/update fields: "+name, name)
	}
	if !person {
		for _, f := range metadata.PersonFieldMap(*p.Catalog) {
			if v, ok := data[f.Account]; ok {
				field, err := p.Catalog.Field("Account", f.Account)
				if err != nil {
					return err
				}
				if v == nil || (field.Kind() == fieldtype.Checkbox && v == false) {
					delete(data, f.Account)
					continue
				}
				return refuse(f.Account)
			}
		}
		return nil
	}
	if _, ok := data["Name"]; ok {
		return refuse("Name")
	}
	_, first := data["FirstName"]
	_, last := data["LastName"]
	if old == nil || first || last {
		current := map[string]any{"FirstName": old["FirstName"], "LastName": old["LastName"]}
		maps.Copy(current, data)
		surname, _ := current["LastName"].(string)
		if strings.TrimSpace(surname) == "" {
			return fieldProblem("REQUIRED_FIELD_MISSING", "Required value is missing", "LastName")
		}
		data["Name"] = personName(current)
	}
	if old == nil {
		contact, e := p.Catalog.Object("Contact")
		if e != nil {
			return e
		}
		cid, e := recordid.New(contact.Prefix)
		if e != nil {
			return dbError(e)
		}
		extra["is_person_account"] = true
		extra["person_contact_id"] = cid
	}
	return nil
}

// personContactBeforeDelete runs only for the locked root of a delete.
// Contacts reached through AccountId leave with their Account.
func personContactBeforeDelete(ctx context.Context, db database, p Principal, id string) error {
	var person bool
	if err := db.QueryRow(ctx, "SELECT is_person_account FROM public.contacts WHERE tenant_id=$1 AND id=$2", p.Tenant, id).Scan(&person); err != nil {
		return dbError(err)
	}
	if person {
		return invalid("DELETE_FAILED", "Cannot delete a person contact directly. Delete the person account instead.")
	}
	return nil
}
