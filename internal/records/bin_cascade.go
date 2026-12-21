package records

import (
	"context"
	"slices"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
)

// Rows that a parent's Cascade lookup removes never run their own delete
// hooks. Instead each hooked object that can be a cascade child declares a
// CascadeDelete in cascadeDeletes: given the whole set and its own cascaded ids, it reads and
// locks before the delete what its rows change outside the set, and adds the
// work for after the delete to cascadeEffects. Inside the set nothing needs
// fixing, because those rows go to the bin together and come back together.
// The deleted record itself keeps running its own hooks as before.

// cascadeEffects collects the work cascaded rows leave for after the delete.
// Campaigns are recounted once, last, so their locks keep the id order that
// recountCampaigns takes everywhere else. rollups are the roll-up masters
// the delete's lock step locked and that survive it, calculated before the
// campaigns (departure 9).
type cascadeEffects struct {
	campaigns []string
	rollups   map[string][]string
}

type cascadeFunc func(context.Context, database, Principal, binSet, []string, *cascadeEffects) error

// cascadeDeletes holds the CascadeDelete of each hooked object that a
// parent's cascade can remove. It is a package variable, set before any
// init registers hooks, so the two never depend on file order.
var cascadeDeletes = map[string]cascadeFunc{
	"CampaignMember": campaignMemberCascade,
	"Opportunity":    opportunityCascade,
	// Contact: its campaign members are in the set and recount their
	// campaigns; quotes and converted leads pointing at it are SetNull
	// links. Lead is never a cascade child, but shares the hook.
	"Contact": insideSet,
	"Lead":    insideSet,
	"Task":    insideSet,
	"Event":   insideSet,
	"Note":    insideSet,
	// An email leaves with its RelatedTo record, its relations with it. A
	// Task it names stays, with ActivityId null by the foreign key.
	"EmailMessage":         insideSet,
	"EmailMessageRelation": insideSet,
	// A status leaves only with its campaign. Line items, quotes and quote
	// lines leave only with their opportunity or quote, which holds the
	// totals and the sync pair they would update. A price leaves with its
	// product (all of the product's prices go) or with a custom price book.
	"CampaignMemberStatus": insideSet,
	"OpportunityLineItem":  insideSet,
	"Quote":                insideSet,
	"QuoteLineItem":        insideSet,
	"PricebookEntry":       insideSet,
}

// insideSet is the CascadeDelete of an object whose delete hooks only change
// rows that leave with it.
func insideSet(context.Context, database, Principal, binSet, []string, *cascadeEffects) error {
	return nil
}

// prepareCascade runs the CascadeDelete of every object in the set for its
// rows other than the root, then hands the roll-up masters of rd, the
// delete's lock step (nil when it locked none), to the effects.
func prepareCascade(ctx context.Context, db database, p Principal, object, root string, set binSet, rd *rollupDelete) (*cascadeEffects, error) {
	if object == "Contact" && p.Catalog.PersonAccounts {
		if err := personContactBeforeDelete(ctx, db, p, root); err != nil {
			return nil, err
		}
	}
	fx := &cascadeEffects{}
	for _, name := range set.objects() {
		cascade := cascadeDeletes[name]
		if cascade == nil {
			continue
		}
		ids := set[name]
		if name == object {
			ids = slices.DeleteFunc(slices.Clone(ids), func(id string) bool { return id == root })
		}
		if len(ids) == 0 {
			continue
		}
		if err := cascade(ctx, db, p, set, ids, fx); err != nil {
			return nil, err
		}
	}
	if err := rd.collect(ctx, db, p, set, fx); err != nil {
		return nil, err
	}
	return fx, nil
}

// run does the collected work once the rows are gone: the roll-ups, then the
// campaigns. The roll-up masters were locked by the delete's lock step; they
// are locked again first, as rollupWrite.finish does, which does not wait.
func (fx *cascadeEffects) run(ctx context.Context, db database, p Principal) error {
	if len(fx.rollups) > 0 {
		if err := lockRollupMasters(ctx, db, p, fx.rollups, nil); err != nil {
			return err
		}
		if err := calculateAndQueue(ctx, db, p, fx.rollups, ""); err != nil {
			return err
		}
	}
	sort.Strings(fx.campaigns)
	return recountCampaigns(ctx, db, p, slices.Compact(fx.campaigns)...)
}

// campaignMemberCascade recounts the campaigns, outside the set, of members
// that leave with their lead or contact.
func campaignMemberCascade(ctx context.Context, db database, p Principal, set binSet, ids []string, fx *cascadeEffects) error {
	return collectCampaigns(ctx, db, p, "SELECT DISTINCT campaign_id FROM public.campaign_members WHERE tenant_id=$1 AND id=ANY($2) AND campaign_id<>ALL($3)", ids, set, fx)
}

// opportunityCascade recounts the campaigns of opportunities that leave with
// their account.
func opportunityCascade(ctx context.Context, db database, p Principal, set binSet, ids []string, fx *cascadeEffects) error {
	return collectCampaigns(ctx, db, p, "SELECT DISTINCT campaign_id FROM public.opportunities WHERE tenant_id=$1 AND id=ANY($2) AND campaign_id IS NOT NULL AND campaign_id<>ALL($3)", ids, set, fx)
}

func collectCampaigns(ctx context.Context, db database, p Principal, sql string, ids []string, set binSet, fx *cascadeEffects) error {
	rows, err := db.Query(ctx, sql, p.Tenant, ids, set.of("Campaign"))
	if err != nil {
		return dbError(err)
	}
	found, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return dbError(err)
	}
	fx.campaigns = append(fx.campaigns, found...)
	return nil
}

func init() {
	registerHook("Account", Hook{Before: accountBefore, After: accountAfter, BeforeDelete: accountBeforeDelete, Load: LoadKeep})
}

// accountBeforeDelete refuses to delete an Account with a closed-won
// Opportunity (D30-12). It locks the Account and its Opportunities first, in
// the order the cascade locks them, so none can be won while it decides.
// SalesCompel has no Case or Contract object, so their blockers do not apply.
func accountBeforeDelete(ctx context.Context, db database, p Principal, id string) error {
	if err := accountTree.beforeDelete(ctx, db, p, id); err != nil {
		return err
	}
	var name *string
	if err := db.QueryRow(ctx, "SELECT name FROM public.accounts WHERE tenant_id=$1 AND id=$2 FOR UPDATE", p.Tenant, id).Scan(&name); err != nil {
		return dbError(err)
	}
	rows, err := db.Query(ctx, "SELECT coalesce(name,''),is_won FROM public.opportunities WHERE tenant_id=$1 AND account_id=$2 ORDER BY id FOR UPDATE", p.Tenant, id)
	if err != nil {
		return dbError(err)
	}
	var won []string
	for rows.Next() {
		var opportunity string
		var isWon bool
		if err = rows.Scan(&opportunity, &isWon); err != nil {
			rows.Close()
			return dbError(err)
		}
		if isWon {
			won = append(won, opportunity)
		}
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return dbError(err)
	}
	if len(won) == 0 {
		return nil
	}
	sort.Strings(won)
	account := ""
	if name != nil {
		account = *name
	}
	e := invalid("DELETE_FAILED", "Your attempt to delete "+account+" could not be completed because some opportunities in that account were closed won. The opportunities that could not be deleted are shown below.: "+strings.Join(won, ", ")+"\n")
	e.(*APIError).Fields = []string{}
	return e
}
