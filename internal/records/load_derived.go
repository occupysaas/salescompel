package records

import (
	"context"
	"errors"
	"slices"

	"github.com/jackc/pgx/v5"
)

// DerivedTouch names a parent whose derived values a load-mode write left
// for the derived phase: Campaign (member and opportunity totals),
// Opportunity (line totals onto Amount) or Quote (line totals).
type DerivedTouch struct{ Object, ID string }

// DeferredTouches lists the parents this Tx's load-mode writes deferred
// derived work for, each once, in the order first seen. A touch from a write
// whose savepoint rolled back stays listed; RecomputeDerived skips a parent
// that no longer exists.
func (t *Tx) DeferredTouches() []DerivedTouch {
	if t.touches == nil {
		return nil
	}
	return slices.Clone(t.touches.list)
}

// RecomputeDerived runs the deferred derived work once per id: campaign
// totals for Campaign ids, line totals for Opportunity and Quote ids. Work
// that it defers in turn (campaign totals after an opportunity's Amount
// moves) runs before it returns, once per parent. An id with no row (its
// write rolled back) is skipped. In load mode it writes no
// OpportunityHistory row.
func (t *Tx) RecomputeDerived(ctx context.Context, object string, ids []string) error {
	pending := []DerivedTouch{}
	for _, id := range ids {
		pending = append(pending, DerivedTouch{object, id})
	}
	for len(pending) > 0 {
		nested := &touchSet{}
		inner := context.WithValue(ctx, touchKey{}, nested)
		for _, group := range groupTouches(pending) {
			if err := recomputeDerived(inner, t.db, t.principal, group.object, group.ids); err != nil {
				return err
			}
		}
		pending = nested.list
	}
	return nil
}

type touchGroup struct {
	object string
	ids    []string
}

// groupTouches groups touches by object in first-seen order, with each
// group's ids sorted and unique, the order its locks are taken in.
func groupTouches(touches []DerivedTouch) []touchGroup {
	var groups []touchGroup
	at := map[string]int{}
	for _, t := range touches {
		if t.ID == "" {
			continue
		}
		i, ok := at[t.Object]
		if !ok {
			i = len(groups)
			at[t.Object] = i
			groups = append(groups, touchGroup{object: t.Object})
		}
		groups[i].ids = append(groups[i].ids, t.ID)
	}
	for i := range groups {
		slices.Sort(groups[i].ids)
		groups[i].ids = slices.Compact(groups[i].ids)
	}
	return groups
}

func recomputeDerived(ctx context.Context, db database, p Principal, object string, ids []string) error {
	switch object {
	case "Campaign":
		return recountCampaigns(ctx, db, p, ids...)
	case "Opportunity":
		for _, id := range ids {
			// The lock lockOpportunity takes, keeping a missing row apart.
			var locked string
			err := db.QueryRow(ctx, "SELECT id FROM public.opportunities WHERE tenant_id=$1 AND id=$2 FOR NO KEY UPDATE", p.Tenant, id).Scan(&locked)
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			if err != nil {
				return dbError(err)
			}
			if err := rollUpOpportunity(ctx, db, p, id); err != nil {
				return err
			}
		}
		return nil
	case "Quote":
		for _, id := range ids {
			var opportunity string
			err := db.QueryRow(ctx, "SELECT opportunity_id FROM public.quotes WHERE tenant_id=$1 AND id=$2", p.Tenant, id).Scan(&opportunity)
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			if err != nil {
				return dbError(err)
			}
			if _, err := lockQuote(ctx, db, p, id); err != nil {
				return err
			}
			if err := recomputeQuote(ctx, db, p, id); err != nil {
				return err
			}
		}
		return nil
	}
	return invalid("INVALID_TYPE", "No derived values to recompute for "+object)
}
