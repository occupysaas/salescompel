package records

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
)

// The recycle bin (Plan 30). A delete copies the record and every row its
// Cascade lookups remove into the sc_bin twins of their tables, then deletes
// the record; the database's own cascades and SET NULL actions change the
// live tables as before.

// binRetention is how long a deleted row stays restorable (D30-03).
const binRetention = "15 days"

// binSet lists the rows one delete moves to the bin: object name → ids, the
// root included.
type binSet map[string][]string

// objects returns the set's object names in a fixed order.
func (s binSet) objects() []string {
	out := make([]string, 0, len(s))
	for name, ids := range s {
		if len(ids) > 0 {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

// ids returns every id of the set.
func (s binSet) ids() []string {
	var out []string
	for _, name := range s.objects() {
		out = append(out, s[name]...)
	}
	return out
}

// of returns the ids of one object, never nil, for "<> ALL($n)" arguments.
func (s binSet) of(object string) []string {
	if ids := s[object]; ids != nil {
		return ids
	}
	return []string{}
}

// Link is a lookup that a delete cleared: the live row's object, id and
// field API name, and the deleted id it held. The bin root keeps them in
// restore_links; undelete sets the field back to Value while it is still
// null.
type Link struct {
	Object string `json:"object"`
	ID     string `json:"id"`
	Field  string `json:"field"`
	Value  string `json:"value"`
}

// idValue is a row id and one of its values.
type idValue struct{ ID, Value string }

// cascadeSet collects, from object/id, the rows that its Cascade lookups
// remove, recursively: one query per child object and field per level, never
// per row. Each row is locked FOR UPDATE before its children are read, so no
// new child can arrive (a child insert takes KEY SHARE on its parent). Rows
// reached by several paths, and self-references, are kept once.
func cascadeSet(ctx context.Context, db database, p Principal, object, id string) (binSet, error) {
	root, err := p.Catalog.Object(object)
	if err != nil {
		return nil, err
	}
	var locked string
	if err = db.QueryRow(ctx, "SELECT id FROM "+root.TableSQL()+" WHERE tenant_id=$1 AND id=$2 FOR UPDATE", p.Tenant, id).Scan(&locked); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			if changed := checkProcessSource(ctx, db, p, root.Name, id, false); changed != nil {
				return nil, changed
			}
		}
		return nil, dbError(err)
	}
	set, err := cascadeFrom(ctx, db, p, binSet{root.Name: {id}}, true)
	if err != nil {
		return nil, err
	}
	sources, _ := ctx.Value(processSourceKey{}).(processSources)
	for _, id := range set[sources.object] {
		if err := checkProcessSource(ctx, db, p, sources.object, id, false); err != nil {
			return nil, err
		}
	}
	return set, nil
}

// cascadeFrom extends the rows of start with their cascade children. With
// lock, the caller has locked start's rows and each child row is locked FOR
// UPDATE before its own children are read; without, it is an unlocked read
// (the roll-up preview of beginRollupDelete).
func cascadeFrom(ctx context.Context, db database, p Principal, start binSet, lock bool) (binSet, error) {
	return walkCascade(ctx, db, p, start, lock, nil)
}

func walkCascade(ctx context.Context, db database, p Principal, start binSet, lock bool, order *[]string) (binSet, error) {
	set, seen := binSet{}, map[string]bool{}
	for name, ids := range start {
		for _, id := range ids {
			seen[id] = true
		}
		set[name] = append(set[name], ids...)
	}
	frontier := start
	for len(frontier) > 0 {
		if order != nil {
			level := frontier.ids()
			sort.Strings(level)
			*order = append(*order, level...)
		}
		next := binSet{}
		for _, child := range p.Catalog.Objects {
			if !metadata.Recyclable(child) {
				continue
			}
			for _, f := range child.Fields {
				if !f.Options.Kind.Reference() || f.Options.DeleteBehavior != "Cascade" {
					continue
				}
				for _, parent := range referencedObjects(p, f) {
					ids := frontier[parent]
					if len(ids) == 0 {
						continue
					}
					// Append-only rows (OpportunityHistory) are never
					// updated, and the runtime role may not lock them.
					suffix := ""
					if lock && !policy.SystemWrittenObject(child.Name) {
						suffix = " FOR UPDATE"
					}
					rows, err := db.Query(ctx, "SELECT id FROM "+child.TableSQL()+" WHERE tenant_id=$1 AND "+pgx.Identifier{f.Column}.Sanitize()+"=ANY($2) ORDER BY id"+suffix, p.Tenant, ids)
					if err != nil {
						return nil, dbError(err)
					}
					found, err := pgx.CollectRows(rows, pgx.RowTo[string])
					if err != nil {
						return nil, dbError(err)
					}
					for _, id := range found {
						if !seen[id] {
							seen[id] = true
							next[child.Name] = append(next[child.Name], id)
							set[child.Name] = append(set[child.Name], id)
						}
					}
				}
			}
		}
		frontier = next
	}
	return set, nil
}

// referencedObjects returns the catalog names a reference field points at.
func referencedObjects(p Principal, f Field) []string {
	var out []string
	for _, ref := range f.ReferenceTo {
		if o, err := p.Catalog.Object(ref); err == nil {
			out = append(out, o.Name)
		}
	}
	return out
}

// restoreLinks finds the live rows outside the set whose SetNull lookups point
// into it, and locks them as the delete's SET NULL will.
func restoreLinks(ctx context.Context, db database, p Principal, set binSet) ([]Link, error) {
	links := []Link{}
	for _, child := range p.Catalog.Objects {
		if !metadata.Recyclable(child) {
			continue
		}
		for _, f := range child.Fields {
			if !f.Options.Kind.Reference() || f.Options.DeleteBehavior != "SetNull" {
				continue
			}
			for _, parent := range referencedObjects(p, f) {
				if len(set[parent]) == 0 {
					continue
				}
				col := pgx.Identifier{f.Column}.Sanitize()
				rows, err := db.Query(ctx, "SELECT id,"+col+"::text FROM "+child.TableSQL()+" WHERE tenant_id=$1 AND "+col+"=ANY($2) AND id<>ALL($3) ORDER BY id FOR NO KEY UPDATE",
					p.Tenant, set[parent], set.of(child.Name))
				if err != nil {
					return nil, dbError(err)
				}
				found, err := pgx.CollectRows(rows, pgx.RowToStructByPos[idValue])
				if err != nil {
					return nil, dbError(err)
				}
				for _, r := range found {
					links = append(links, Link{Object: child.Name, ID: r.ID, Field: f.Name, Value: r.Value})
				}
			}
		}
	}
	return links, nil
}

// touchLinks moves the rows whose lookups the delete cleared to the delete
// time (D30-10); their last-modified user stays.
func touchLinks(ctx context.Context, db database, p Principal, links []Link) error {
	if err := noteLinks(ctx, db, p, links); err != nil {
		return err
	}
	byObject := binSet{}
	for _, l := range links {
		byObject[l.Object] = append(byObject[l.Object], l.ID)
	}
	for _, name := range byObject.objects() {
		o, err := p.Catalog.Object(name)
		if err != nil {
			return err
		}
		if _, err = db.Exec(ctx, "UPDATE "+o.TableSQL()+" SET last_modified_date=now(),system_modstamp=now() WHERE tenant_id=$1 AND id=ANY($2)", p.Tenant, byObject[name]); err != nil {
			return dbError(err)
		}
	}
	return nil
}

// moveToBin copies the set's live rows into their bin tables with
// is_deleted true, the delete time as last-modified date and modstamp
// (D30-09), the deleting user, and root as delete_root. Only the root's row
// keeps links. The bin tables have no foreign keys, so the order of objects
// does not matter.
func moveToBin(ctx context.Context, db database, p Principal, root string, set binSet, links []Link) error {
	user, err := auditUser(ctx, db, p)
	if err != nil {
		return err
	}
	if user == "" {
		user = p.User
	}
	if links == nil {
		links = []Link{}
	}
	if err = noteRows(ctx, db, p, set, false); err != nil {
		return err
	}
	raw, err := json.Marshal(links)
	if err != nil {
		return err
	}
	for _, name := range set.objects() {
		o, err := p.Catalog.Object(name)
		if err != nil {
			return err
		}
		cols, err := liveColumns(ctx, db, o)
		if err != nil {
			return err
		}
		values := make([]string, len(cols))
		for i, c := range cols {
			switch c {
			case "is_deleted":
				values[i] = "true"
			case "last_modified_date", "system_modstamp":
				values[i] = "now()"
			default:
				values[i] = "r." + pgx.Identifier{c}.Sanitize()
			}
			cols[i] = pgx.Identifier{c}.Sanitize()
		}
		_, err = db.Exec(ctx, "INSERT INTO "+metadata.BinTableSQL(o)+" ("+strings.Join(cols, ",")+",deleted_date,deleted_by_id,delete_root,restore_links) SELECT "+
			strings.Join(values, ",")+",now(),$3,$4::varchar,CASE WHEN r.id=$4::varchar THEN $5::jsonb END FROM "+o.TableSQL()+" r WHERE r.tenant_id=$1 AND r.id=ANY($2)",
			p.Tenant, set[name], user, root, string(raw))
		if err != nil {
			return dbError(err)
		}
	}
	return nil
}

// liveColumns lists the physical columns of o's live table, as
// metadata.LiveColumns does, through the request's connection. A generated
// live column is a plain column in the bin.
func liveColumns(ctx context.Context, db database, o Object) ([]string, error) {
	rows, err := db.Query(ctx, "SELECT attname::text FROM pg_attribute WHERE attrelid=$1::regclass AND attnum>0 AND NOT attisdropped ORDER BY attnum", o.TableSQL())
	if err != nil {
		return nil, dbError(err)
	}
	cols, err := pgx.CollectRows(rows, pgx.RowTo[string])
	return cols, dbError(err)
}

// binAlong moves rows that a delete hook removes besides the deleted record
// (and their cascade sets) into the bin under root, then deletes them. No
// SetNull lookup may point at them: restore_links live on the root only.
func binAlong(ctx context.Context, db database, p Principal, root, object string, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	o, err := p.Catalog.Object(object)
	if err != nil {
		return err
	}
	if _, err = db.Exec(ctx, "SELECT id FROM "+o.TableSQL()+" WHERE tenant_id=$1 AND id=ANY($2) ORDER BY id FOR UPDATE", p.Tenant, ids); err != nil {
		return dbError(err)
	}
	set, err := cascadeFrom(ctx, db, p, binSet{o.Name: ids}, true)
	if err != nil {
		return err
	}
	links, err := restoreLinks(ctx, db, p, set)
	if err != nil {
		return err
	}
	if len(links) > 0 {
		return problem(500, "SERVER_UNAVAILABLE", "Storage operation failed")
	}
	if err = moveToBin(ctx, db, p, root, set, nil); err != nil {
		return err
	}
	if _, err = db.Exec(ctx, "DELETE FROM "+o.TableSQL()+" WHERE tenant_id=$1 AND id=ANY($2)", p.Tenant, ids); err != nil {
		return dbErrorFor(err, "delete")
	}
	all := set.ids()
	if err = removeSearch(ctx, db, p, all); err != nil {
		return err
	}
	return dropShares(ctx, db, p, all)
}

// purgeBin removes at most limit bin roots of the tenant deleted more than
// the retention ago, oldest first, with every row deleted with them.
//
// It never waits. Purging holds the purged rows' locks until commit, so a
// second purger would block on them and could deadlock with the first. Only
// the transaction that wins a tenant-keyed advisory lock purges; the others
// skip, and so does every later delete of a transaction that already tried
// (a transaction-local setting remembers it).
func purgeBin(ctx context.Context, db database, p Principal, limit int) error {
	var purge bool
	err := db.QueryRow(ctx, `SELECT CASE WHEN coalesce(current_setting('salescompel.bin_purge',true),'')=$1 THEN false
 ELSE set_config('salescompel.bin_purge',$1,true) IS NOT NULL AND pg_try_advisory_xact_lock(hashtextextended('sc_bin.purge:'||$1,0)) END`, p.Tenant).Scan(&purge)
	if err != nil || !purge {
		return dbError(err)
	}
	_, _, err = purgeExpired(ctx, db, p, limit)
	return err
}

// PurgeBinBatch is the purge command's step: it purges at most limit expired
// bin roots of p's tenant in tx, under the same tenant advisory lock as a
// delete's own purge. It never waits: locked is true, and nothing is purged,
// when another transaction holds the lock. roots and rows count what it
// removed, rows including the rows deleted with each root.
func PurgeBinBatch(ctx context.Context, tx pgx.Tx, p Principal, limit int) (roots int, rows int64, locked bool, err error) {
	var got bool
	if err = tx.QueryRow(ctx, "SELECT pg_try_advisory_xact_lock(hashtextextended('sc_bin.purge:'||$1,0))", p.Tenant).Scan(&got); err != nil {
		return 0, 0, false, dbError(err)
	}
	if !got {
		return 0, 0, true, nil
	}
	roots, rows, err = purgeExpired(ctx, tx, p, limit)
	return roots, rows, false, err
}

// purgeExpired does the purge; the caller holds the tenant's purge lock.
func purgeExpired(ctx context.Context, db database, p Principal, limit int) (int, int64, error) {
	var objects []Object
	for _, o := range p.Catalog.Objects {
		if metadata.Recyclable(o) {
			objects = append(objects, o)
		}
	}
	sort.Slice(objects, func(i, j int) bool { return objects[i].Name < objects[j].Name })
	if len(objects) == 0 || limit <= 0 {
		return 0, 0, nil
	}
	parts := make([]string, len(objects))
	for i, o := range objects {
		parts[i] = "SELECT delete_root,deleted_date FROM " + metadata.BinTableSQL(o) + " WHERE tenant_id=$1 AND id=delete_root AND deleted_date<now()-interval '" + binRetention + "'"
	}
	rows, err := db.Query(ctx, "SELECT delete_root FROM ("+strings.Join(parts, " UNION ALL ")+") b ORDER BY deleted_date,delete_root LIMIT $2", p.Tenant, limit)
	if err != nil {
		return 0, 0, dbError(err)
	}
	roots, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(roots) == 0 {
		return 0, 0, dbError(err)
	}
	var removed int64
	for _, o := range objects {
		n, err := removeBinRows(ctx, db, p, o, roots)
		if err != nil {
			return 0, 0, err
		}
		removed += n
	}
	return len(roots), removed, nil
}

// removeBinRows physically deletes the bin rows of roots from o's bin table
// and records the object's purged-through mark (D30-19), the latest
// deleted_date among them, in the same transaction. It returns the number of
// rows removed.
func removeBinRows(ctx context.Context, db database, p Principal, o Object, roots []string) (int64, error) {
	var n int64
	var through *time.Time
	err := db.QueryRow(ctx, "WITH d AS (DELETE FROM "+metadata.BinTableSQL(o)+" WHERE tenant_id=$1 AND delete_root=ANY($2) RETURNING deleted_date) SELECT count(*),max(deleted_date) FROM d",
		p.Tenant, roots).Scan(&n, &through)
	if err != nil || through == nil {
		return n, dbError(err)
	}
	// An insert, never an upsert: no row is locked, so callers that reach
	// objects in different orders cannot deadlock. Superseded rows are not
	// compacted (a delete would have to wait on concurrent inserters' tenant
	// scan; the table grows by one row per object per purge batch).
	_, err = db.Exec(ctx, "INSERT INTO sc_setup.bin_purged(tenant_id,object_name,purged_through) VALUES($1,$2,$3)", p.Tenant, o.Name, *through)
	return n, dbError(err)
}
