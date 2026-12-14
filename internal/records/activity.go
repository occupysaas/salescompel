package records

import (
	"context"
	"maps"
	"strings"
	"time"

	"salescompel/internal/recordid"
)

func checkWhoWhat(p Principal, object string, who, what string) error {
	for _, ref := range []struct{ name, label, id string }{{"WhoId", "Name ID", who}, {"WhatId", "Related To ID", what}} {
		if ref.id == "" {
			continue
		}
		f, err := p.Catalog.Field(object, ref.name)
		if err != nil {
			return err
		}
		if _, ok := p.Catalog.ReferenceTarget(f, ref.id); !ok {
			// Malformed IDs still go through the ordinary lookup parser.
			if _, err := recordid.Normalize("", ref.id); err == nil {
				return fieldProblem("FIELD_INTEGRITY_EXCEPTION", ref.label+": id value of incorrect type: "+ref.id, ref.name)
			}
		}
	}
	if strings.HasPrefix(who, "00Q") && what != "" {
		return &APIError{Status: 400, Code: "FIELD_INTEGRITY_EXCEPTION", Message: "field integrity exception: WhoId, WhatId (cannot specify whatID with lead whoID: 1)", Fields: []string{"WhoId", "WhatId"}}
	}
	return nil
}

// deriveAccountID consumes normalized references in a tenant-scoped records transaction.
func deriveAccountID(ctx context.Context, db database, tenant, who, what string) (string, error) {
	parent := who
	if strings.HasPrefix(what, "001") || strings.HasPrefix(what, "006") || strings.HasPrefix(what, "0Q0") {
		parent = what
	}
	if strings.HasPrefix(parent, "0Q0") {
		// Follow the Opportunity → Quote lock order and serialize a
		// quote-linked create or reparent with the move before reading the quote.
		if _, err := db.Exec(ctx, `SELECT id FROM public.opportunities WHERE tenant_id=$1
 AND id=(SELECT opportunity_id FROM public.quotes WHERE tenant_id=$1 AND id=$2) FOR SHARE`, tenant, parent); err != nil {
			return "", dbError(err)
		}
	}
	return accountFromActivityParent(ctx, db, tenant, parent)
}

func accountFromActivityParent(ctx context.Context, db database, tenant, id string) (string, error) {
	var table string
	switch {
	case strings.HasPrefix(id, "001"):
		return id, nil
	case strings.HasPrefix(id, "006"):
		table = "public.opportunities"
	case strings.HasPrefix(id, "0Q0"):
		table = "public.quotes"
	case strings.HasPrefix(id, "003"):
		table = "public.contacts"
	default:
		return "", nil
	}
	// A missing or deleted lookup gets the ordinary checkLookups error on write.
	var account string
	err := db.QueryRow(ctx, "SELECT coalesce((SELECT account_id FROM "+table+" WHERE tenant_id=$1 AND id=$2 FOR SHARE),'')", tenant, id).Scan(&account)
	if err != nil {
		return "", dbError(err)
	}
	return account, nil
}

func activityCount(id string) int {
	if id == "" {
		return 0
	}
	return 1
}

func setActivityDerived(p Principal, data, extra map[string]any, name, column string, value any) {
	if _, supplied := data[name]; !p.Load || !supplied {
		extra[column] = value
	}
}

// sentRefs are the parents data names.
func sentRefs(data map[string]any) map[string]any {
	refs := map[string]any{}
	for _, name := range []string{"WhoId", "WhatId"} {
		if v, ok := data[name]; ok {
			refs[name] = v
		}
	}
	return refs
}

func activityBefore(ctx context.Context, db database, p Principal, objectName, op, id string, data, extra map[string]any) (map[string]any, error) {
	if !p.Load && data["IsRecurrence"] == true {
		return nil, fieldProblem("FIELD_INTEGRITY_EXCEPTION", "Recurring activities aren't supported yet.", "IsRecurrence")
	}
	_, whoSent := data["WhoId"]
	_, whatSent := data["WhatId"]
	patchRefs := whoSent || whatSent
	var object Object
	row := map[string]any{}
	if op == "update" {
		var err error
		object, err = p.Catalog.Object(objectName)
		if err != nil {
			return nil, err
		}
		row, err = hookRow(ctx, db, p, object, id, !patchRefs)
		if err != nil {
			return nil, err
		}
	}
	merged := maps.Clone(row)
	maps.Copy(merged, data)
	who, _ := merged["WhoId"].(string)
	what, _ := merged["WhatId"].(string)
	if err := checkWhoWhat(p, objectName, who, what); err != nil {
		return nil, err
	}
	if op == "create" || patchRefs {
		// Refuse a parent the caller can't read before locking it: waiting for
		// its lock would tell that it exists. The write checks again after.
		if err := checkLookups(ctx, db, p, objectName, sentRefs(data)); err != nil {
			return nil, err
		}
		account, err := deriveAccountID(ctx, db, p.Tenant, who, what)
		if err != nil {
			return nil, err
		}
		if op == "update" {
			// Lock the activity after its parent, then use current status and time
			// fields. A concurrent reparent can invalidate a reference we used.
			current, err := hookRow(ctx, db, p, object, id, true)
			if err != nil {
				return nil, err
			}
			if (!whoSent && current["WhoId"] != row["WhoId"]) || (!whatSent && current["WhatId"] != row["WhatId"]) {
				return nil, &APIError{Status: 409, Code: "UNABLE_TO_LOCK_ROW", Message: "Activity references changed concurrently. Retry the update."}
			}
			row = current
		}
		setActivityDerived(p, data, extra, "AccountId", "account_id", userValue(account))
	}
	if op == "create" || whoSent {
		setActivityDerived(p, data, extra, "WhoCount", "who_count", activityCount(who))
	}
	if op == "create" || whatSent {
		setActivityDerived(p, data, extra, "WhatCount", "what_count", activityCount(what))
	}
	return row, nil
}

func taskBefore(ctx context.Context, db database, p Principal, op, id string, data, extra map[string]any) error {
	row, err := activityBefore(ctx, db, p, "Task", op, id, data, extra)
	if err != nil {
		return err
	}
	wasClosed := row["Status"] == "Completed"
	maps.Copy(row, data)
	if _, sent := data["Priority"]; op == "create" || sent {
		setActivityDerived(p, data, extra, "IsHighPriority", "is_high_priority", row["Priority"] == "High")
	}
	if _, sent := data["Status"]; op == "create" || sent {
		closed := row["Status"] == "Completed"
		setActivityDerived(p, data, extra, "IsClosed", "is_closed", closed)
		if closed != wasClosed {
			var completed any
			if closed {
				var now time.Time
				if err := db.QueryRow(ctx, "SELECT now()").Scan(&now); err != nil {
					return dbError(err)
				}
				completed = now
			}
			setActivityDerived(p, data, extra, "CompletedDateTime", "completed_date_time", completed)
		}
	}
	return nil
}
