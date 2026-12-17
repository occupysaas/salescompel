package metadata

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"

	"salescompel/internal/fieldtype"
)

// Default-value formulas (Plan 64). The catalog keeps a field's default
// formula as source on its definition; it is compiled where it is used.

// DefaultFormulaKind reports a field type that can carry a default-value
// formula.
func DefaultFormulaKind(k fieldtype.Kind) bool {
	switch k {
	case fieldtype.Currency, fieldtype.Date, fieldtype.DateTime, fieldtype.Email, fieldtype.Number, fieldtype.Percent,
		fieldtype.Phone, fieldtype.Picklist, fieldtype.Text, fieldtype.TextArea, fieldtype.Url:
		return true
	}
	return false
}

// CheckDefaultFormula checks f's default-value formula on object against
// snap. It returns an error only for a problem that is not deferred to a
// later plan. internal/formula sets it when it is linked in, as it does
// LiveFormulas.
var CheckDefaultFormula func(snap Snapshot, object string, f Field) error

// checkDefaultFormula checks f's default formula, if it has one, through
// CheckDefaultFormula. Without the engine linked in, a default is refused
// rather than stored unchecked.
func checkDefaultFormula(snap Snapshot, object string, f Field) error {
	if f.DefaultValueFormula == nil {
		return nil
	}
	if CheckDefaultFormula == nil {
		return errors.New("default value formulas can't be checked: the formula engine is not linked")
	}
	return CheckDefaultFormula(snap, object, f)
}

// UpdateFieldDefaultFormulaTx sets or, with a nil source, removes the
// default-value formula of an existing field. It reports whether the stored
// definition changed.
func UpdateFieldDefaultFormulaTx(ctx context.Context, tx pgx.Tx, tenant, object, field string, source *string) (bool, error) {
	if schemaFixed(object) {
		return false, errSetupSchema
	}
	s, err := Load(ctx, tx, tenant)
	if err != nil {
		return false, err
	}
	f, err := s.Field(object, field)
	if err != nil {
		return false, err
	}
	// A calculated field has no stored definition of its own to change.
	if source != nil && (!DefaultFormulaKind(f.Kind()) || f.Formula != nil || f.Options.Summary != nil) {
		return false, fail("default formula does not apply to %s", f.Kind())
	}
	if source != nil && (!strings.HasSuffix(f.Name, "__c") || !f.Createable) {
		return false, fail("default formula applies only to custom fields that can be created")
	}
	if sameSource(f.DefaultValueFormula, source) {
		return false, nil
	}
	f.DefaultValueFormula = nil
	if source != nil {
		if strings.TrimSpace(*source) == "" {
			return false, fail("default formula is empty")
		}
		v := *source
		f.DefaultValueFormula = &v
	}
	f.DefaultedOnCreate = defaultedOnCreate(f)
	f.DefaultReason = ""
	if err = checkDefaultFormula(s, object, f); err != nil {
		return false, err
	}
	if f.ID == "" {
		return false, errors.New("field has no stored definition")
	}
	if err = writeFieldDefinition(ctx, tx, tenant, f); err != nil {
		return false, err
	}
	return true, nil
}

func sameSource(a, b *string) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}
