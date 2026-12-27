package records

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// binPurgeBatch bounds the expired bin roots each delete purges, so a tenant
// that never runs the purge command still converges (design, "Leaving the bin").
const binPurgeBatch = 100

// deleteRecord deletes one record into the recycle bin. Every delete path
// (REST, Composite, Collections, the web app and the hooks' own deletes)
// comes through here.
func deleteRecord(ctx context.Context, db database, p Principal, object, id string) error {
	return deleteRecordWithMask(ctx, db, p, maskFull, object, id)
}

func deleteRecordWithMask(ctx context.Context, db database, p Principal, mask stageMask, object, id string) error {
	// Only a refusal raised before anything is written may mean that the
	// record is in the bin (D30-13); a later NOT_FOUND keeps its meaning.
	s := deleteState{saveState: newSaveState(db, p, "delete", object, id, nil, mask)}
	err := runStageSequence(ctx, s.saveState, DeleteStages, s.runStage)
	if s.checked {
		return err
	}
	return deletedTarget(ctx, db, p, object, id, err)
}

func removeRecord(ctx context.Context, db database, p Principal, object, id string) error {
	id, err := normalizeID(p, object, id)
	if err != nil {
		return dbError(pgx.ErrNoRows)
	}
	markWrittenOn(ctx, db) // before the statement: a failed one is not undone yet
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
