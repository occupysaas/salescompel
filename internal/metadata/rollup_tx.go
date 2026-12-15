package metadata

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/fieldtype"
)

// RollupChange names the first property of a live roll-up that next changes
// and that may not change in place: "detail object", "foreign key", "type",
// "precision" or "scale". It returns "" when the change is allowed. The
// column and its readers depend on these, so they stay fixed.
func RollupChange(f, next Field) string {
	a, b := f.Options.Summary, next.Options.Summary
	switch {
	case a == nil || b == nil:
		return "type"
	case !strings.EqualFold(a.Detail, b.Detail):
		return "detail object"
	case !strings.EqualFold(a.ForeignKey, b.ForeignKey):
		return "foreign key"
	case f.Options.Kind != next.Options.Kind:
		return "type"
	case f.Precision != next.Precision:
		return "precision"
	case f.Scale != next.Scale:
		return "scale"
	}
	return ""
}

// rollupZeroDefault reports whether an operation's live column defaults to
// zero: a master with no detail rows counts and sums to zero (D63-03).
func rollupZeroDefault(op string) bool { return op == "count" || op == "sum" }

// rollupCalcChanged reports whether b aggregates other rows or values than a.
// Nil and empty filter lists are equal.
func rollupCalcChanged(a, b *Summary) bool {
	return a.Operation != b.Operation || a.Field != b.Field || !slices.Equal(a.Filters, b.Filters)
}

// UpdateRollupTx changes the label, operation, summarized field or filters
// of a live roll-up in place. BuildRollupChange checks in as if the old
// field were gone (departure 24); what RollupChange names is refused. It
// sets or drops the live column's DEFAULT 0 when the operation moves between
// count/sum and min/max, and queues a job when the calculation changed. It
// reports whether anything changed and does not bump the revision. Callers
// run rollup.Classify first: filter operations and values are checked there.
func UpdateRollupTx(ctx context.Context, tx pgx.Tx, tenant string, in FieldInput) (bool, error) {
	s, err := Load(ctx, tx, tenant)
	if err != nil {
		return false, err
	}
	o, err := s.Object(in.Object)
	if err != nil {
		return false, err
	}
	if schemaFixed(o.Name) {
		return false, errSetupSchema
	}
	old, ok := rollupField(o, in.Name)
	if !ok {
		return false, fail("field %s does not exist on %s", in.Name, o.Name)
	}
	if old.Options.Summary == nil {
		return false, fail("field %s is not a roll-up summary field", old.Name)
	}
	next, _, err := BuildRollupChange(in, o, s)
	if err != nil {
		return false, err
	}
	if what := RollupChange(old, next); what != "" {
		return false, fail("cannot change the %s of roll-up summary field %s", what, old.Name)
	}
	before, after := old.Options.Summary, next.Options.Summary
	labelChanged, calcChanged := old.Label != next.Label, rollupCalcChanged(before, after)
	if !labelChanged && !calcChanged {
		return false, nil
	}
	// Kind, precision, scale, id and column stay the old field's.
	updated := old
	updated.Label = next.Label
	updated.Options.Summary = after
	if err = writeFieldDefinition(ctx, tx, tenant, updated); err != nil {
		return false, err
	}
	// Live table only: the bin column never has a default.
	alter := ""
	switch was, is := rollupZeroDefault(before.Operation), rollupZeroDefault(after.Operation); {
	case was && !is:
		alter = " DROP DEFAULT"
	case !was && is:
		alter = " SET DEFAULT 0"
	}
	if alter != "" {
		if _, err = tx.Exec(ctx, "ALTER TABLE "+o.TableSQL()+" ALTER COLUMN "+pgx.Identifier{old.Column}.Sanitize()+alter); err != nil {
			return false, err
		}
	}
	if calcChanged {
		if _, err = QueueRollupJobTx(ctx, tx, tenant, updated); err != nil {
			return false, err
		}
	}
	return true, nil
}

// ConvertStoredRollupTx replaces the stored RollupSummary definition named
// in.Name with a live roll-up: it deletes the artifact and creates the field
// and its job in tx. On error the caller rolls back, so the artifact stays.
// Callers run rollup.Classify first, as for UpdateRollupTx.
func ConvertStoredRollupTx(ctx context.Context, tx pgx.Tx, tenant string, in FieldInput) (Field, error) {
	if in.Type != string(fieldtype.RollupSummary) || in.Summary == nil {
		return Field{}, fail("a roll-up summary field needs a summary definition")
	}
	s, err := Load(ctx, tx, tenant)
	if err != nil {
		return Field{}, err
	}
	o, err := s.Object(in.Object)
	if err != nil {
		return Field{}, err
	}
	var kind string
	err = tx.QueryRow(ctx, "SELECT kind FROM sc_catalog.artifacts WHERE tenant_id=$1 AND object_id=$2 AND lower(api_name)=lower($3)", tenant, o.ID, in.Name).Scan(&kind)
	if errors.Is(err, pgx.ErrNoRows) {
		return Field{}, fail("no stored definition named %s on %s", in.Name, o.Name)
	}
	if err != nil {
		return Field{}, err
	}
	if kind != string(fieldtype.RollupSummary) {
		return Field{}, fail("stored definition %s is a %s, not a roll-up summary", in.Name, kind)
	}
	if _, err = tx.Exec(ctx, "DELETE FROM sc_catalog.artifacts WHERE tenant_id=$1 AND object_id=$2 AND lower(api_name)=lower($3)", tenant, o.ID, in.Name); err != nil {
		return Field{}, err
	}
	return CreateFieldTx(ctx, tx, tenant, in)
}
