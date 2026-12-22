package schedule

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/flow"
	"salescompel/internal/flow/run"
	"salescompel/internal/metadata"
	"salescompel/internal/records"
)

// runProcess runs scheduled actions of a process under the version that queued
// them, active or not. What can't start fails with a reason, like a fault: the
// admin was told that these actions are waiting.
func (w *Worker) runProcess(ctx context.Context, tenant, token string, k pathKey, items []item) error {
	o := run.Origin{DefinitionID: k.definition, VersionID: k.version, Source: "scheduled-path"}
	var path *flow.ScheduledPath
	var user string
	err := w.scoped(ctx, tenant, func(tx pgx.Tx) error {
		var exists bool
		var content []byte
		err := tx.QueryRow(ctx, `SELECT d.api_name,v.id IS NOT NULL,coalesce(v.version_number,0),v.content,coalesce(u.id,deployer.id,'')
 FROM sc_catalog.flow_definitions d LEFT JOIN sc_catalog.flow_versions v ON (v.tenant_id,v.definition_id,v.id)=(d.tenant_id,d.id,$3)
 LEFT JOIN sc_setup.users u ON u.tenant_id=d.tenant_id AND u.id=$4 AND u.is_active
 LEFT JOIN sc_setup.users deployer ON deployer.tenant_id=d.tenant_id AND deployer.id=v.deployed_by AND deployer.is_active
 WHERE d.tenant_id=$1 AND d.id=$2`, tenant, k.definition, k.version, k.user).Scan(&o.FlowName, &exists, &o.Version, &content, &user)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		fail := func(message string) error {
			return w.failGroup(ctx, tx, tenant, token, &o, k.user, items, message)
		}
		if !exists {
			return fail("The process version that scheduled this action no longer exists")
		}
		c, err := metadata.Load(ctx, tx, tenant)
		if err != nil {
			return err
		}
		g, r := flow.Compile(&c, content)
		if !r.Supported {
			return fail(fmt.Sprintf("The process can't run: %v", r.Reasons))
		}
		event, ok := g.WaitEvent(k.path)
		if !ok {
			return fail("The process version has no scheduled action " + k.path)
		}
		if user == "" {
			return fail("Neither the queued user nor the process version's deployer is available")
		}
		path = &event
		return nil
	})
	if err != nil || path == nil {
		return err
	}
	return w.runPath(ctx, tenant, token, user, k, path, o, items)
}

// ownedProcessItems reads the records, then locks the chunk's items, and
// returns the items that are still to run.
//
// The order matters. A save holds its record and passes over a locked item, so
// it can't cancel or move that item. A record read after the lock could hold
// such a save's values, and the actions would run on a record that has left the
// criteria. With the record read first, either the save changed the item before
// the lock, which shows here, or the snapshot precedes the save. A write to
// a concurrently edited source restarts the batch.
//
// An edit that cancelled, parked or moved an item since the claim can end
// its lease. Cancellation of a locked item is recorded for a later attempt.
func ownedProcessItems(ctx context.Context, a *records.Automation, tenant, token, object string, chunk []item) (live []item, recs []map[string]any, err error) {
	stored := make([]map[string]any, len(chunk))
	for i, it := range chunk {
		if stored[i], err = storedRecord(ctx, a, object, it.record); err != nil {
			return nil, nil, err
		}
	}
	owned, err := lockProcessItems(ctx, a.FlowTx(), tenant, token, chunk)
	if err != nil {
		return nil, nil, err
	}
	for i, it := range chunk {
		if !slices.Contains(owned, it.id) {
			continue
		}
		if stored[i] == nil {
			if err := deleteItem(ctx, a.FlowTx(), tenant, it.id); err != nil {
				return nil, nil, err
			}
			continue
		}
		live, recs = append(live, it), append(recs, stored[i])
	}
	return live, recs, nil
}

// lockProcessItems locks the chunk's items and the older items for the same
// events and records, and deletes those that a newer one replaced. An older one
// must go before the newer runs: later, nothing would show that it was replaced.
//
// One may be running in another worker. This waits for that run, so that a
// retry it leaves is deleted too. All workers lock in the order of the ids and
// before they touch any record, so two can't wait for each other.
func lockProcessItems(ctx context.Context, tx pgx.Tx, tenant, token string, chunk []item) (owned []string, err error) {
	ids := make([]string, 0, len(chunk))
	for _, it := range chunk {
		ids = append(ids, it.id)
	}
	rows, err := tx.Query(ctx, `WITH found AS (
 SELECT DISTINCT i.id,EXISTS(SELECT FROM sc_flow.process_cancellations c WHERE c.tenant_id=$1 AND c.item_id=i.id)
 OR EXISTS(SELECT FROM sc_flow.scheduled_items n WHERE n.tenant_id=$1 AND n.state IN ('pending','running') AND n.created_at>i.created_at
 AND (n.kind,n.definition_id,n.path_name,n.record_id)=(i.kind,i.definition_id,i.path_name,i.record_id)) AS replaced
 FROM sc_flow.scheduled_items mine JOIN sc_flow.scheduled_items i ON i.tenant_id=mine.tenant_id
 AND (i.kind,i.definition_id,i.path_name,i.record_id)=(mine.kind,mine.definition_id,mine.path_name,mine.record_id)
 WHERE mine.tenant_id=$1 AND mine.lease_owner=$2 AND mine.id=ANY($3) AND i.state IN ('pending','running') AND (i.id=mine.id OR i.created_at<mine.created_at))
 SELECT i.id,found.replaced,coalesce(i.lease_owner=$2,false) FROM sc_flow.scheduled_items i JOIN found ON found.id=i.id
 WHERE i.tenant_id=$1 AND i.state IN ('pending','running') ORDER BY i.id FOR UPDATE OF i`, tenant, token, ids)
	if err != nil {
		return nil, err
	}
	var replaced []string
	var id string
	var old, leased bool
	if _, err = pgx.ForEachRow(rows, []any{&id, &old, &leased}, func() error {
		if old {
			replaced = append(replaced, id)
		} else if leased {
			owned = append(owned, id)
		}
		return nil
	}); err != nil || len(replaced) == 0 {
		return owned, err
	}
	_, err = tx.Exec(ctx, "DELETE FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND id=ANY($2)", tenant, replaced)
	return owned, err
}
