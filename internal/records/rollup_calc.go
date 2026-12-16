package records

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/fieldtype"
	"salescompel/internal/metadata"
)

// The roll-up calculation is a direct write: it checks no permission of the
// caller and counts detail rows the caller cannot see (G63-07), and it moves
// SystemModstamp only, never LastModifiedDate or LastModifiedById (D63-08).

// rollupGroup is the roll-ups of one master that share a foreign key.
type rollupGroup struct {
	fk      Field
	rollups []Field
}

// calculateRollups writes the roll-ups of master over one detail object for
// ids, one UPDATE per foreign key. Precondition: the caller holds each
// master's lock (FOR NO KEY UPDATE or stronger) from an earlier statement,
// so the aggregate reads the detail rows committed before that lock.
func calculateRollups(ctx context.Context, db database, p Principal, master Object, rollups []metadata.Field, ids []string) error {
	return writeRollupGroups(ctx, db, p, master, rollups, ids, nil)
}

func writeRollupGroups(ctx context.Context, db database, p Principal, master Object, rollups []metadata.Field, ids []string, changed map[masterKey]bool) error {
	if len(ids) == 0 || len(rollups) == 0 {
		return nil
	}
	if p.Catalog == nil {
		return errors.New("roll-up calculation needs the tenant catalog")
	}
	var detailName string
	for _, f := range rollups {
		s := f.Options.Summary
		if s == nil {
			return fmt.Errorf("field %s of %s is not a roll-up summary field", f.Name, master.Name)
		}
		if detailName == "" {
			detailName = s.Detail
		} else if !strings.EqualFold(detailName, s.Detail) {
			return fmt.Errorf("roll-ups of %s over %s and %s in one calculation", master.Name, detailName, s.Detail)
		}
	}
	detail, err := p.Catalog.Object(detailName)
	if err != nil {
		return fmt.Errorf("roll-up detail object %q: %w", detailName, err)
	}
	var groups []*rollupGroup
	for _, f := range rollups {
		var g *rollupGroup
		for _, existing := range groups {
			if strings.EqualFold(existing.fk.Name, f.Options.Summary.ForeignKey) {
				g = existing
				break
			}
		}
		if g == nil {
			fk, ok := rollupDetailField(detail, f.Options.Summary.ForeignKey)
			if !ok {
				return fmt.Errorf("roll-up foreign key %q is not a field of %s", f.Options.Summary.ForeignKey, detail.Name)
			}
			g = &rollupGroup{fk: fk}
			groups = append(groups, g)
		}
		g.rollups = append(g.rollups, f)
	}
	for _, g := range groups {
		sql, args, err := rollupUpdateSQL(p, master, detail, g, ids)
		if err != nil {
			return err
		}
		if changed != nil {
			rows, err := db.Query(ctx, sql+" RETURNING m.id", args...)
			if err != nil {
				return dbError(err)
			}
			written, err := pgx.CollectRows(rows, pgx.RowTo[string])
			if err != nil {
				return dbError(err)
			}
			for _, id := range written {
				changed[masterKey{master.Name, id}] = true
			}
		} else if _, err = db.Exec(ctx, sql, args...); err != nil {
			return dbError(err)
		}
	}
	return nil
}

