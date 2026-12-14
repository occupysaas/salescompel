package records

import (
	"context"
	"errors"
	"maps"

	"github.com/jackc/pgx/v5"
)

// lockUpsertParent keeps the lock order of activities (parent, then activity;
// Plan 40 record, "Locking") for an upsert that names a parent: matchKey locks
// the activity before the update's hook would lock the parent, which can
// deadlock with a move of that parent. recheck, called once the match is
// locked, refuses an activity whose parent changed in between. A parent the
// caller can't use ends the upsert with the update's answer, before the match
// is locked (upsertRefusal).
func lockUpsertParent(ctx context.Context, db database, p Principal, o Object, byID bool, key Field, value, canonical string, data map[string]any) (recheck func(locked []string) error, err error) {
	none := func([]string) error { return nil }
	if (o.Name != "Task" && o.Name != "Event") || (byID && value == "") {
		return none, nil
	}
	// The write itself reports values that don't normalize.
	data, err = canonicalFields(p, o.Name, data)
	if err != nil {
		return none, nil
	}
	if data, err = normalizeReferences(p, o.Name, data); err != nil {
		return none, nil
	}
	sent := sentRefs(data)
	if len(sent) == 0 {
		return none, nil
	}
	from, access, args, err := keyRows(p, o, byID, key, value, canonical)
	if err != nil {
		return nil, err
	}
	rows, err := db.Query(ctx, "SELECT r.id,coalesce(r.who_id,''),coalesce(r.what_id,'')"+from+access+" LIMIT 2", args...)
	if err != nil {
		return nil, err
	}
	type match struct{ ID, Who, What string }
	found, err := pgx.CollectRows(rows, pgx.RowToStructByPos[match])
	if err != nil {
		return nil, err
	}
	changed := &APIError{Status: 409, Code: "UNABLE_TO_LOCK_ROW", Message: "Activity references changed concurrently. Retry the update."}
	if len(found) != 1 {
		return func(locked []string) error {
			if len(locked) == 1 {
				return changed // it came after the read, so its parent isn't locked
			}
			return nil
		}, nil
	}
	who, what := found[0].Who, found[0].What
	if v, ok := sent["WhoId"]; ok {
		who, _ = v.(string)
	}
	if v, ok := sent["WhatId"]; ok {
		what, _ = v.(string)
	}
	if err = checkLookups(ctx, db, p, o.Name, sent); err != nil {
		var refused *APIError
		if errors.As(err, &refused) && refused.Status < 500 {
			// The upsert ends here, before the activity is locked (F48-33):
			// had it gone on, access granted before the update's hook would
			// let the hook lock the parent after the activity.
			fields := maps.Clone(data)
			if !byID {
				delete(fields, key.Name) // the update doesn't write the key
			}
			return nil, upsertRefusal(ctx, db, p, o, found[0].ID, fields, who, what, err)
		}
		return nil, err
	}
	if _, err = deriveAccountID(ctx, db, p.Tenant, who, what); err != nil {
		return nil, err
	}
	return func(locked []string) error {
		if len(locked) != 1 {
			return nil
		}
		var now match
		if err := db.QueryRow(ctx, "SELECT id,coalesce(who_id,''),coalesce(what_id,'') FROM "+o.TableSQL()+" WHERE tenant_id=$1 AND id=$2", p.Tenant, locked[0]).Scan(&now.ID, &now.Who, &now.What); err != nil {
			return dbError(err)
		}
		_, whoSent := sent["WhoId"]
		_, whatSent := sent["WhatId"]
		if now.ID != found[0].ID || (!whoSent && now.Who != found[0].Who) || (!whatSent && now.What != found[0].What) {
			return changed
		}
		return nil
	}, nil
}

// upsertRefusal is what the update of the one readable match answers when
// its hook refuses a parent (refusal, from checkLookups): the checks update
// and activityBefore make before that refusal come first, in their order, and
// the refusal is reported as update reports it. None of them locks a row.
func upsertRefusal(ctx context.Context, db database, p Principal, o Object, id string, data map[string]any, who, what string, refusal error) error {
	if _, err := writeAccess(p, o.Name, "update", data); err != nil {
		return err
	}
	if _, err := checkUpdate(ctx, db, p, o, id, data); err != nil {
		return deletedLookup(ctx, db, p, o.Name, data, deletedTarget(ctx, db, p, o.Name, id, err))
	}
	if !p.Load && data["IsRecurrence"] == true {
		return fieldProblem("FIELD_INTEGRITY_EXCEPTION", "Recurring activities aren't supported yet.", "IsRecurrence")
	}
	if err := checkWhoWhat(p, o.Name, who, what); err != nil {
		return err
	}
	return deletedLookup(ctx, db, p, o.Name, data, refusal)
}
