package records

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
)

// A Contact delete and an Opportunity delete can lock the same rows: contact
// roles, activities, quotes, converted leads, custom junctions, and lookups
// between the two parents. Each delete visits them in its own order, and each
// one's touchLinks can recheck an FK to the other's root. So the Contact
// delete first takes FOR KEY SHARE on every Opportunity its locks can reach,
// before the Contact itself, in the Opportunity-then-Contact order of the
// Opportunity and Account deletes. KEY SHARE conflicts only with the
// Opportunity delete's FOR UPDATE: the two deletes serialize on the
// Opportunity before either one locks a shared row.

// opportunityReachDepth bounds the Cascade chain from a row up to its
// Opportunity (Task → Quote → Opportunity is two steps).
const opportunityReachDepth = 4

// lockContactOpportunities takes FOR KEY SHARE, in ID order, on every live
// Opportunity whose delete could lock a row that deleting contactID locks.
// The Contact delete calls it before and again after its Contact lock; the
// second call adds only links created while that lock was awaited.
func lockContactOpportunities(ctx context.Context, db database, p Principal, contactID string) error {
	reach := contactOpportunitySources(p)
	if len(reach) == 0 {
		return nil
	}
	opp, err := p.Catalog.Object("Opportunity")
	if err != nil {
		return err
	}
	_, err = db.Exec(ctx, "SELECT id FROM "+opp.TableSQL()+" WHERE tenant_id=$1 AND id IN ("+strings.Join(reach, " UNION ")+") ORDER BY id FOR KEY SHARE", p.Tenant, contactID)
	return dbError(err)
}

// contactOpportunitySources lists queries, with $1 the tenant and $2 the
// Contact, for the Opportunity IDs that the Contact delete can reach. They
// start from the Contact row and from every row the delete locks through a
// Cascade or SetNull lookup to Contact: its first cascade level and its
// restore links. From each such row X they follow
//   - X's own Cascade chain up to an Opportunity (X is an Opportunity, or a
//     Quote's Event, or a custom detail of Opportunity), and
//   - every other lookup of X, then that row's Cascade chain (a Task's WhatId
//     to an Opportunity or a Quote, a converted Lead's Opportunity, a custom
//     junction's second master, the Contact's own lookup to an Opportunity).
func contactOpportunitySources(p Principal) []string {
	contact, err := p.Catalog.Object("Contact")
	if err != nil {
		return nil
	}
	out := reachFrom(p, contact, Field{}, " FROM "+contact.TableSQL()+" WHERE tenant_id=$1 AND id=$2")
	for _, x := range p.Catalog.Objects {
		if !metadata.Recyclable(x) {
			continue
		}
		for _, fc := range x.Fields {
			if !fc.Options.Kind.Reference() || (fc.Options.DeleteBehavior != "Cascade" && fc.Options.DeleteBehavior != "SetNull") || !references(p, fc, "Contact") {
				continue
			}
			where := " FROM " + x.TableSQL() + " WHERE tenant_id=$1 AND " + pgx.Identifier{fc.Column}.Sanitize() + "=$2 AND id<>$2"
			out = append(out, reachFrom(p, x, fc, where)...)
		}
	}
	return out
}

// reachFrom follows the rows of x selected by from (a FROM/WHERE clause) to
// Opportunities: through x's Cascade chain, and through each other lookup
// except via.
func reachFrom(p Principal, x Object, via Field, from string) []string {
	out := opportunityReach(p, x, "SELECT id"+from, 0)
	for _, fy := range x.Fields {
		if fy.Name == via.Name || !fy.Options.Kind.Reference() || fy.Options.DeleteBehavior == "Cascade" {
			continue // Cascade lookups are followed by opportunityReach(x).
		}
		ids := "SELECT " + pgx.Identifier{fy.Column}.Sanitize() + from
		for _, y := range referencedObjects(p, fy) {
			if o, err := p.Catalog.Object(y); err == nil {
				out = append(out, opportunityReach(p, o, ids, 0)...)
			}
		}
	}
	return out
}

// opportunityReach returns queries for the Opportunities whose delete
// cascades to the rows of o selected by ids.
func opportunityReach(p Principal, o Object, ids string, depth int) []string {
	if o.Name == "Opportunity" {
		return []string{ids}
	}
	if depth >= opportunityReachDepth || !metadata.Recyclable(o) {
		return nil
	}
	var out []string
	for _, f := range o.Fields {
		if !f.Options.Kind.Reference() || f.Options.DeleteBehavior != "Cascade" {
			continue
		}
		up := "SELECT " + pgx.Identifier{f.Column}.Sanitize() + " FROM " + o.TableSQL() + " WHERE tenant_id=$1 AND id IN (" + ids + ")"
		for _, name := range referencedObjects(p, f) {
			if parent, err := p.Catalog.Object(name); err == nil {
				out = append(out, opportunityReach(p, parent, up, depth+1)...)
			}
		}
	}
	return out
}

// references reports whether f can point at object.
func references(p Principal, f Field, object string) bool {
	for _, name := range referencedObjects(p, f) {
		if name == object {
			return true
		}
	}
	return false
}
