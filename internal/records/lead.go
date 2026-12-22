package records

import (
	"context"
	"strings"
	"time"
)

func init() {
	h := campaignPersonHook("Lead")
	h.Before = withoutExtra(leadBefore)
	h.Load = LoadDefer
	registerHook("Lead", h)
}

// leadBefore normalizes blank Company to null when person accounts are enabled.
// It refuses an update of a converted lead. A load's update (its
// references phase) may set lookups on a converted lead it loaded as data.
func leadBefore(ctx context.Context, db database, p Principal, op, id string, data map[string]any) error {
	if company, ok := data["Company"].(string); p.Catalog.PersonAccounts && ok && strings.TrimSpace(company) == "" {
		data["Company"] = nil
	}
	if op != "update" || p.Load {
		return nil
	}
	return lockUnconvertedLead(ctx, db, p, id, "cannot reference converted lead")
}

// Hold the row lock until the caller's write commits so ordinary updates
// and conversions see the outcome of any concurrent conversion.
func lockUnconvertedLead(ctx context.Context, db database, p Principal, id, message string) error {
	var converted bool
	if err := db.QueryRow(ctx, "SELECT is_converted FROM public.leads WHERE tenant_id=$1 AND id=$2 FOR UPDATE", p.Tenant, id).Scan(&converted); err != nil {
		return dbError(err)
	}
	if converted {
		return invalid("CANNOT_UPDATE_CONVERTED_LEAD", message)
	}
	return nil
}

func markConverted(ctx context.Context, db database, p Principal, leadID, status, accountID, contactID string, opportunityID *string) error {
	if err := lockUnconvertedLead(ctx, db, p, leadID, "This lead was already converted."); err != nil {
		return err
	}
	return updateRecord(ctx, db, p, maskSystemUpdate, "Lead", leadID, nil, map[string]any{
		"status": status, "is_converted": true, "converted_date": time.Now().UTC(),
		"converted_account_id": accountID, "converted_contact_id": contactID, "converted_opportunity_id": opportunityID,
	})
}