// rollupUpdateSQL builds the one UPDATE of a group: aggregate once in agg,
// then write the masters whose stored values differ.
func rollupUpdateSQL(p Principal, master, detail Object, g *rollupGroup, ids []string) (string, []any, error) {
	args := []any{p.Tenant, ids}
	cols := make([]string, 0, len(g.rollups))
	aggs := make([]string, 0, len(g.rollups))
	selects := make([]string, 0, len(g.rollups))
	convert := false
	for i, f := range g.rollups {
		expr, next, conv, err := rollupAggregate(p, detail, f, args)
		if err != nil {
			return "", nil, err
		}
		args, convert = next, convert || conv
		alias := "a" + strconv.Itoa(i+1)
		cols = append(cols, pgx.Identifier{f.Column}.Sanitize())
		aggs = append(aggs, "agg."+alias)
		selects = append(selects, expr+" AS "+alias)
	}
	from := "(SELECT DISTINCT id FROM unnest($2::text[]) AS u(id)) AS x(id) LEFT JOIN " + detail.TableSQL() +
		" d ON d.tenant_id = $1 AND d." + pgx.Identifier{g.fk.Column}.Sanitize() + " = x.id"
	if convert {
		mcur, ok := rollupDetailField(master, metadata.CurrencyField)
		dcur, ok2 := rollupDetailField(detail, metadata.CurrencyField)
		if !ok || !ok2 {
			return "", nil, fmt.Errorf("roll-up currency conversion needs %s on %s and %s", metadata.CurrencyField, master.Name, detail.Name)
		}
		from += " LEFT JOIN " + master.TableSQL() + " mm ON mm.tenant_id = $1 AND mm.id = x.id" +
			" LEFT JOIN sc_setup.currency_types cr ON cr.tenant_id = $1 AND cr.iso_code = mm." + pgx.Identifier{mcur.Column}.Sanitize() +
			" LEFT JOIN sc_setup.currency_types r ON r.tenant_id = $1 AND r.iso_code = d." + pgx.Identifier{dcur.Column}.Sanitize()
	}
	set, target, value := "", "", ""
	if len(cols) == 1 {
		set, target, value = cols[0]+" = "+aggs[0], "m."+cols[0], aggs[0]
	} else {
		qualified := make([]string, len(cols))
		for i, c := range cols {
			qualified[i] = "m." + c
		}
		set = "(" + strings.Join(cols, ", ") + ") = (" + strings.Join(aggs, ", ") + ")"
		target = "(" + strings.Join(qualified, ", ") + ")"
		value = "(" + strings.Join(aggs, ", ") + ")"
	}
	sql := "UPDATE " + master.TableSQL() + " m SET " + set + ", system_modstamp = now()" +
		" FROM (SELECT x.id, " + strings.Join(selects, ", ") + " FROM " + from + " GROUP BY x.id) agg" +
		" WHERE m.tenant_id = $1 AND m.id = agg.id AND " + target + " IS DISTINCT FROM " + value
	return sql, args, nil
}

// rollupAggregate renders one roll-up's aggregate over the detail alias d and
// reports whether it converts currencies.
func rollupAggregate(p Principal, detail Object, f Field, args []any) (string, []any, bool, error) {
	s := f.Options.Summary
	op := strings.ToLower(s.Operation)
	var expr string
	convert := false
	switch op {
	case "count":
		expr = "count(d.id)"
	case "sum", "min", "max":
		summarized, ok := rollupDetailField(detail, s.Field)
		if !ok {
			return "", nil, false, fmt.Errorf("roll-up summarized field %q is not a field of %s", s.Field, detail.Name)
		}
		v := "d." + pgx.Identifier{summarized.Column}.Sanitize()
		if p.Catalog.MultiCurrency && summarized.Kind() == fieldtype.Currency {
			v += " * coalesce(cr.conversion_rate,1) / coalesce(r.conversion_rate,1)"
			convert = true
		}
		expr = op + "(" + v + ")"
	default:
		return "", nil, false, fmt.Errorf("roll-up operation %q of %s is not count, sum, min or max", s.Operation, f.Name)
	}
	if len(s.Filters) > 0 {
		where, next, err := rollupFilterSQL(detail, "d", s.Filters, args)
		if err != nil {
			return "", nil, false, err
		}
		args = next
		expr += " FILTER (WHERE " + where + ")"
	}
	if op == "sum" {
		expr = "coalesce(" + expr + ",0)"
	}
	if convert {
		expr = "round(" + expr + ", " + strconv.Itoa(f.Scale) + ")"
	}
	return expr, args, convert, nil
}

