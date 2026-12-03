package records

import (
	"context"

	"github.com/jackc/pgx/v5"
)

func init() {
	registerHook("Lead", Hook{Before: leadBefore})
}

// leadBefore applies the Lead write rules of
// docs/compat/plan-37-leads-conversion.md to every ordinary write. Conversion
// itself writes the lead without this hook.
func leadBefore(ctx context.Context, db database, p Principal, op, id string, data map[string]any) error {
	if op == "update" {
		// The lock makes an update that waited behind a conversion see its
		// result instead of writing to the converted lead. Like the conversion,
		// it leaves the foreign key checks of other writers alone.
		var converted bool
		if err := db.QueryRow(ctx, "SELECT is_converted FROM public.leads WHERE tenant_id=$1 AND id=$2"+conversionLock, p.Tenant, id).Scan(&converted); err != nil {
			return dbError(err)
		}
		if converted {
			return invalid("CANNOT_UPDATE_CONVERTED_LEAD", "A converted lead can't be changed.")
		}
	}
	status, present := data["Status"]
	if !present {
		return nil
	}
	converted, err := convertedLeadStatus(ctx, db, p, status)
	if err != nil {
		return err
	}
	if converted {
		return fieldProblem(integrityCode, "A converted status is set only by converting the lead.", "Status")
	}
	return nil
}

// convertedLeadStatus reports whether status is one that marks a converted
// lead. Status is an unrestricted picklist: a value outside the list is not.
func convertedLeadStatus(ctx context.Context, db database, p Principal, status any) (bool, error) {
	var converted bool
	err := db.QueryRow(ctx, "SELECT is_converted FROM sc_setup.lead_statuses WHERE tenant_id=$1 AND api_name=$2", p.Tenant, status).Scan(&converted)
	if err == pgx.ErrNoRows {
		return false, nil
	}
	return converted, dbError(err)
}
