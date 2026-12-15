package records

import (
	"context"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
)

// binPurgeBatch bounds the expired bin roots each delete purges, so a tenant
// that never runs the purge command still converges (design, "Leaving the bin").
const binPurgeBatch = 100

// deleteRecord deletes one record into the recycle bin. Every delete path
// (REST, Composite, Collections, the web app and the hooks' own deletes)
// comes through here.
func deleteRecord(ctx context.Context, db database, p Principal, object, id string) error {
	// Only a refusal raised before anything is written may mean that the
	// record is in the bin (D30-13); a later NOT_FOUND keeps its meaning.
	var checked bool
	err := deleteLive(ctx, db, p, object, id, &checked)
	if checked {
		return err
	}
	return deletedTarget(ctx, db, p, object, id, err)
}

// deleteLive sets checked once the record and its cascade set are locked and
// writes begin.
func deleteLive(ctx context.Context, db database, p Principal, object, id string, checked *bool) error {
	o, err := writeAccess(p, object, "delete", nil)
	if err != nil {
		return err
	}
	if metadata.IsSetupObject(o.Name) {
		_, err = setupWrite(ctx, db, p, "delete", o.Name, id, nil)
		return err
	}
	if o.Name == "OpportunityContactRole" {
		nid, e := normalizeID(p, o.Name, id)
		if e != nil {
			return dbError(pgx.ErrNoRows)
		}
		if e = contactRoleBefore(ctx, db, p, "delete", nid, nil); e != nil {
			return e
		}
	}
	nid, err := checkDelete(ctx, db, p, o, id)
	if err != nil {
		return err
	}
	// checkDelete only reads. The roll-up lock step takes the first locks (the
	// masters, then the root), then the delete hook, then the cascade set
	// below, so the lock order holds (Plan 39, Plan 63). Lookups the hook
	// clears itself are kept for undelete like SetNull ones.
	rd, err := beginRollupDelete(ctx, db, p, o, nid)
	if err != nil {
		return err
	}
	cleared := &hookLinks{}
	after, err := hookDelete(context.WithValue(ctx, hookLinksKey{}, cleared), db, p, o, id)
	if err != nil {
		return err
	}
	if nid, err = normalizeID(p, o.Name, id); err != nil {
		return dbError(pgx.ErrNoRows)
	}
	set, err := cascadeSet(ctx, db, p, o.Name, nid)
	if err != nil {
		return err
	}
	*checked = true
	fx, err := prepareCascade(ctx, db, p, o.Name, nid, set, rd)
	if err != nil {
		return err
	}
	links, err := restoreLinks(ctx, db, p, set)
	if err != nil {
		return err
	}
	links = append(links, cleared.links...)
	if err = moveToBin(ctx, db, p, nid, set, links); err != nil {
		return err
	}
	if err = removeRecord(ctx, db, p, o.Name, nid); err != nil {
		return err
	}
	if err = removeLooseChildren(ctx, db, p, set); err != nil {
		return err
	}
	if err = clearRelationLinks(ctx, db, p, links); err != nil {
		return err
	}
	if err = touchLinks(ctx, db, p, links); err != nil {
		return err
	}
	ids := set.ids()
	if err = removeSearch(ctx, db, p, ids); err != nil {
		return err
	}
	if err = dropShares(ctx, db, p, ids); err != nil {
		return err
	}
	if after != nil {
		if err = after(); err != nil {
			return err
		}
	}
	if err = fx.run(ctx, db, p); err != nil {
		return err
	}
	return purgeBin(ctx, db, p, binPurgeBatch)
}

func removeRecord(ctx context.Context, db database, p Principal, object, id string) error {
	id, err := normalizeID(p, object, id)
	if err != nil {
		return dbError(pgx.ErrNoRows)
	}
	tag, err := db.Exec(ctx, "DELETE FROM "+table(p, object)+" WHERE tenant_id=$1 AND id=$2", p.Tenant, id)
	if err != nil {
		return dbErrorFor(err, "delete")
	}
	if tag.RowsAffected() == 0 {
		return dbError(pgx.ErrNoRows)
	}
	return nil
}

// hookLinks collects the lookups that the deleted record's own delete hook
// clears outside the bin set (Lead: LeadId on memberships that keep their
// contact). They join the root's restore_links.
type hookLinks struct{ links []Link }

type hookLinksKey struct{}

// clearedByHook records links cleared by a delete hook, when the hook runs
// for the record being deleted.
func clearedByHook(ctx context.Context, links ...Link) {
	if c, ok := ctx.Value(hookLinksKey{}).(*hookLinks); ok {
		c.links = append(c.links, links...)
	}
}
