package metadata

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/recordid"
)

// EnableMultiCurrency turns on multiple currencies for a tenant (D54-01,
// D54-03). The org's currency becomes the corporate CurrencyType at rate 1,
// and every existing record and user is stamped with it. It can't be undone;
// running it again changes nothing.
func EnableMultiCurrency(ctx context.Context, p *pgxpool.Pool, tenant string) error {
	return OwnerTx(ctx, p, tenant, func(tx pgx.Tx) error { return EnableMultiCurrencyTx(ctx, tx, tenant) })
}

// EnableMultiCurrencyTx runs inside the caller's owner transaction.
func EnableMultiCurrencyTx(ctx context.Context, tx pgx.Tx, tenant string) error {
	var on bool
	var code string
	if e := tx.QueryRow(ctx, "SELECT multi_currency,currency_iso_code FROM sc_catalog.settings WHERE tenant_id=$1 FOR UPDATE", tenant).Scan(&on, &code); e != nil {
		if errors.Is(e, pgx.ErrNoRows) {
			return errors.New("tenant is not provisioned")
		}
		return e
	}
	if on {
		return nil
	}
	if !IsISOCurrency(code) {
		return fmt.Errorf("the org currency %q is not an ISO 4217 code", code)
	}
	id, e := recordid.New("01L")
	if e != nil {
		return e
	}
	if _, e = tx.Exec(ctx, `INSERT INTO sc_setup.currency_types(id,tenant_id,iso_code,conversion_rate,decimal_places,is_active,is_corporate)
		VALUES($1,$2,$3,1,$4,true,true)`, id, tenant, code, ISODecimals(code)); e != nil {
		return e
	}
	if _, e = tx.Exec(ctx, "UPDATE sc_catalog.settings SET multi_currency=true WHERE tenant_id=$1", tenant); e != nil {
		return e
	}
	tables := []string{}
	for _, t := range currencyTables {
		tables = append(tables, pgx.Identifier{"public", t}.Sanitize(), pgx.Identifier{BinSchema, t}.Sanitize())
	}
	rows, e := tx.Query(ctx, "SELECT physical_table FROM sc_catalog.objects WHERE tenant_id=$1 AND physical_schema='sc_records' AND physical_table<>''", tenant)
	if e != nil {
		return e
	}
	for rows.Next() {
		var t string
		if e = rows.Scan(&t); e != nil {
			rows.Close()
			return e
		}
		tables = append(tables, pgx.Identifier{"sc_records", t}.Sanitize(), pgx.Identifier{BinSchema, t}.Sanitize())
	}
	rows.Close()
	if e = rows.Err(); e != nil {
		return e
	}
	for _, t := range tables {
		if _, e = tx.Exec(ctx, "UPDATE "+t+" SET currency_iso_code=$2 WHERE tenant_id=$1 AND currency_iso_code IS NULL", tenant, code); e != nil {
			return e
		}
	}
	if _, e = tx.Exec(ctx, "UPDATE sc_setup.users SET default_currency_iso_code=$2 WHERE tenant_id=$1 AND default_currency_iso_code IS NULL", tenant, code); e != nil {
		return e
	}
	return BumpRevisionTx(ctx, tx, tenant)
}
