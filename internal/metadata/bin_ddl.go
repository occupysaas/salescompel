package metadata

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// Every record table has a twin in schema sc_bin with the same name: the
// live columns in the same types, without constraints other than NOT NULL on
// tenant_id and id, the primary key (tenant_id, id) and a cascading foreign
// key to the tenant, plus the bin columns. The functions here own every DDL change to a record table and
// apply it to both tables in the caller's transaction. Migration 20
// (0020_record_lifecycle.sql) builds the same shape for the tables that
// existed before it: a change to createBinTable must change it there too.

// BinSchema holds the recycle-bin twins of the record tables.
const BinSchema = "sc_bin"

// recordKeySQL starts every record table.
const recordKeySQL = "tenant_id text NOT NULL REFERENCES public.tenants(id) ON DELETE CASCADE,id varchar(18) NOT NULL"

// auditColumnsSQL ends every record table. The user columns stay nullable
// until the write path stamps them. currency_iso_code is the record currency,
// shown only in multi-currency tenants (0023_multi_currency.sql).
const auditColumnsSQL = "created_date timestamptz NOT NULL DEFAULT now(),created_by_id varchar(18)," +
	"last_modified_date timestamptz NOT NULL DEFAULT now(),last_modified_by_id varchar(18)," +
	"system_modstamp timestamptz NOT NULL DEFAULT now(),is_deleted boolean NOT NULL DEFAULT false CHECK(is_deleted=false)," +
	"currency_iso_code varchar(3)"

// binColumnsSQL are the columns only bin rows carry.
const binColumnsSQL = "ADD COLUMN deleted_date timestamptz NOT NULL,ADD COLUMN deleted_by_id varchar(18) NOT NULL," +
	"ADD COLUMN delete_root varchar(18) NOT NULL,ADD COLUMN restore_links jsonb,ADD PRIMARY KEY(tenant_id,id)," +
	"ADD FOREIGN KEY(tenant_id) REFERENCES public.tenants(id) ON DELETE CASCADE"

// ColumnOp is one column change. Kind is add, drop, type or notnull. Type is
// the bare column type. Constraint applies to the live table only and is
// appended after the column clause: column constraints, and after a comma
// further ALTER TABLE actions such as ADD CONSTRAINT … FOREIGN KEY.
type ColumnOp struct{ Kind, Column, Type, Constraint string }

// Recyclable reports whether o is a record object: one with audit fields,
// IsDeleted and a bin table. Setup objects are not, nor are RecentlyViewed
// (view_dates.go) and the flow views (flow_views.go), which have no table of
// their own.
func Recyclable(o Object) bool {
	return o.Schema != SetupSchema && o.Name != RecentlyViewedObject && !IsFlowView(o.Name)
}

// BinTableSQL is the quoted name of o's bin table.
func BinTableSQL(o Object) string { return pgx.Identifier{BinSchema, o.Table}.Sanitize() }

// CreateRecordTable creates o's live table from columnsSQL (the columns and
// table constraints between id and the audit columns), its row security and
// grants, and its bin table.
func CreateRecordTable(ctx context.Context, tx pgx.Tx, o Object, columnsSQL string) error {
	if columnsSQL != "" {
		columnsSQL += ","
	}
	if _, e := tx.Exec(ctx, "CREATE TABLE "+o.TableSQL()+"("+recordKeySQL+","+columnsSQL+auditColumnsSQL+",PRIMARY KEY(tenant_id,id))"); e != nil {
		return e
	}
	if e := ProtectTable(ctx, tx, o.Schema, o.Table, false); e != nil {
		return e
	}
	return createBinTable(ctx, tx, o)
}

func createBinTable(ctx context.Context, tx pgx.Tx, o Object) error {
	bin := BinTableSQL(o)
	if _, e := tx.Exec(ctx, "CREATE TABLE "+bin+"(LIKE "+o.TableSQL()+")"); e != nil {
		return e
	}
	rows, e := tx.Query(ctx, "SELECT attname FROM pg_attribute WHERE attrelid=$1::regclass AND attnum>0 AND NOT attisdropped AND attnotnull AND attname NOT IN ('tenant_id','id') ORDER BY attnum", bin)
	if e != nil {
		return e
	}
	required, e := pgx.CollectRows(rows, pgx.RowTo[string])
	if e != nil {
		return e
	}
	alter := ""
	for _, c := range required {
		alter += "ALTER COLUMN " + pgx.Identifier{c}.Sanitize() + " DROP NOT NULL,"
	}
	if _, e = tx.Exec(ctx, "ALTER TABLE "+bin+" "+alter+binColumnsSQL); e != nil {
		return e
	}
	if _, e = tx.Exec(ctx, "CREATE INDEX ON "+bin+"(tenant_id,deleted_date); CREATE INDEX ON "+bin+"(tenant_id,delete_root)"); e != nil {
		return e
	}
	return ProtectTable(ctx, tx, BinSchema, o.Table, false)
}

// AlterRecordColumn applies op to o's live table and, without constraints or
// NOT NULL, to its bin table.
func AlterRecordColumn(ctx context.Context, tx pgx.Tx, o Object, op ColumnOp) error {
	col := pgx.Identifier{op.Column}.Sanitize()
	var live, bin string
	switch op.Kind {
	case "add":
		live = "ADD COLUMN " + col + " " + op.Type
		bin = live
	case "drop":
		live = "DROP COLUMN " + col
		bin = live
	case "type":
		live = "ALTER COLUMN " + col + " TYPE " + op.Type
		bin = live
	case "notnull":
		live = "ALTER COLUMN " + col + " SET NOT NULL"
	default:
		return fmt.Errorf("unknown column change %q", op.Kind)
	}
	if (op.Kind == "add" || op.Kind == "type") && op.Type == "" {
		return fmt.Errorf("column change %q needs a type", op.Kind)
	}
	if op.Constraint != "" {
		live += " " + op.Constraint
	}
	if _, e := tx.Exec(ctx, "ALTER TABLE "+o.TableSQL()+" "+live); e != nil {
		return e
	}
	if bin == "" || !Recyclable(o) {
		return nil
	}
	_, e := tx.Exec(ctx, "ALTER TABLE "+BinTableSQL(o)+" "+bin)
	return e
}

// DropRecordTable drops o's live table and its bin table.
func DropRecordTable(ctx context.Context, tx pgx.Tx, o Object) error {
	if _, e := tx.Exec(ctx, "DROP TABLE "+o.TableSQL()); e != nil {
		return e
	}
	if !Recyclable(o) {
		return nil
	}
	_, e := tx.Exec(ctx, "DROP TABLE "+BinTableSQL(o))
	return e
}

// LiveColumns lists the physical columns of o's live table in table order,
// including columns that no catalog field maps.
func LiveColumns(ctx context.Context, tx pgx.Tx, o Object) ([]string, error) {
	rows, e := tx.Query(ctx, "SELECT attname::text FROM pg_attribute WHERE attrelid=$1::regclass AND attnum>0 AND NOT attisdropped ORDER BY attnum", o.TableSQL())
	if e != nil {
		return nil, e
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}
