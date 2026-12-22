package records

import (
	"context"
	"errors"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"salescompel/internal/metadata"
)

// restoreRoot moves a locked bin root and every row deleted with it back to
// the live tables (design, "Undelete"): parents are checked first, rows go
// back parents first by column name, cleared lookups are set back, search is
// reindexed and the undelete hooks rerun the invariants.
func (s *undeleteState) restoreRoot(ctx context.Context) error {
	db, p, r := s.db, s.p, s.row
	roots, links := []string{r.id}, r.links
	pair, pairLinks, err := pairedRoot(ctx, db, p, r.o.Name, r.id)
	if err != nil {
		return err
	}
	if pair != "" {
		roots, links = append(roots, pair), append(links, pairLinks...)
	}
	set, err := binRows(ctx, db, p, roots)
	if err != nil {
		return err
	}
	if err = lockRestoredHierarchies(ctx, db, p, set, links); err != nil {
		return err
	}
	if err = lockRestoreAccounts(ctx, db, p, roots, set, links); err != nil {
		return err
	}
	if err = lockRestoreOpportunities(ctx, db, p, roots, set, links); err != nil {
		return err
	}
	if err = lockRestoreActivityParents(ctx, db, p, roots, set, links); err != nil {
		return err
	}
	if err = checkParents(ctx, db, p, roots, set); err != nil {
		return err
	}
	order, deferred, err := restoreOrder(p, set)
	if err != nil {
		return err
	}
	if err = noteRows(ctx, db, p, set, true); err != nil {
		return err
	}
	for _, name := range order {
		if err = restoreObject(ctx, db, p, name, roots, set.ids(), deferred[name]); err != nil {
			return err
		}
	}
	for _, name := range order {
		if err = restoreDeferred(ctx, db, p, name, roots, set.ids(), deferred[name]); err != nil {
			return err
		}
	}
	if err = dropBinRows(ctx, db, p, roots, set, false); err != nil {
		return err
	}
	if err = noteLinks(ctx, db, p, links); err != nil {
		return err
	}
	applied, err := applyLinks(ctx, db, p, set, links)
	if err != nil {
		return err
	}
	// Plan 42: the restored records and every row restored with them.
	for _, name := range set.objects() {
		for _, id := range set[name] {
			if err = syncSearch(ctx, db, p, name, id); err != nil {
				return err
			}
		}
	}
	s.restored = restoreState{set: set, links: applied}
	return nil
}

// binRows lists the bin rows of roots, by object, in one statement.
func binRows(ctx context.Context, db database, p Principal, roots []string) (binSet, error) {
	var objects []Object
	var parts []string
	for _, o := range p.Catalog.Objects {
		if metadata.Recyclable(o) && !metadata.IsSetupObject(o.Name) {
			parts = append(parts, "SELECT "+strconv.Itoa(len(objects))+",id FROM "+metadata.BinTableSQL(o)+" WHERE tenant_id=$1 AND delete_root=ANY($2)")
			objects = append(objects, o)
		}
	}
	set := binSet{}
	if len(parts) == 0 {
		return set, nil
	}
	rows, err := db.Query(ctx, strings.Join(parts, " UNION ALL ")+" ORDER BY 1,2", p.Tenant, roots)
	if err != nil {
		return nil, dbError(err)
	}
	var i int
	var id string
	_, err = pgx.ForEachRow(rows, []any{&i, &id}, func() error {
		set[objects[i].Name] = append(set[objects[i].Name], id)
		return nil
	})
	return set, dbError(err)
}

