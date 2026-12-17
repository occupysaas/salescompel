package metadata

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"regexp"
	"salescompel/internal/fieldtype"
	"strings"
	"time"
	"unicode/utf8"
)

// ObjectInput requests a custom object. NameType is Text (default) or
// AutoNumber, which requires DisplayFormat.
type ObjectInput struct {
	Name, Label, PluralLabel string
	NameType, DisplayFormat  string
	StartingNumber           int64
}

var apiName = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,39}__c$`)
var currencyCode = regexp.MustCompile(`^[A-Z]{3}$`)

func ValidAPIName(name string) bool {
	stem := strings.TrimSuffix(name, "__c")
	return apiName.MatchString(name) && !strings.Contains(stem, "__") && !strings.HasSuffix(stem, "_")
}
func validLabel(s string) bool {
	return utf8.ValidString(s) && !strings.ContainsRune(s, 0) && strings.TrimSpace(s) != "" && utf8.RuneCountInString(s) <= 80
}
func randomID() string {
	var b [16]byte
	if _, e := rand.Read(b[:]); e != nil {
		panic(e)
	}
	return hex.EncodeToString(b[:])
}
func ownerTx(ctx context.Context, p *pgxpool.Pool, tenant string, fn func(pgx.Tx) error) error {
	tx, e := p.Begin(ctx)
	if e != nil {
		return e
	}
	defer tx.Rollback(context.Background())
	if _, e = tx.Exec(ctx, "SET LOCAL ROLE salescompel_owner"); e != nil {
		return e
	}
	if _, e = tx.Exec(ctx, "SET LOCAL lock_timeout='5s'; SELECT pg_advisory_xact_lock(739102)"); e != nil {
		return e
	}
	if _, e = tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", tenant); e != nil {
		return e
	}
	if e = fn(tx); e != nil {
		return e
	}
	return tx.Commit(ctx)
}

// lockRevision verifies the tenant exists and serializes catalog changes.
func lockRevision(ctx context.Context, tx pgx.Tx, tenant string) error {
	var revision int64
	if e := tx.QueryRow(ctx, "SELECT revision FROM sc_catalog.revisions WHERE tenant_id=$1 FOR UPDATE", tenant).Scan(&revision); e != nil {
		return errors.New("tenant is not provisioned")
	}
	return nil
}

// startCounter creates an auto-number counter and numbers existing records
// in ascending Id order, then makes the column required and unique.
func startCounter(ctx context.Context, tx pgx.Tx, tenant string, o Object, f Field) error {
	col := pgx.Identifier{f.Column}.Sanitize()
	rows, e := tx.Query(ctx, "SELECT id FROM "+o.TableSQL()+" WHERE tenant_id=$1 ORDER BY id", tenant)
	if e != nil {
		return e
	}
	ids, e := pgx.CollectRows(rows, pgx.RowTo[string])
	if e != nil {
		return e
	}
	next, now := f.Options.StartingNumber, time.Now().UTC()
	for _, id := range ids {
		v, e := fieldtype.FormatAutoNumber(f.Options.DisplayFormat, next, now)
		if e != nil {
			return e
		}
		if _, e = tx.Exec(ctx, "UPDATE "+o.TableSQL()+" SET "+col+"=$3 WHERE tenant_id=$1 AND id=$2", tenant, id, v); e != nil {
			return e
		}
		next++
	}
	if _, e = tx.Exec(ctx, "INSERT INTO sc_catalog.auto_numbers(tenant_id,field_id,next_value) VALUES($1,$2,$3)", tenant, f.ID, next); e != nil {
		return e
	}
	if e = AlterRecordColumn(ctx, tx, o, ColumnOp{Kind: "notnull", Column: f.Column}); e != nil {
		return e
	}
	_, e = tx.Exec(ctx, "CREATE UNIQUE INDEX "+pgx.Identifier{"uq_" + f.ID}.Sanitize()+" ON "+o.TableSQL()+"(tenant_id,"+col+")")
	return e
}

func CreateObject(ctx context.Context, p *pgxpool.Pool, tenant string, in ObjectInput) (Object, error) {
	name, column, err := prepareObjectName(in)
	if err != nil {
		return Object{}, err
	}
	var o Object
	err = OwnerTx(ctx, p, tenant, func(tx pgx.Tx) error {
		var err error
		o, err = createObjectTx(ctx, tx, tenant, in, name, column)
		if err != nil {
			return err
		}
		return BumpRevisionTx(ctx, tx, tenant)
	})
	return o, err
}

// storedNameTakenSQL pins pg_c_utf8 so the match does not depend on the
// database default collation.
const storedNameTakenSQL = "SELECT EXISTS(SELECT FROM sc_catalog.artifacts WHERE tenant_id=$1 AND object_id=$2 AND lower(api_name COLLATE pg_c_utf8)=lower($3 COLLATE pg_c_utf8))"

// storedNameTaken reports whether a stored-not-enforced definition reserves name.
func storedNameTaken(ctx context.Context, tx pgx.Tx, tenant, objectID, name string) (bool, error) {
	var taken bool
	e := tx.QueryRow(ctx, storedNameTakenSQL, tenant, objectID, name).Scan(&taken)
	return taken, e
}

func CreateField(ctx context.Context, p *pgxpool.Pool, tenant string, in FieldInput) (Field, error) {
	if err := validateFieldInput(in); err != nil {
		return Field{}, err
	}
	var f Field
	err := OwnerTx(ctx, p, tenant, func(tx pgx.Tx) error {
		var err error
		f, err = createFieldTx(ctx, tx, tenant, in)
		if err != nil {
			return err
		}
		return BumpRevisionTx(ctx, tx, tenant)
	})
	return f, err
}

// CreateStoredField retains a stored-not-enforced definition (formula,
// roll-up summary, encrypted text, geolocation or rich text). It creates no
// column and is never described; its exact source bytes are kept.
func CreateStoredField(ctx context.Context, p *pgxpool.Pool, tenant, object string, definition []byte) (StoredField, error) {
	parsed, err := parseStoredField(definition)
	if err != nil {
		return StoredField{}, err
	}
	var out StoredField
	err = OwnerTx(ctx, p, tenant, func(tx pgx.Tx) error {
		var err error
		out, err = createStoredFieldTx(ctx, tx, tenant, object, definition, parsed)
		if err != nil {
			return err
		}
		return BumpRevisionTx(ctx, tx, tenant)
	})
	return out, err
}

// errSetupSchema refuses schema changes on the setup objects, whose
// storage and access rules are fixed (Plan 33).
var errSetupSchema = errors.New("setup objects can't be changed")

// schemaFixed is true for the objects whose schema an admin can't change:
// the setup objects, RecentlyViewed, which is a view over sc_ui, and the flow
// views over the flow tables; the views have no table of their own to alter.
func schemaFixed(object string) bool {
	return IsSetupObject(object) || strings.EqualFold(object, RecentlyViewedObject) || IsFlowView(object)
}

var customColumn = regexp.MustCompile(`^f_[a-f0-9]{32}$`)
var customTable = regexp.MustCompile(`^o_[a-f0-9]{32}$`)

// dropGrants removes the permission rows naming a deleted object or field
// and bumps the permission revision, so cached permissions are reloaded and
// a later field or object of the same name starts with no grant.
// column and tables are constants; value is the deleted name.
func dropGrants(ctx context.Context, tx pgx.Tx, tenant, column, value string, tables ...string) error {
	for _, t := range tables {
		if _, e := tx.Exec(ctx, "DELETE FROM sc_setup."+t+" WHERE tenant_id=$1 AND "+column+"=$2", tenant, value); e != nil {
			return e
		}
	}
	_, e := tx.Exec(ctx, "UPDATE sc_setup.revisions SET revision=revision+1 WHERE tenant_id=$1", tenant)
	return e
}

// DeleteField drops a custom field made by CreateField, with its column and
// field permissions, in one transaction.
// DeleteField: callers that delete in production must call validation.GuardFieldDelete first (Plan 62).
func DeleteField(ctx context.Context, p *pgxpool.Pool, tenant, object, field string) error {
	return OwnerTx(ctx, p, tenant, func(tx pgx.Tx) error {
		if err := DeleteFieldTx(ctx, tx, tenant, object, field); err != nil {
			return err
		}
		return BumpRevisionTx(ctx, tx, tenant)
	})
}

// DeleteObject drops a custom object made by CreateObject, with its table,
// fields and object and field permissions, in one transaction. A table that
// another object's lookup still references is not dropped.
// DeleteObject: callers that delete in production must call validation.GuardObjectDelete first (Plan 62).
func DeleteObject(ctx context.Context, p *pgxpool.Pool, tenant, object string) error {
	return OwnerTx(ctx, p, tenant, func(tx pgx.Tx) error {
		if err := DeleteObjectTx(ctx, tx, tenant, object); err != nil {
			return err
		}
		return BumpRevisionTx(ctx, tx, tenant)
	})
}

// SetCurrency changes the tenant corporate currency used for UI formatting.
func SetCurrency(ctx context.Context, p *pgxpool.Pool, tenant, code string) error {
	if !currencyCode.MatchString(code) {
		return errors.New("currency must be a three-letter uppercase ISO 4217 code")
	}
	return ownerTx(ctx, p, tenant, func(tx pgx.Tx) error {
		// The corporate currency can't move once multi-currency is on
		// (G54-04): records and rates are stated against it.
		tag, e := tx.Exec(ctx, "UPDATE sc_catalog.settings SET currency_iso_code=$2 WHERE tenant_id=$1 AND (NOT multi_currency OR currency_iso_code=$2)", tenant, code)
		if e == nil && tag.RowsAffected() != 1 {
			e = errors.New("tenant is not provisioned, or has multi-currency on and can't change its corporate currency")
		}
		return e
	})
}

// Inspect renders a snapshot for the operator with each definition's status.
func Inspect(s Snapshot) map[string]any {
	objects := []map[string]any{}
	for _, o := range s.Objects {
		fields := []map[string]any{}
		for _, f := range o.Fields {
			// Best-effort rendering for the operator: a field that cannot be
			// round-tripped still appears, with its identifying names.
			raw, mErr := json.Marshal(f)
			m := map[string]any{}
			if mErr != nil || json.Unmarshal(raw, &m) != nil {
				m = map[string]any{"name": f.Name, "label": f.Label}
			}
			m["status"] = "active"
			fields = append(fields, m)
		}
		for _, sf := range s.Stored {
			if sf.Object == o.Name && !sf.Live { // a live formula field is listed above as a calculated field
				m := map[string]any{"name": sf.Name, "label": sf.Label, "type": sf.Kind, "status": "stored-not-enforced"}
				if sf.Reason != "" {
					m["reason"] = sf.Reason
				}
				fields = append(fields, m)
			}
		}
		objects = append(objects, map[string]any{"name": o.Name, "label": o.Label, "labelPlural": o.PluralLabel, "fields": fields})
	}
	return map[string]any{"Tenant": s.Tenant, "Revision": s.Revision, "Currency": s.Currency, "Objects": objects}
}

// ProtectTable installs one closed tenant policy. Owner gets the same policy;
// operator paths set tenant explicitly. Grants are conditional during legacy adoption.
func ProtectTable(ctx context.Context, tx pgx.Tx, schema, table string, readOnly bool) error {
	q := pgx.Identifier{schema, table}.Sanitize()
	sql := "ALTER TABLE " + q + " ENABLE ROW LEVEL SECURITY; ALTER TABLE " + q + " FORCE ROW LEVEL SECURITY; CREATE POLICY tenant_isolation ON " + q + " USING(tenant_id=nullif(current_setting('salescompel.tenant_id',true),'')) WITH CHECK(tenant_id=nullif(current_setting('salescompel.tenant_id',true),''))"
	if _, e := tx.Exec(ctx, sql); e != nil {
		return e
	}
	var role bool
	tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM pg_roles WHERE rolname='salescompel_records')").Scan(&role)
	if role {
		grant := "SELECT,INSERT,UPDATE,DELETE"
		if readOnly {
			grant = "SELECT"
		}
		_, e := tx.Exec(ctx, "GRANT "+grant+" ON "+q+" TO salescompel_records")
		return e
	}
	return nil
}
