package platform

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"salescompel/internal/load"
	"salescompel/internal/metadata"
)

// ErrNotRehearsal means that a tenant was not made by a cutover rehearsal,
// or isn't there, so it can't be deleted.
var ErrNotRehearsal = errors.New("no rehearsal made this tenant; only a rehearsal's tenant can be deleted")

// DeleteRehearsalTenant deletes tenant with its users, records, files, custom
// fields and custom object tables. It refuses every tenant that
// CreateRehearsalTenant didn't make, and one that a load is running in.
//
// Other tenants go on working. Their record requests share a lock with table
// changes, so those are short transactions of their own, and the rows, which
// can take long, are deleted without that lock. A cleanup that stops halfway
// leaves a tenant nobody can sign in to; running it again finishes it.
func (s *Store) DeleteRehearsalTenant(ctx context.Context, tenant string) error {
	unlock, err := load.LockTenant(ctx, s.pool, tenant)
	if err != nil {
		return err
	}
	defer unlock()
	var rehearsal bool
	err = s.pool.QueryRow(ctx, "SELECT rehearsal FROM public.tenants WHERE id=$1", tenant).Scan(&rehearsal)
	if errors.Is(err, pgx.ErrNoRows) || err == nil && !rehearsal {
		return ErrNotRehearsal
	}
	if err != nil {
		return err
	}
	if err := s.endSignIns(ctx, tenant); err != nil {
		return err
	}
	if err := s.dropCustomSchema(ctx, tenant); err != nil {
		return err
	}
	return s.deleteTenantRows(ctx, tenant)
}

// rehearsalTx runs fn as the owner of the tables, with access to the rows of
// tenant only.
func (s *Store) rehearsalTx(ctx context.Context, tenant string, fn func(pgx.Tx) error) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SET LOCAL ROLE salescompel_owner"); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", tenant); err != nil {
			return err
		}
		return fn(tx)
	})
}

// endSignIns stops the tenant's users and clients, so that nobody writes to
// it while it is taken apart.
func (s *Store) endSignIns(ctx context.Context, tenant string) error {
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "UPDATE public.oauth_apps SET active=false WHERE tenant_id=$1", tenant); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, "UPDATE public.users SET active=false WHERE tenant_id=$1 RETURNING id", tenant)
		if err != nil {
			return err
		}
		users, err := pgx.CollectRows(rows, pgx.RowTo[string])
		if err != nil {
			return err
		}
		for _, id := range users {
			if err := deleteUserTokens(ctx, tx, id); err != nil {
				return err
			}
		}
		return nil
	})
}

// customColumn matches the columns of custom fields. Each belongs to one
// tenant, also in the tables of standard objects, which all tenants share.
var customColumn = regexp.MustCompile(`^f_[0-9a-f]{32}$`)

// dropCustomSchema drops the columns that tenant's custom fields added to
// shared tables, and then the live and bin tables of its custom objects. The
// catalog rows go in the same transactions, so a rerun starts where this
// stopped.
func (s *Store) dropCustomSchema(ctx context.Context, tenant string) error {
	type object struct {
		id, schema, table string
		columns           []string
	}
	var objects []object
	if err := s.rehearsalTx(ctx, tenant, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, `SELECT o.id,o.physical_schema,o.physical_table,coalesce(array_agg(f.physical_column ORDER BY f.physical_column) FILTER (WHERE f.id IS NOT NULL),'{}')
			FROM sc_catalog.objects o LEFT JOIN sc_catalog.fields f ON f.object_id=o.id WHERE o.tenant_id=$1 AND o.physical_table<>''
			GROUP BY o.id ORDER BY o.physical_schema='sc_records',o.physical_table`, tenant)
		if err != nil {
			return err
		}
		objects, err = pgx.CollectRows(rows, func(row pgx.CollectableRow) (o object, err error) {
			return o, row.Scan(&o.id, &o.schema, &o.table, &o.columns)
		})
		return err
	}); err != nil {
		return err
	}
	for _, o := range objects {
		live, bin := pgx.Identifier{o.schema, o.table}.Sanitize(), pgx.Identifier{metadata.BinSchema, o.table}.Sanitize()
		var statements []string
		forget := "DELETE FROM sc_catalog.objects WHERE tenant_id=$1 AND id=$2 AND $3::text[] IS NOT NULL"
		if o.schema == "sc_records" {
			// CASCADE: other objects' lookups to it. Those are this tenant's too.
			statements = []string{"DROP TABLE IF EXISTS " + live + "," + bin + " CASCADE"}
		} else {
			o.columns = slices.DeleteFunc(o.columns, func(c string) bool { return !customColumn.MatchString(c) })
			if len(o.columns) == 0 {
				continue
			}
			drops := make([]string, len(o.columns))
			for i, c := range o.columns {
				drops[i] = "DROP COLUMN IF EXISTS " + pgx.Identifier{c}.Sanitize()
			}
			for _, table := range []string{live, bin} {
				statements = append(statements, "ALTER TABLE IF EXISTS "+table+" "+strings.Join(drops, ","))
			}
			forget = "DELETE FROM sc_catalog.fields WHERE tenant_id=$1 AND object_id=$2 AND physical_column=ANY($3)"
		}
		err := s.rehearsalTx(ctx, tenant, func(tx pgx.Tx) error {
			// The lock that metadata changes take, with their patience.
			if _, err := tx.Exec(ctx, "SET LOCAL lock_timeout='5s'; SELECT pg_advisory_xact_lock(739102)"); err != nil {
				return err
			}
			for _, statement := range statements {
				if _, err := tx.Exec(ctx, statement); err != nil {
					return err
				}
			}
			_, err := tx.Exec(ctx, forget, tenant, o.id, o.columns)
			return err
		})
		if pg := (*pgconn.PgError)(nil); errors.As(err, &pg) && pg.Code == "55P03" {
			return errors.New("the server is too busy to change its tables now; run the cleanup again to go on")
		}
		if err != nil {
			return fmt.Errorf("drop %s: %w", live, err)
		}
	}
	return nil
}