// dropBinRows deletes the bin rows of roots. With purge they are physically
// removed (Empty Recycle Bin): getDeleted's earliestDateAvailable moves past
// them. Without, they were restored and exist again.
func dropBinRows(ctx context.Context, db database, p Principal, roots []string, set binSet, purge bool) error {
	for _, name := range set.objects() {
		o, err := p.Catalog.Object(name)
		if err != nil {
			return err
		}
		if purge {
			_, err = removeBinRows(ctx, db, p, o, roots)
		} else {
			_, err = db.Exec(ctx, "DELETE FROM "+metadata.BinTableSQL(o)+" WHERE tenant_id=$1 AND delete_root=ANY($2)", p.Tenant, roots)
			err = dbError(err)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// clearable reports a lookup that a delete of its target clears (SetNull,
// nillable): on restore it is cleared when its target is neither live nor
// restored, rather than refusing the restore.
func clearable(f Field) bool {
	return f.Options.DeleteBehavior == "SetNull" && f.Nillable
}

// liveTarget is the SQL condition that value expression col names a live row
// of one of targets, or one of the restored ids ($3).
func liveTarget(col string, targets []Object) string {
	parts := []string{col + "=ANY($3)"}
	for _, t := range targets {
		parts = append(parts, "EXISTS(SELECT FROM "+t.TableSQL()+" t WHERE t.tenant_id=$1 AND t.id="+col+")")
	}
	return "(" + strings.Join(parts, " OR ") + ")"
}

// softLink reports a system pointer rather than a parent: a quote line's
// opportunity line is its sync mirror. It comes back only when its target is
// restored too, and is left null otherwise.
func softLink(object string, f Field) bool {
	return object == "QuoteLineItem" && f.Name == "OpportunityLineItemId"
}

// restoreTargets are the record objects a lookup can point at, or nil when
// it can point outside them (users, setup rows), which no delete removes.
func restoreTargets(p Principal, f Field) []Object {
	var out []Object
	for _, name := range f.ReferenceTo {
		o, err := p.Catalog.Object(name)
		if err != nil || !metadata.Recyclable(o) || metadata.IsSetupObject(o.Name) {
			return nil
		}
		out = append(out, o)
	}
	return out
}

// checkParents refuses the restore when a parent lookup (Cascade, Restrict
// or not nillable) on a restored row names a row outside the restored set
// that is not live: its parent is in the bin or gone (D30-29). Clearable
// lookups are cleared instead (restoreObject).
func checkParents(ctx context.Context, db database, p Principal, roots []string, set binSet) error {
	all := set.ids()
	for _, name := range set.objects() {
		o, err := p.Catalog.Object(name)
		if err != nil {
			return err
		}
		for _, f := range o.Fields {
			// A restored activity derives its account from its current parents.
			if (name == "Task" || name == "Event") && f.Name == "AccountId" {
				continue
			}
			targets := restoreTargets(p, f)
			if !f.Options.Kind.Reference() || len(targets) == 0 || softLink(name, f) || clearable(f) {
				continue
			}
			col := "r." + pgx.Identifier{f.Column}.Sanitize()
			sql := "SELECT EXISTS(SELECT FROM " + metadata.BinTableSQL(o) + " r WHERE r.tenant_id=$1 AND r.delete_root=ANY($2) AND " + col + " IS NOT NULL AND " + col + "<>ALL($3)"
			for _, t := range targets {
				sql += " AND NOT EXISTS(SELECT FROM " + t.TableSQL() + " t WHERE t.tenant_id=$1 AND t.id=" + col + ")"
			}
			var missing bool
			if err = db.QueryRow(ctx, sql+")", p.Tenant, roots, all).Scan(&missing); err != nil {
				return dbError(err)
			}
			if missing {
				return errParentDeleted
			}
		}
	}
	return nil
}

// restoreOrder puts each object after the objects in the set that its
// non-SetNull lookups point at, which the Cascade sets keep acyclic. A
// SetNull or soft lookup to an object restored later is deferred: inserted
// null, then set once every row is back (Opportunity.SyncedQuoteId).
func restoreOrder(p Principal, set binSet) ([]string, map[string][]Field, error) {
	names := set.objects()
	deps := map[string]map[string]bool{}
	for _, name := range names {
		o, err := p.Catalog.Object(name)
		if err != nil {
			return nil, nil, err
		}
		deps[name] = map[string]bool{}
		for _, f := range o.Fields {
			// PersonContactId points back to a cascade child without a foreign key.
			// Keep its value on insert to satisfy the person Account check.
			if name == "Account" && f.Name == "PersonContactId" {
				continue
			}
			if !f.Options.Kind.Reference() || f.Options.DeleteBehavior == "SetNull" || softLink(name, f) {
				continue
			}
			for _, t := range restoreTargets(p, f) {
				if t.Name != name && len(set[t.Name]) > 0 {
					deps[name][t.Name] = true
				}
			}
		}
	}
	var order []string
	placed := map[string]bool{}
	for len(order) < len(names) {
		progressed := false
		for _, name := range names {
			if placed[name] {
				continue
			}
			ready := true
			for d := range deps[name] {
				ready = ready && placed[d]
			}
			if ready {
				order, placed[name], progressed = append(order, name), true, true
			}
		}
		if !progressed {
			return nil, nil, problem(500, "SERVER_UNAVAILABLE", "Storage operation failed")
		}
	}
	deferred := map[string][]Field{}
	for i, name := range order {
		o, _ := p.Catalog.Object(name)
		for _, f := range o.Fields {
			if !f.Options.Kind.Reference() || !(f.Options.DeleteBehavior == "SetNull" || softLink(name, f)) {
				continue
			}
			for _, t := range restoreTargets(p, f) {
				if softLink(name, f) || slices.Index(order, t.Name) > i {
					deferred[name] = append(deferred[name], f)
					break
				}
			}
		}
	}
	return order, deferred, nil
}

// restoreObject inserts the object's bin rows of roots into the live table,
// by column name, skipping generated columns. The rows come back live, with
// last-modified date and modstamp moved to now; CreatedDate and the
// last-modified user stay. A clearable lookup whose target is neither live
// nor restored comes back null.
func restoreObject(ctx context.Context, db database, p Principal, name string, roots, restored []string, deferred []Field) error {
	o, err := p.Catalog.Object(name)
	if err != nil {
		return err
	}
	cols, err := insertableColumns(ctx, db, o)
	if err != nil {
		return err
	}
	later := map[string]bool{}
	for _, f := range deferred {
		later[f.Column] = true
	}
	cleared := map[string]string{}
	for _, f := range o.Fields {
		if targets := restoreTargets(p, f); f.Options.Kind.Reference() && clearable(f) && len(targets) > 0 && !softLink(name, f) {
			col := "r." + pgx.Identifier{f.Column}.Sanitize()
			cleared[f.Column] = "CASE WHEN " + liveTarget(col, targets) + " THEN " + col + " END"
		}
	}
	values := make([]string, len(cols))
	for i, c := range cols {
		switch {
		case c == "is_deleted":
			values[i] = "false"
		case c == "last_modified_date" || c == "system_modstamp":
			values[i] = "now()"
		case later[c]:
			values[i] = "NULL"
		case cleared[c] != "":
			values[i] = cleared[c]
		default:
			values[i] = "r." + pgx.Identifier{c}.Sanitize()
		}
		cols[i] = pgx.Identifier{c}.Sanitize()
	}
	_, err = db.Exec(ctx, "INSERT INTO "+o.TableSQL()+" ("+strings.Join(cols, ",")+") SELECT "+strings.Join(values, ",")+
		" FROM "+metadata.BinTableSQL(o)+" r WHERE r.tenant_id=$1 AND r.delete_root=ANY($2) AND $3::text[] IS NOT NULL", p.Tenant, roots, restored)
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == "23503" {
		return errParentDeleted // a parent left after checkParents
	}
	return dbError(err)
}

// restoreDeferred sets the deferred lookups from the bin rows. A soft link
// comes back only when its target was restored with it, a clearable lookup
// only when its target is live or restored.
func restoreDeferred(ctx context.Context, db database, p Principal, name string, roots, restored []string, deferred []Field) error {
	if len(deferred) == 0 {
		return nil
	}
	o, err := p.Catalog.Object(name)
	if err != nil {
		return err
	}
	for _, f := range deferred {
		col := pgx.Identifier{f.Column}.Sanitize()
		keep := "r." + col + "=ANY($3)"
		if !softLink(name, f) {
			keep = liveTarget("r."+col, restoreTargets(p, f))
		}
		_, err = db.Exec(ctx, "UPDATE "+o.TableSQL()+" x SET "+col+"=r."+col+" FROM "+metadata.BinTableSQL(o)+
			" r WHERE x.tenant_id=$1 AND r.tenant_id=$1 AND r.delete_root=ANY($2) AND x.id=r.id AND r."+col+" IS NOT NULL AND "+keep,
			p.Tenant, roots, restored)
		if err != nil {
			return dbError(err)
		}
	}
	return nil
}

// insertableColumns lists the live columns an INSERT may name: those of
// liveColumns that are not generated (contacts.name, leads.name).
func insertableColumns(ctx context.Context, db database, o Object) ([]string, error) {
	rows, err := db.Query(ctx, "SELECT attname::text FROM pg_attribute WHERE attrelid=$1::regclass AND attnum>0 AND NOT attisdropped AND attgenerated='' ORDER BY attnum", o.TableSQL())
	if err != nil {
		return nil, dbError(err)
	}
	cols, err := pgx.CollectRows(rows, pgx.RowTo[string])
	return cols, dbError(err)
}

// applyLinks sets the cleared lookups back where the field is still null,
// the row is live and the value was restored, and returns those it set. The
// rows move to now, as their clearing did (D30-10).
func applyLinks(ctx context.Context, db database, p Principal, set binSet, links []Link) ([]Link, error) {
	restored := map[string]bool{}
	for _, id := range set.ids() {
		restored[id] = true
	}
	sort.SliceStable(links, func(i, j int) bool { return links[i].ID < links[j].ID })
	var applied []Link
	for _, l := range links {
		if !restored[l.Value] {
			continue
		}
		f, err := p.Catalog.Field(l.Object, l.Field)
		if err != nil {
			continue // the field was dropped while the record was in the bin
		}
		o, err := p.Catalog.Object(l.Object)
		if err != nil {
			continue
		}
		col := pgx.Identifier{f.Column}.Sanitize()
		tag, err := db.Exec(ctx, "UPDATE "+o.TableSQL()+" SET "+col+"=$3,last_modified_date=now(),system_modstamp=now() WHERE tenant_id=$1 AND id=$2 AND "+col+" IS NULL", p.Tenant, l.ID, l.Value)
		if err != nil {
			return nil, dbError(err)
		}
		if tag.RowsAffected() == 1 {
			applied = append(applied, l)
		}
	}
	return applied, nil
}
