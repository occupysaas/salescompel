package records

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
)

// Matches the What branches in deriveAccountID, including a Quote's account.
const whatSuppliesAccount = "left(what_id,3) IN ('001','006','0Q0')"

const opportunityActivityMatch = "(what_id=$2 OR what_id IN (SELECT id FROM public.quotes WHERE tenant_id=$1 AND opportunity_id=$2))"

// The parent update already holds the row lock. Read its account once before
// updating the dependent activities, including ones hidden from the caller.
func syncActivityAccounts(ctx context.Context, db database, p Principal, recordID string) error {
	who, what := "", recordID
	match := opportunityActivityMatch
	if strings.HasPrefix(recordID, "003") {
		who, what = recordID, ""
		// An account-bearing What takes precedence even when its account is null.
		match = "who_id=$2 AND (" + whatSuppliesAccount + ") IS NOT TRUE"
	}
	account, err := deriveAccountID(ctx, db, p.Tenant, who, what)
	if err != nil {
		return err
	}
	// cascadeFrom visits objects by API name, then locks matching rows by ID.
	for _, table := range []string{"public.events", "public.tasks"} {
		_, err = db.Exec(ctx, "UPDATE "+table+" SET account_id=nullif($3,''),system_modstamp=now() WHERE tenant_id=$1 AND id IN (SELECT id FROM "+table+" WHERE tenant_id=$1 AND "+match+" ORDER BY id FOR NO KEY UPDATE)", p.Tenant, recordID, account)
		if err != nil {
			return dbError(err)
		}
	}
	return nil
}

func moveLeadActivities(ctx context.Context, db database, p Principal, leadID, contactID, opportunityID, accountID string) error {
	for _, table := range []string{"public.events", "public.tasks"} {
		_, err := db.Exec(ctx, "UPDATE "+table+" SET who_id=$3, what_id=nullif($4,''), account_id=$5,system_modstamp=now() WHERE tenant_id=$1 AND id IN (SELECT id FROM "+table+" WHERE tenant_id=$1 AND who_id=$2 ORDER BY id FOR NO KEY UPDATE)", p.Tenant, leadID, contactID, opportunityID, accountID)
		if err != nil {
			return dbError(err)
		}
	}
	_, err := db.Exec(ctx, "UPDATE public.notes SET parent_id=$3,system_modstamp=now() WHERE tenant_id=$1 AND parent_id=$2", p.Tenant, leadID, contactID)
	return dbError(err)
}

const activityAccountParent = "CASE WHEN " + whatSuppliesAccount + " THEN what_id ELSE coalesce(who_id,'') END"

// Take the live parent locks before restoreObject or applyLinks can lock a
// child. Parents in the bin will be locked by our own inserts.
func lockRestoreActivityParents(ctx context.Context, db database, p Principal, roots []string, set binSet, links []Link) error {
	var selects []string
	for _, name := range []string{"Event", "Task"} {
		if len(set[name]) == 0 {
			continue
		}
		o, err := p.Catalog.Object(name)
		if err != nil {
			return err
		}
		selects = append(selects, "SELECT "+activityAccountParent+" AS parent FROM "+metadata.BinTableSQL(o)+" WHERE tenant_id=$1 AND delete_root=ANY($2)")
	}
	if len(selects) == 0 {
		return nil
	}
	// A SetNull Quote may be unrelated to the effective activity parent.
	// Take its final write lock now, before inserting activities or acquiring
	// a weaker lock that applyLinks would later have to upgrade.
	quoteLinks := map[string]bool{}
	var quotes []string
	for _, link := range links {
		if link.Object == "Quote" && !quoteLinks[link.ID] {
			quotes = append(quotes, link.ID)
			quoteLinks[link.ID] = true
		}
	}
	selects = append(selects, "SELECT unnest($3::varchar[]) AS parent")
	// Include each live Quote's Opportunity so all Opportunity locks precede
	// Quote locks, including when several activities have different parents.
	query := `WITH parents AS (` + strings.Join(selects, " UNION ALL ") + `)
 SELECT parent FROM parents
 UNION SELECT opportunity_id FROM public.quotes WHERE tenant_id=$1 AND id IN (SELECT parent FROM parents)
 UNION SELECT opportunity_id FROM sc_bin.quotes WHERE tenant_id=$1 AND delete_root=ANY($2) AND id IN (SELECT parent FROM parents)
 ORDER BY 1`
	rows, err := db.Query(ctx, query, p.Tenant, roots, quotes)
	if err != nil {
		return dbError(err)
	}
	parents, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return dbError(err)
	}
	for _, id := range parents {
		if quoteLinks[id] {
			if _, err := db.Exec(ctx, "SELECT id FROM public.quotes WHERE tenant_id=$1 AND id=$2 FOR NO KEY UPDATE", p.Tenant, id); err != nil {
				return dbError(err)
			}
			continue
		}
		if _, err := accountFromActivityParent(ctx, db, p.Tenant, id); err != nil {
			return err
		}
	}
	return nil
}

func restoredActivities(object string) undeleteFunc {
	return func(ctx context.Context, db database, p Principal, s *restoreState) error {
		t := table(p, object)
		// Group by the effective parent so a shared parent is locked only once.
		rows, err := db.Query(ctx, `SELECT `+activityAccountParent+` AS parent,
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
