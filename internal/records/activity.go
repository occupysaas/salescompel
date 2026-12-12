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
func deriveAccountID(ctx context.Context, db database, who, what string) (string, error) {
	var table, id string
	switch {
	case strings.HasPrefix(what, "001"):
		return what, nil
	case strings.HasPrefix(what, "006"):
		table, id = "public.opportunities", what
	case strings.HasPrefix(what, "0Q0"):
		table, id = "public.quotes", what
	case strings.HasPrefix(who, "003"):
		table, id = "public.contacts", who
	default:
		return "", nil
	}
	// A missing or deleted lookup gets the ordinary checkLookups error on write.
	var account string
	err := db.QueryRow(ctx, "SELECT coalesce((SELECT account_id FROM "+table+" WHERE tenant_id=current_setting('salescompel.tenant_id') AND id=$1 FOR SHARE),'')", id).Scan(&account)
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

func taskBefore(ctx context.Context, db database, p Principal, op, id string, data, extra map[string]any) error {
	if !p.Load && data["IsRecurrence"] == true {
		return fieldProblem("FIELD_INTEGRITY_EXCEPTION", "Recurring activities aren't supported yet.", "IsRecurrence")
	}
	row := map[string]any{}
	if op == "update" {
		object, err := p.Catalog.Object("Task")
		if err != nil {
			return err
		}
		row, err = hookRow(ctx, db, p, object, id, true)
		if err != nil {
			return err
		}
	}
	wasClosed := row["Status"] == "Completed"
	maps.Copy(row, data)
	who, _ := row["WhoId"].(string)
	what, _ := row["WhatId"].(string)
	if err := checkWhoWhat(p, "Task", who, what); err != nil {
		return err
	}
	set := func(name, column string, value any) {
		if _, supplied := data[name]; !p.Load || !supplied {
			extra[column] = value
		}
	}
	_, whoSent := data["WhoId"]
	_, whatSent := data["WhatId"]
	if op == "create" || whoSent || whatSent {
		account, err := deriveAccountID(ctx, db, who, what)
		if err != nil {
			return err
		}
		set("AccountId", "account_id", userValue(account))
	}
	if op == "create" || whoSent {
		set("WhoCount", "who_count", activityCount(who))
	}
	if op == "create" || whatSent {
		set("WhatCount", "what_count", activityCount(what))
	}
	if _, sent := data["Priority"]; op == "create" || sent {
		set("IsHighPriority", "is_high_priority", row["Priority"] == "High")
	}
	if _, sent := data["Status"]; op == "create" || sent {
		closed := row["Status"] == "Completed"
		set("IsClosed", "is_closed", closed)
		if closed != wasClosed {
			var completed any
			if closed {
				var now time.Time
				if err := db.QueryRow(ctx, "SELECT now()").Scan(&now); err != nil {
					return dbError(err)
				}
				completed = now
			}
			set("CompletedDateTime", "completed_date_time", completed)
		}
	}
	return nil
}
