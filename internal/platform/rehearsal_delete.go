package platform

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/load"
	"salescompel/internal/metadata"
)

// ErrNotRehearsal means that a tenant was not made by a cutover rehearsal,
// or isn't there, so it can't be deleted.
var ErrNotRehearsal = errors.New("no rehearsal made this tenant; only a rehearsal's tenant can be deleted")

// DeleteRehearsalTenant deletes tenant with its users, records, files and
// custom object tables, in one transaction. It refuses every tenant that
// CreateRehearsalTenant didn't make, and one that a load is running in.
func (s *Store) DeleteRehearsalTenant(ctx context.Context, tenant string) error {
	unlock, err := load.LockTenant(ctx, s.pool, tenant)
	if err != nil {
		return err
	}
	defer unlock()
	return pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SET LOCAL ROLE salescompel_owner"); err != nil {
			return err
		}
		// The lock that metadata changes take: this drops tables too.
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(739102)"); err != nil {
			return err
		}
		var rehearsal bool
		err := tx.QueryRow(ctx, "SELECT rehearsal FROM public.tenants WHERE id=$1 FOR UPDATE", tenant).Scan(&rehearsal)
		if errors.Is(err, pgx.ErrNoRows) || err == nil && !rehearsal {
			return ErrNotRehearsal
		}
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", tenant); err != nil {
			return err
		}
		if err := dropCustomTables(ctx, tx, tenant); err != nil {
			return err
		}
		blocking, err := restrictedTables(ctx, tx)
		if err != nil {
			return err
		}
		for _, table := range blocking {
			if _, err := tx.Exec(ctx, "DELETE FROM "+table+" WHERE tenant_id=$1", tenant); err != nil {
				return fmt.Errorf("delete from %s: %w", table, err)
			}
		}
		_, err = tx.Exec(ctx, "DELETE FROM public.tenants WHERE id=$1", tenant)
		return err
	})
}

// dropCustomTables drops the live and bin tables of tenant's custom objects.
// Each belongs to one tenant.
func dropCustomTables(ctx context.Context, tx pgx.Tx, tenant string) error {
	rows, err := tx.Query(ctx, "SELECT physical_table FROM sc_catalog.objects WHERE tenant_id=$1 AND physical_schema=$2 AND physical_table<>''", tenant, "sc_records")
	if err != nil {
		return err
	}
	names, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil || len(names) == 0 {
		return err
	}
	var tables []string
	for _, name := range names {
		tables = append(tables, pgx.Identifier{"sc_records", name}.Sanitize(), pgx.Identifier{metadata.BinSchema, name}.Sanitize())
	}
	_, err = tx.Exec(ctx, "DROP TABLE IF EXISTS "+strings.Join(tables, ","))
	return err
}

// restrictedTables lists the tables whose rows stop a parent's delete (ON
// DELETE RESTRICT), children before parents. The tenant's delete cascades to
// all the others.
func restrictedTables(ctx context.Context, tx pgx.Tx) ([]string, error) {
	rows, err := tx.Query(ctx, `SELECT conrelid::regclass::text,confrelid::regclass::text FROM pg_constraint
		WHERE contype='f' AND confdeltype='r' ORDER BY 1,2`)
	if err != nil {
		return nil, err
	}
	type key struct{ child, parent string }
	keys, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (k key, err error) {
		return k, row.Scan(&k.child, &k.parent)
	})
	if err != nil {
		return nil, err
	}
	children, restricted := map[string][]string{}, map[string]bool{}
	for _, k := range keys {
		children[k.parent] = append(children[k.parent], k.child)
		restricted[k.child] = true
	}
	const visiting, done = 1, 2
	var order []string
	state := map[string]int{}
	var visit func(string) error
	visit = func(table string) error {
		switch state[table] {
		case visiting:
			return fmt.Errorf("the tables that refer to %s form a circle", table)
		case done:
			return nil
		}
		state[table] = visiting
		for _, child := range children[table] {
			if err := visit(child); err != nil {
				return err
			}
		}
		state[table] = done
		if restricted[table] {
			order = append(order, table)
		}
		return nil
	}
	for _, k := range keys {
		if err := visit(k.child); err != nil {
			return nil, err
		}
	}
	return order, nil
}