// calculateMasters calculates every roll-up of each locked master, in lock
// order; detail "" means all detail objects, otherwise only the roll-ups over
// detail. A master's roll-ups are grouped by detail object, in byte order of
// the detail's name. Precondition: as calculateRollups, the caller holds each
// master's lock from an earlier statement.
func calculateMasters(ctx context.Context, db database, p Principal, masters map[string][]string, detail string) error {
	refs, err := sortedMasters(p, masters)
	if err != nil {
		return err
	}
	return calculateMasterRefs(ctx, db, p, refs, detail, nil)
}

func calculateMasterRefs(ctx context.Context, db database, p Principal, refs []masterRef, detail string, changed map[masterKey]bool) error {
	for i := 0; i < len(refs); {
		obj := refs[i].Object
		ids := []string{}
		j := i
		for ; j < len(refs) && refs[j].Object.TableSQL() == obj.TableSQL(); j++ {
			ids = append(ids, refs[j].ID)
		}
		i = j
		byDetail := map[string][]Field{}
		names := map[string]string{}
		for _, f := range metadata.RollupsOn(obj) {
			d := f.Options.Summary.Detail
			if detail != "" && !strings.EqualFold(d, detail) {
				continue
			}
			key := strings.ToLower(d)
			if _, ok := names[key]; !ok {
				names[key] = d
			}
			byDetail[key] = append(byDetail[key], f)
		}
		keys := make([]string, 0, len(names))
		for key := range names {
			keys = append(keys, key)
		}
		sort.Slice(keys, func(a, b int) bool { return names[keys[a]] < names[keys[b]] })
		for _, key := range keys {
			if err := writeRollupGroups(ctx, db, p, obj, byDetail[key], ids, changed); err != nil {
				return err
			}
		}
	}
	return nil
}

// RollupBatch calculates field, a roll-up of master, on the next limit
// masters after `after` in the order of the table's primary key, for the
// recalculation job. It reads the ids without a lock (id > after, ORDER BY
// id, LIMIT limit), so the scan follows the (tenant_id, id) index in the
// database collation instead of reading the whole table, then locks them
// through lockRollupMasters, which sorts them into the lock order (byte
// order) itself, and calculates. Paging needs only one consistent order: the
// comparison and the ORDER BY use the same collation. last is the last id
// read, or after when none was; done is true when fewer than limit ids were
// read.
func (t *Tx) RollupBatch(ctx context.Context, master, field, after string, limit int) (last string, done bool, err error) {
	if limit < 1 {
		return "", false, errors.New("roll-up batch limit must be positive")
	}
	o, err := t.catalog.Object(master)
	if err != nil {
		return "", false, err
	}
	f, ok := rollupDetailField(o, field)
	if !ok || f.Options.Summary == nil {
		return "", false, fmt.Errorf("field %q of %s is not a roll-up summary field", field, o.Name)
	}
	p := t.principal
	p.Catalog = &t.catalog
	rows, err := t.db.Query(ctx, rollupPageSQL(o.TableSQL()), p.Tenant, after, limit)
	if err != nil {
		return "", false, dbError(err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return "", false, dbError(err)
	}
	last, done = after, len(ids) < limit
	if len(ids) == 0 {
		return last, done, nil
	}
	last = ids[len(ids)-1]
	if err = lockRollupMasters(ctx, t.db, p, map[string][]string{o.Name: ids}, nil); err != nil {
		return "", false, err
	}
	if err = calculateRollups(ctx, t.db, p, o, []Field{f}, ids); err != nil {
		return "", false, err
	}
	return last, done, nil
}

// rollupPageSQL reads the next page of a master table's ids for RollupBatch:
// $1 tenant, $2 the last id of the previous page, $3 the page size. It
// compares and orders by id in the column's own collation, so the scan can
// use the (tenant_id, id) primary key.
func rollupPageSQL(table string) string {
	return "SELECT id FROM " + table + " WHERE tenant_id=$1 AND id > $2 ORDER BY id LIMIT $3"
}
