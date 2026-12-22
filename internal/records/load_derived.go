package records

import (
	"context"
	"errors"
	"slices"

	"github.com/jackc/pgx/v5"
)

// DerivedTouch names a parent whose derived values a load-mode write left
// for the derived phase: Campaign (member and opportunity totals),
// Opportunity (line totals onto Amount), Quote (line totals), or a roll-up
// master of any object (its roll-up summary fields).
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
// totals for Campaign ids and line totals for Opportunity and Quote ids,
// then the roll-up summary fields of a roll-up master of any object.
// Work that it defers in turn (campaign totals after an opportunity's Amount
// moves) runs before it returns, once per parent. An id with no row (its
// write rolled back) is skipped. In load mode it writes no
// OpportunityHistory row. An object with neither roll-ups nor derived
// values is INVALID_TYPE.
func (t *Tx) RecomputeDerived(ctx context.Context, object string, ids []string) error {
	// The roll-up step reads the catalog through the principal, so it is the
	// Tx's own catalog, as in RollupBatch.
	p := t.principal
	p.Catalog = &t.catalog
	pending := []DerivedTouch{}
	for _, id := range ids {
		pending = append(pending, DerivedTouch{object, id})
	}
	for len(pending) > 0 {
		nested := &touchSet{}
		inner := t.withStamps(context.WithValue(ctx, touchKey{}, nested))
		for _, group := range groupTouches(pending) {
			// The load follows the parents it recomputes (load_stamps.go).
			if o, err := t.catalog.Object(group.object); err == nil && o.Table != "" {
				if err := noteStamps(inner, t.db, p, o.TableSQL(), "id=ANY($2)", group.ids); err != nil {
					return err
				}
			}
			if err := recomputeDerived(inner, t.db, p, group.object, group.ids); err != nil {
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

// recomputeDerived runs object's own arm, then calculates the roll-ups of
// object's ids (recomputeRollups). The arm goes first so its locks keep their
// order: a Quote arm locks the quote's opportunity before the quote, which
// the roll-up step would otherwise lock first. The roll-up step then takes
// only locks the arm already holds. An object with roll-ups and no arm has
// only the roll-ups; one with neither is INVALID_TYPE.
func recomputeDerived(ctx context.Context, db database, p Principal, object string, ids []string) error {
	arm, err := recomputeOwn(ctx, db, p, object, ids)
	if err != nil {
		return err
	}
	has, err := recomputeRollups(ctx, db, p, object, ids)
	if err != nil {
		return err
	}
	if !arm && !has {
		return invalid("INVALID_TYPE", "No derived values to recompute for "+object)
	}
	return nil
}

// recomputeOwn runs the derived values of Campaign, Opportunity and Quote
// ids; ok is false for any other object.
func recomputeOwn(ctx context.Context, db database, p Principal, object string, ids []string) (ok bool, err error) {
	switch object {
	case "Campaign":
		return true, recountCampaignsNow(ctx, db, p, ids...)
	case "Opportunity":
		for _, id := range ids {
			// The lock lockOpportunity takes, keeping a missing row apart.
			var locked string
			err := db.QueryRow(ctx, "SELECT id FROM public.opportunities WHERE tenant_id=$1 AND id=$2 FOR NO KEY UPDATE", p.Tenant, id).Scan(&locked)
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			if err != nil {
				return true, dbError(err)
			}
			if err := rollUpOpportunity(ctx, db, p, id); err != nil {
				return true, err
			}
		}
		return true, nil
	case "Quote":
		for _, id := range ids {
			var opportunity string
			err := db.QueryRow(ctx, "SELECT opportunity_id FROM public.quotes WHERE tenant_id=$1 AND id=$2", p.Tenant, id).Scan(&opportunity)
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			if err != nil {
				return true, dbError(err)
			}
			if _, err := lockQuote(ctx, db, p, id); err != nil {
				return true, err
			}
			if err := recomputeQuote(ctx, db, p, id); err != nil {
				return true, err
			}
		}
		return true, nil
	}
	return false, nil
}
