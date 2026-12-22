package records

import (
	"context"
	"reflect"
	"salescompel/internal/metadata"
)

type personMirrorKey struct{}

func directPersonContactError() error {
	return invalid("FIELD_INTEGRITY_EXCEPTION", "Cannot create or update a person contact directly. Use the person account instead.")
}

func personContactGuard(ctx context.Context, db database, p Principal, op, id string, data, extra map[string]any) error {
	if !p.Catalog.PersonAccounts {
		return nil
	}
	if ctx.Value(personMirrorKey{}) == true {
		if op == "create" {
			extra["is_person_account"] = true
		}
		return nil
	}
	// Resaves can skip StagePrepare and its early direct-write check.
	if data["IsPersonAccount"] == true {
		return directPersonContactError()
	}
	if op == "update" {
		var person bool
		if err := db.QueryRow(ctx, "SELECT is_person_account FROM public.contacts WHERE tenant_id=$1 AND id=$2", p.Tenant, id).Scan(&person); err != nil {
			return dbError(err)
		}
		if person {
			return directPersonContactError()
		}
	}
	if account, _ := data["AccountId"].(string); account != "" {
		var person bool
		if err := db.QueryRow(ctx, "SELECT EXISTS(SELECT FROM public.accounts WHERE tenant_id=$1 AND id=$2 AND is_person_account)", p.Tenant, account).Scan(&person); err != nil {
			return dbError(err)
		}
		if person {
			return fieldProblem("FIELD_INTEGRITY_EXCEPTION", "Cannot associate a contact with a person account.", "AccountId")
		}
	}
	return nil
}

func accountAfter(ctx context.Context, db database, p Principal, op, id string, before, data map[string]any) error {
	if !p.Catalog.PersonAccounts || data["IsPersonAccount"] != true {
		return nil
	}
	cid, _ := data["PersonContactId"].(string)
	d := map[string]any{}
	copyField := func(source, target string) {
		if !reflect.DeepEqual(before[source], data[source]) {
			d[target] = data[source]
		}
	}
	for _, f := range metadata.PersonFieldMap(*p.Catalog) {
		target, err := p.Catalog.Field("Contact", f.Contact)
		if err != nil {
			return err
		}
		if f.Contact != "MailingAddress" && ((op == "create" && target.Createable) || (op == "update" && target.Updateable)) {
			copyField(f.Account, f.Contact)
		}
	}
	copyField("OwnerId", "OwnerId")
	if p.Catalog.MultiCurrency {
		copyField("CurrencyIsoCode", "CurrencyIsoCode")
	}
	if op == "create" {
		d["AccountId"] = id
	}
	if len(d) == 0 {
		return nil
	}
	if op == "update" {
		if err := noteStamps(ctx, db, p, "public.contacts", "id=$2", cid); err != nil {
			return err
		}
	}
	// Use the hooked pipeline's preset ID and keep sharing maintenance,
	// without invoking user automation or inheriting the caller's Contact FLS.
	ctx = context.WithValue(withoutDefaultFormulas(withoutRules(ctx)), personMirrorKey{}, true)
	p = systemPrincipal(p)
	mask := stagesMask(StagePrepare, StageSystemBefore, StageValidate, StageSave, StageSystemAfter, StageRollups, StageSharing)
	s := newSaveState(db, p, op, "Contact", cid, d, mask)
	if op == "update" && d["OwnerId"] != nil {
		o, err := p.Catalog.Object("Contact")
		if err != nil {
			return err
		}
		s.transfer, err = checkUpdate(ctx, db, p, o, cid, d)
		if err != nil {
			return err
		}
	}
	_, err := s.run(ctx)
	return err
}
