package records

import (
	"context"
	"maps"
	"salescompel/internal/metadata"
	"salescompel/internal/recordid"
	"strings"
)

func isPersonRecordType(ctx context.Context, db database, p Principal, id string) (bool, error) {
	if id == "" {
		return false, nil
	}
	var person bool
	err := db.QueryRow(ctx, "SELECT EXISTS(SELECT FROM sc_setup.record_types WHERE tenant_id=$1 AND id=$2 AND sobject_type='Account' AND is_person_type)", p.Tenant, id).Scan(&person)
	if err != nil {
		return false, dbError(err)
	}
	if person && !p.Catalog.PersonAccounts {
		return false, invalid("FEATURENOTENABLED", "Person accounts are not enabled for this organization.")
	}
	return person, nil
}

// Check the type before field resolution. A disabled snapshot does not
// describe the person fields in the same request.
func (s *saveState) checkDisabledPersonType(ctx context.Context) error {
	s.hook.After = nil // no Account mirror snapshots or extra row locks when disabled
	for key, v := range s.data {
		if strings.EqualFold(key, "RecordTypeId") {
			raw, _ := v.(string)
			if id, err := normalizeID(s.p, "RecordType", raw); err == nil {
				_, err = isPersonRecordType(ctx, s.db, s.p, id)
				return err
			}
		}
	}
	return nil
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
			d = maps.Clone(d)
			d["Name"] = personName(d)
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
			if _, ok := data[f.Account]; ok {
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
