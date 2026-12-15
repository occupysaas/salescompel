package validation

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/contract"
	"salescompel/internal/formula"
	"salescompel/internal/metadata"
)

// GuardFieldDelete checks rules against the catalog before removing a field.
func GuardFieldDelete(ctx context.Context, q formula.Querier, snap *metadata.Snapshot, object, field string) error {
	return guardDelete(ctx, q, snap, object, field)
}

// GuardObjectDelete checks other objects' rules before removing an object.
func GuardObjectDelete(ctx context.Context, q formula.Querier, snap *metadata.Snapshot, object string) error {
	return guardDelete(ctx, q, snap, object, "")
}

func guardDelete(ctx context.Context, q formula.Querier, snap *metadata.Snapshot, object, field string) error {
	names, err := Referencing(ctx, q, snap, object, field)
	if err != nil {
		return err
	}
	var blocking []string
	for _, full := range names {
		owner, rule, _ := strings.Cut(full, ".")
		if field != "" || !strings.EqualFold(owner, object) {
			blocking = append(blocking, rule)
		}
	}
	if len(blocking) > 0 {
		return contract.Invalid("FIELD_INTEGRITY_EXCEPTION", "This custom field is referenced elsewhere in salesforce.com. : Validation Rule - "+strings.Join(blocking, ", ")+".")
	}
	// A formula field that reads the field would stop being calculated
	// (Plan 61). The wording follows the validation rule refusal (G61-04).
	if fields := formula.ReferencingFields(snap, object, field); len(fields) > 0 {
		return contract.Invalid("FIELD_INTEGRITY_EXCEPTION", "This custom field is referenced elsewhere in salesforce.com. : Custom Field - "+strings.Join(fields, ", ")+".")
	}
	return nil
}

func DeleteObjectRules(ctx context.Context, tx pgx.Tx, tenant, object string) error {
	rules, err := List(ctx, tx, tenant, object)
	if err != nil {
		return err
	}
	for _, r := range rules {
		if err := Delete(ctx, tx, tenant, r.FullName()); err != nil {
			return err
		}
	}
	return nil
}
