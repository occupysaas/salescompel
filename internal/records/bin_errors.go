package records

import (
	"context"
	"errors"
	"sort"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
	"salescompel/internal/soql"
)

// D30-13: a record in the bin answers ENTITY_IS_DELETED to PATCH and DELETE
// (404) and to a lookup that names it (400). GET by id stays NOT_FOUND. The
// checks run only once a write has failed for a missing record, so a write
// to a live record never reads the bin.

func entityIsDeleted(status int) error {
	return &APIError{Status: status, Code: "ENTITY_IS_DELETED", Message: "entity is deleted", Fields: []string{}}
}

// inBin reports whether id is a bin row of o, deleted within the retention,
// that the caller could read if it were live. Sharing is evaluated on the
// bin row; a caller without access sees an unknown id, as for live rows.
func inBin(ctx context.Context, db database, p Principal, o Object, id string) (bool, error) {
	if !metadata.Recyclable(o) || metadata.IsSetupObject(o.Name) || !Readable(p, o.Name) {
		return false, nil
	}
	nid, err := normalizeID(p, o.Name, id)
	if err != nil {
		return false, nil
	}
	args := []any{p.Tenant, nid}
	add := func(v any) int { args = append(args, v); return len(args) }
	read := "TRUE"
	if c := soql.SharingClause(&p, "r", o, soql.LevelRead, add); c != "" {
		read = "COALESCE(" + c + ",FALSE)"
	}
	var visible bool
	err = db.QueryRow(ctx, "SELECT "+read+" FROM "+metadata.BinTableSQL(o)+" r WHERE r.tenant_id=$1 AND r.id=$2 AND r.deleted_date>=now()-interval '"+binRetention+"'", args...).Scan(&visible)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return visible, err
}

func isAPIError(err error, status int, code string) bool {
	var api *APIError
	return errors.As(err, &api) && api.Status == status && api.Code == code
}

// deletedTarget turns the NOT_FOUND of a PATCH or DELETE of a record in the
// bin into ENTITY_IS_DELETED.
func deletedTarget(ctx context.Context, db database, p Principal, object, id string, err error) error {
	if !isAPIError(err, 404, "NOT_FOUND") {
		return err
	}
	o, e := p.Catalog.Object(object)
	if e != nil {
		return err
	}
	if found, e := inBin(ctx, db, p, o, id); e == nil && found {
		return entityIsDeleted(404)
	}
	return err
}

// deletedLookup turns a refused lookup into ENTITY_IS_DELETED when data names
// a record in the bin. It runs after a failure that may come from a hook's
// own lookup check; a failure that aborted the transaction keeps its error.
func deletedLookup(ctx context.Context, db database, p Principal, object string, data map[string]any, err error) error {
	if !isAPIError(err, 400, "INVALID_CROSS_REFERENCE_KEY") {
		return err
	}
	if found, e := lookupInBin(ctx, db, p, object, data); e == nil && found {
		return entityIsDeleted(400)
	}
	return err
}

// lookupInBin reports whether a reference value in data names a record in the bin.
func lookupInBin(ctx context.Context, db database, p Principal, object string, data map[string]any) (bool, error) {
	keys := make([]string, 0, len(data))
	for k := range data {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		s, ok := data[k].(string)
		if !ok || s == "" {
			continue
		}
		f, err := field(p, object, k)
		if err != nil || f.Type != "reference" {
			continue
		}
		for _, ref := range f.ReferenceTo {
			target, err := p.Catalog.Object(ref)
			if err != nil {
				continue
			}
			found, err := inBin(ctx, db, p, target, s)
			if err != nil || found {
				return found, err
			}
		}
	}
	return false, nil
}
