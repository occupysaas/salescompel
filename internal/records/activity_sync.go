package records

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"
)

// Matches the What branches in deriveAccountID, including a Quote's account.
const whatSuppliesAccount = "left(what_id,3) IN ('001','006','0Q0')"

// The parent update already holds the row lock. Read its account once before
// updating the dependent activities, including ones hidden from the caller.
func syncActivityAccounts(ctx context.Context, db database, p Principal, recordID string) error {
	who, what := "", recordID
	match := "(what_id=$2 OR what_id IN (SELECT id FROM public.quotes WHERE tenant_id=$1 AND opportunity_id=$2))"
	if strings.HasPrefix(recordID, "003") {
		who, what = recordID, ""
		// An account-bearing What takes precedence even when its account is null.
		match = "who_id=$2 AND (" + whatSuppliesAccount + ") IS NOT TRUE"
	}
	account, err := deriveAccountID(ctx, db, p.Tenant, who, what)
	if err != nil {
		return err
	}
	for _, table := range []string{"public.tasks", "public.events"} {
		_, err = db.Exec(ctx, "UPDATE "+table+" SET account_id=nullif($3,'') WHERE tenant_id=$1 AND "+match, p.Tenant, recordID, account)
		if err != nil {
			return dbError(err)
		}
	}
	return nil
}

func moveLeadActivities(ctx context.Context, db database, p Principal, leadID, contactID, opportunityID, accountID string) error {
	for _, table := range []string{"public.tasks", "public.events"} {
		_, err := db.Exec(ctx, "UPDATE "+table+" SET who_id=$3, what_id=nullif($4,''), account_id=$5 WHERE tenant_id=$1 AND who_id=$2", p.Tenant, leadID, contactID, opportunityID, accountID)
		if err != nil {
			return dbError(err)
		}
	}
	_, err := db.Exec(ctx, "UPDATE public.notes SET parent_id=$3 WHERE tenant_id=$1 AND parent_id=$2", p.Tenant, leadID, contactID)
	return dbError(err)
}

func restoredActivities(object string) undeleteFunc {
	return func(ctx context.Context, db database, p Principal, s *restoreState) error {
		t := table(p, object)
		// Group by the effective parent so a shared parent is locked only once.
		rows, err := db.Query(ctx, `SELECT CASE WHEN `+whatSuppliesAccount+` THEN what_id ELSE coalesce(who_id,'') END AS parent,
 array_agg(id) FROM `+t+` WHERE tenant_id=$1 AND id=ANY($2) GROUP BY parent ORDER BY parent`, p.Tenant, s.set[object])
		if err != nil {
			return dbError(err)
		}
		type group struct {
			Parent string
			IDs    []string
		}
		groups, err := pgx.CollectRows(rows, pgx.RowToStructByPos[group])
		if err != nil {
			return dbError(err)
		}
		for _, g := range groups {
			account, err := accountFromActivityParent(ctx, db, p.Tenant, g.Parent)
			if err != nil {
				return err
			}
			if _, err = db.Exec(ctx, "UPDATE "+t+" SET account_id=nullif($3,'') WHERE tenant_id=$1 AND id=ANY($2)", p.Tenant, g.IDs, account); err != nil {
				return dbError(err)
			}
		}
		return nil
	}
}
