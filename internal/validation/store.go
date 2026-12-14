package validation

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/formula"
	"salescompel/internal/metadata"
)

const columns = `object,name,description,formula,error_message,coalesce(error_display_field,''),active,modified_by,modified_at`

func scanRule(row pgx.Row) (Rule, error) {
	var r Rule
	err := row.Scan(&r.Object, &r.Name, &r.Description, &r.Formula, &r.Message, &r.DisplayField, &r.Active, &r.ModifiedBy, &r.ModifiedAt)
	return r, err
}
func List(ctx context.Context, tx formula.Querier, tenant, object string) ([]Rule, error) {
	rows, err := tx.Query(ctx, `SELECT `+columns+` FROM sc_catalog.validation_rules WHERE tenant_id=$1
 AND ($2='' OR lower(object COLLATE "C")=lower($2 COLLATE "C")) ORDER BY lower(name COLLATE "C") COLLATE "C",name COLLATE "C",lower(object COLLATE "C") COLLATE "C",object COLLATE "C"`, tenant, object)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (Rule, error) { return scanRule(row) })
}

const byName = ` WHERE tenant_id=$1 AND lower(object COLLATE "C")=lower($2 COLLATE "C") AND lower(name COLLATE "C")=lower($3 COLLATE "C")`

func Get(ctx context.Context, tx pgx.Tx, tenant, fullName string) (Rule, error) {
	object, name, _ := strings.Cut(fullName, ".")
	return scanRule(tx.QueryRow(ctx, `SELECT `+columns+` FROM sc_catalog.validation_rules`+byName, tenant, object, name))
}

// Validate checks stored rule attributes and resolves object and field names.
func Validate(snap *metadata.Snapshot, r *Rule) error {
	object, err := snap.Object(r.Object)
	if err != nil {
		return err
	}
	r.Object = object.Name
	if !metadata.ValidAPIName(r.Name + "__c") {
		return errors.New("invalid validation rule API name")
	}
	if strings.TrimSpace(r.Message) == "" || utf8.RuneCountInString(r.Message) > 255 {
		return errors.New("validation rule message must contain 1 to 255 characters")
	}
	if utf8.RuneCountInString(r.Description) > 1000 {
		return errors.New("validation rule description exceeds 1000 characters")
	}
	if utf8.RuneCountInString(r.Formula) > 3900 {
		return errors.New("validation rule formula exceeds 3900 characters")
	}
	if r.DisplayField != "" {
		f, err := snap.Field(r.Object, r.DisplayField)
		if err != nil {
			return fmt.Errorf("In field: fieldName - no CustomField named %s.%s found", r.Object, r.DisplayField)
		}
		r.DisplayField = f.Name
	}
	return nil
}

// Save and Delete run inside the caller's owner transaction.
func Save(ctx context.Context, tx pgx.Tx, snap *metadata.Snapshot, tenant, user string, r Rule) ([]formula.Problem, error) {
	if err := Validate(snap, &r); err != nil {
		return nil, err
	}
	_, problems := Check(snap, r)
	_, err := tx.Exec(ctx, `INSERT INTO sc_catalog.validation_rules
 (tenant_id,object,name,active,description,formula,error_message,error_display_field,modified_by)
 VALUES($1,$2,$3,$4,$5,$6,$7,nullif($8,''),$9)
 ON CONFLICT(tenant_id,lower(object COLLATE "C"),lower(name COLLATE "C")) DO UPDATE SET
 name=excluded.name,active=excluded.active,description=excluded.description,formula=excluded.formula,
 error_message=excluded.error_message,error_display_field=excluded.error_display_field,
 modified_by=excluded.modified_by,modified_at=clock_timestamp()`, tenant, r.Object, r.Name, r.Active, r.Description, r.Formula, r.Message, r.DisplayField, user)
	if err != nil {
		return problems, err
	}
	clearTenantCache(tenant)
	return problems, metadata.BumpRevisionTx(ctx, tx, tenant)
}
func Delete(ctx context.Context, tx pgx.Tx, tenant, fullName string) error {
	object, name, _ := strings.Cut(fullName, ".")
	tag, err := tx.Exec(ctx, `DELETE FROM sc_catalog.validation_rules`+byName, tenant, object, name)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	clearTenantCache(tenant)
	return metadata.BumpRevisionTx(ctx, tx, tenant)
}
