package layout

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
)

// Querier reads layouts in the caller's tenant transaction. pgx.Tx and
// *pgxpool.Pool satisfy it; tenant scoping and permissions belong to the caller.
type Querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}
type Layout struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Object    string `json:"object"`
	Body      Body   `json:"body"`
	Generated bool   `json:"generated"`
}

// Resolve returns the assigned, named default, or generated layout. Stored
// bodies remain unfiltered, including fields later removed from the catalog.
func Resolve(ctx context.Context, q Querier, s metadata.Snapshot, tenant, profileID, object string) (Layout, error) {
	o, e := s.Object(object)
	if e != nil {
		return Layout{}, e
	}
	out := Layout{Object: o.Name}
	var raw []byte
	e = q.QueryRow(ctx, `SELECT l.id,l.name,l.body FROM sc_setup.layouts l
 LEFT JOIN sc_setup.layout_assignments a ON a.tenant_id=l.tenant_id AND a.object_id=l.object_id AND a.layout_id=l.id AND a.profile_id=$3
 WHERE l.tenant_id=$1 AND l.object_id=$2 AND (a.layout_id IS NOT NULL OR l.name=$4)
 ORDER BY (a.layout_id IS NOT NULL) DESC LIMIT 1`, tenant, o.ID, profileID, o.Label+" Layout").Scan(&out.ID, &out.Name, &raw)
	if errors.Is(e, pgx.ErrNoRows) {
		return Generated(s, o.Name), nil
	}
	if e != nil {
		return Layout{}, e
	}
	if e = json.Unmarshal(raw, &out.Body); e != nil {
		return Layout{}, e
	}
	return out, nil
}
