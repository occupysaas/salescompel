package records

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
	"salescompel/internal/soql"
)

// Undelete and emptyRecycleBin (Plan 30, D30-29, D30-32). Both answer one
// result per id, in input order, and run each id under its own savepoint,
// so a refused id leaves nothing behind and the others still go through.

// BinResult is the outcome for one id. ID is the 18-character id when the
// input names a record object, else the input as given. Err is the refusal
// (status, code, message, fields) the SOAP layer serializes.
type BinResult struct {
	ID      string
	Success bool
	Err     *APIError
}

func undeleteFailed(message string) error {
	return &APIError{Status: 400, Code: "UNDELETE_FAILED", Message: message}
}

var (
	errNotDeleted    = undeleteFailed("entity is not deleted")
	errChildAlone    = undeleteFailed("Cannot undelete a record that was deleted with its parent. Undelete the parent first.")
	errParentDeleted = undeleteFailed("Cannot undelete because a parent record is deleted.")
	errNotInBin      = &APIError{Status: 400, Code: "INVALID_ID_FIELD", Message: "not in recycle bin"}
)

// binRow is a bin row found by id and locked FOR UPDATE, with the caller's
// access to it as if it were live.
type binRow struct {
	o              Object
	id, root       string
	links          []Link
	found          bool
	visible, owner bool // read access; owner-level access and Delete permission
}

// Undelete restores bin roots with the rows deleted with them. A row the
// caller can't see answers as an unknown id; one they see without
// owner-level access (or without Delete on the object) is
// INSUFFICIENT_ACCESS_OR_READONLY.
func (t *Tx) Undelete(ctx context.Context, ids []string) ([]BinResult, error) {
	// Load mode defers the restore's derived work as a write does.
	return t.eachBinID(t.loadContext(ctx), ids, func(ctx context.Context, db pgx.Tx, input string) (binRow, error) {
		var object string
		if len(input) >= 3 && t.principal.Catalog != nil {
			o, _ := t.principal.Catalog.ObjectByPrefix(input[:3])
			object = o.Name
		}
		s := undeleteState{saveState: newSaveState(db, t.principal, "undelete", object, input, nil, maskFull)}
		err := runStageSequence(ctx, s.saveState, UndeleteStages, s.runStage)
		return s.row, err
	})
}

// EmptyRecycleBin removes bin roots and the rows deleted with them, for good.
// A cascaded row alone is not in the bin as far as the caller is concerned:
// only roots are listed and emptied.
func (t *Tx) EmptyRecycleBin(ctx context.Context, ids []string) ([]BinResult, error) {
	return t.eachBinID(ctx, ids, func(ctx context.Context, db pgx.Tx, input string) (binRow, error) {
		r, err := lockBinRow(ctx, db, t.principal, input)
		if err != nil {
			return r, err
		}
		switch {
		case !r.found || !r.visible || r.root != r.id:
			return r, errNotInBin
		case !r.owner:
			return r, errInsufficientAccess
		}
		set, err := binRows(ctx, db, t.principal, []string{r.id})
		if err != nil {
			return r, err
		}
		return r, dropBinRows(ctx, db, t.principal, []string{r.id}, set, true)
	})
}

// eachBinID runs fn for each id under a savepoint. An
// APIError below 500 fails that id only; anything else fails the call.
func (t *Tx) eachBinID(ctx context.Context, ids []string, fn func(context.Context, pgx.Tx, string) (binRow, error)) ([]BinResult, error) {
	ctx = transactionContext(ctx, t.db)
	out := make([]BinResult, len(ids))
	for i, input := range ids {
		if len(ids) > 1 {
			MarkRow(ctx, i)
		}
		out[i].ID = input
		sp, err := t.db.Begin(ctx)
		if err != nil {
			return nil, dbError(err)
		}
		r, err := fn(ctx, sp, input)
		if r.id != "" {
			out[i].ID = r.id
		}
		if err == nil {
			if err = sp.Commit(ctx); err != nil {
				return nil, dbError(err)
			}
			out[i].Success = true
			continue
		}
		if e := sp.Rollback(ctx); e != nil {
			return nil, dbError(e)
		}
		var api *APIError
		if !errors.As(err, &api) || api.Status >= 500 {
			return nil, err
		}
		failure := *api
		out[i].Err = &failure
	}
	return out, nil
}

// lockBinRow finds input in its object's bin, within the retention (D30-03),
// locks it, and evaluates the caller's access on the bin row. A malformed or
// unknown id gives found false.
func lockBinRow(ctx context.Context, db database, p Principal, input string) (binRow, error) {
	var r binRow
	if len(input) < 3 || p.Catalog == nil {
		return r, nil
	}
	o, ok := p.Catalog.ObjectByPrefix(input[:3])
	if !ok {
		return r, nil
	}
	nid, err := normalizeID(p, o.Name, input)
	if err != nil {
		return r, nil
	}
	r.o, r.id = o, nid
	if !metadata.Recyclable(o) || metadata.IsSetupObject(o.Name) || !Readable(p, o.Name) {
		return r, nil
	}
	args := []any{p.Tenant, nid}
	read, level := binAccessSQL(p, o, func(v any) int { args = append(args, v); return len(args) })
	var raw *string
	err = db.QueryRow(ctx, "SELECT "+read+","+level+",r.delete_root,r.restore_links::text FROM "+metadata.BinTableSQL(o)+
		" r WHERE r.tenant_id=$1 AND r.id=$2 AND r.deleted_date>=now()-interval '"+binRetention+"' FOR UPDATE OF r", args...).
		Scan(&r.visible, &r.owner, &r.root, &raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return r, nil
	}
	if err != nil {
		return r, dbError(err)
	}
	r.found = true
	r.owner = r.owner && r.visible && p.Perms.Object(o.Name).Delete
	r.links, err = parseLinks(raw)
	return r, err
}

// binAccessSQL is the read and the restore predicate on bin row r of o: the
// live sharing rules evaluated on the bin row's values. Restoring needs what
// deleting needs: owner-level access for owned records (the owner, above the
// owner, Modify All), Edit through the parent for the others (checkDelete).
func binAccessSQL(p Principal, o Object, add func(any) int) (read, restore string) {
	clause := func(l soql.Level) string {
		if c := soql.SharingClause(&p, "r", o, l, add); c != "" {
			return "COALESCE(" + c + ",FALSE)"
		}
		return "TRUE"
	}
	level := soql.LevelEdit
	if hasOwner(o) {
		level = soql.LevelDelete
	}
	return clause(soql.LevelRead), clause(level)
}

func parseLinks(raw *string) ([]Link, error) {
	if raw == nil {
		return nil, nil
	}
	var links []Link
	if err := json.Unmarshal([]byte(*raw), &links); err != nil {
		return nil, problem(500, "SERVER_UNAVAILABLE", "Storage operation failed")
	}
	return links, nil
}
