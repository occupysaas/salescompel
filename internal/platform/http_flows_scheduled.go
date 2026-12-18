package platform

import (
	"context"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/flow"
)

// scheduledListLimit is how many items the list returns, newest due first.
const scheduledListLimit = 200

type scheduledItemView struct {
	ID       string    `json:"id"`
	Kind     string    `json:"kind"`
	Path     string    `json:"path"`
	RecordID string    `json:"recordId"`
	DueAt    time.Time `json:"dueAt"`
	State    string    `json:"state"`
	Attempts int       `json:"attempts"`
	Error    string    `json:"error"`
}

// flowDefinitionID is the id of a flow in tx, or a 404 for an unknown flow.
func flowDefinitionID(ctx context.Context, tx pgx.Tx, apiName string) (string, error) {
	d, _, found, e := flow.Get(ctx, tx, apiName)
	if e != nil {
		return "", e
	}
	if !found {
		return "", problem(404, "NOT_FOUND", "Flow not found")
	}
	return d.ID, nil
}

// serveFlowScheduled is candidate/flows/<api>/scheduled[/<id>]: the pending,
// running and failed work the scheduler holds for one flow. The caller has
// checked Modify All Data. rest starts at the API name.
func serveFlowScheduled(s *Store, p Principal, w http.ResponseWriter, r *http.Request, rest []string) {
	verb := "GET"
	if len(rest) == 3 {
		verb = "DELETE"
	}
	if !method(w, r, verb) {
		return
	}
	ctx := r.Context()
	if verb == "GET" {
		var items []scheduledItemView
		err := readOnlyFlowTx(ctx, s, p, func(tx pgx.Tx) (e error) {
			items, e = listScheduledItems(ctx, tx, p.Tenant, rest[0])
			return e
		})
		if err != nil {
			writeError(w, err)
			return
		}
		writeJSON(w, 200, map[string]any{"items": items})
		return
	}
	err := s.withinTx(ctx, p, pgx.TxOptions{}, func(sc *Store, p Principal) error {
		return deleteScheduledItem(ctx, sc.tx, p.Tenant, rest[0], rest[2])
	})
	if err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(204)
}

func listScheduledItems(ctx context.Context, tx pgx.Tx, tenant, apiName string) ([]scheduledItemView, error) {
	def, err := flowDefinitionID(ctx, tx, apiName)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT id,kind,path_name,coalesce(record_id,''),due_at,state,attempts,coalesce(last_error,'')
 FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND definition_id=$2 ORDER BY due_at DESC,id DESC LIMIT $3`, tenant, def, scheduledListLimit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []scheduledItemView{}
	for rows.Next() {
		var v scheduledItemView
		if err := rows.Scan(&v.ID, &v.Kind, &v.Path, &v.RecordID, &v.DueAt, &v.State, &v.Attempts, &v.Error); err != nil {
			return nil, err
		}
		v.DueAt = v.DueAt.UTC()
		items = append(items, v)
	}
	return items, rows.Err()
}

// deleteScheduledItem removes a pending or failed item of the flow. A running
// item belongs to the worker (409); an unknown id or another flow's is a 404.
func deleteScheduledItem(ctx context.Context, tx pgx.Tx, tenant, apiName, id string) error {
	def, err := flowDefinitionID(ctx, tx, apiName)
	if err != nil {
		return err
	}
	var state string
	err = tx.QueryRow(ctx, "SELECT state FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND definition_id=$2 AND id=$3 FOR UPDATE", tenant, def, id).Scan(&state)
	if err == pgx.ErrNoRows {
		return problem(404, "NOT_FOUND", "Scheduled item not found")
	}
	if err != nil {
		return err
	}
	if state == "running" {
		return problem(409, "CONFLICT", "A running item can't be deleted. Try again when it finishes.")
	}
	_, err = tx.Exec(ctx, "DELETE FROM sc_flow.scheduled_items WHERE tenant_id=$1 AND definition_id=$2 AND id=$3", tenant, def, id)
	return err
}