// deleteTenantRows deletes everything that is left of tenant.
func (s *Store) deleteTenantRows(ctx context.Context, tenant string) error {
	return s.rehearsalTx(ctx, tenant, func(tx pgx.Tx) error {
		// Other tenants' custom fields have no values in this tenant's rows.
		rows, err := tx.Query(ctx, `SELECT k.conrelid::regclass::text,k.confrelid::regclass::text,k.confdeltype='r' FROM pg_constraint k
			WHERE k.contype='f' AND k.confdeltype IN ('r','c') AND k.confrelid<>'public.tenants'::regclass AND k.connamespace<>'sc_records'::regnamespace
			AND NOT EXISTS (SELECT FROM pg_attribute a WHERE a.attrelid=k.conrelid AND a.attnum=ANY(k.conkey) AND a.attname ~ $1) ORDER BY 1,2`, customColumn.String())
		if err != nil {
			return err
		}
		keys, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (k foreignKey, err error) {
			return k, row.Scan(&k.child, &k.parent, &k.restrict)
		})
		if err != nil {
			return err
		}
		for _, table := range restrictedTables(keys) {
			if _, err := tx.Exec(ctx, "DELETE FROM "+table+" WHERE tenant_id=$1", tenant); err != nil {
				return fmt.Errorf("delete from %s: %w", table, err)
			}
		}
		_, err = tx.Exec(ctx, "DELETE FROM public.tenants WHERE id=$1 AND rehearsal", tenant)
		return err
	})
}

// foreignKey is a key from child to parent. Deleting a parent row deletes
// the child's rows, or is refused because of them when restrict is set.
type foreignKey struct {
	child, parent string
	restrict      bool
}

// restrictedTables lists the tables whose rows stop another table's delete,
// each before the tables that it stops, also when those are only reached
// through a cascade. The tenant's delete cascades to all the others.
func restrictedTables(keys []foreignKey) []string {
	stops, cascades := map[string][]string{}, map[string][]string{}
	for _, k := range keys {
		if k.restrict {
			stops[k.parent] = append(stops[k.parent], k.child)
		} else {
			cascades[k.parent] = append(cascades[k.parent], k.child)
		}
	}
	var order []string
	seen := map[string]bool{}
	var visit func(string)
	visit = func(table string) {
		if seen[table] {
			return
		}
		seen[table] = true
		// Everything that a delete from table deletes.
		reached := []string{table}
		for i := 0; i < len(reached); i++ {
			for _, child := range stops[reached[i]] {
				visit(child)
			}
			for _, child := range cascades[reached[i]] {
				if !slices.Contains(reached, child) {
					reached = append(reached, child)
				}
			}
		}
		order = append(order, table)
	}
	for _, k := range keys {
		if k.restrict {
			visit(k.child)
		}
	}
	return order
}
