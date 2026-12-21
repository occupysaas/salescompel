package load

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/bulk"
	"salescompel/internal/metadata"
	"salescompel/internal/records"
)

const (
	codeMerged         = "person-contact-merged"
	codeDiffers        = "person-contact-differs"
	codeMissingAccount = "person-account-missing"
)

func personRow(cells []string, index int) bool {
	v := strings.TrimSpace(cell(cells, index))
	return v == "1" || strings.EqualFold(v, "true")
}

// PersonRecordType uses the mapped type when it is a person type, otherwise
// the standard person type. Reconciliation must make the same choice.
func PersonRecordType(ctx context.Context, tx pgx.Tx, tenant, mapped string) (string, error) {
	var id string
	err := tx.QueryRow(ctx, `SELECT id FROM sc_setup.record_types WHERE tenant_id=$1 AND sobject_type='Account' AND is_person_type
AND (id=$2 OR developer_name=$3) ORDER BY (id=$2) DESC LIMIT 1`, tenant, mapped, metadata.PersonRecordTypeName).Scan(&id)
	return id, err
}

// Read the committed Account so a resumed load uses the same generated ID.
func (ol *objectLoad) mergePerson(ctx context.Context, tx pgx.Tx, ops *records.Tx, b *rowBuilder, r sourceRow, key string, out Outcome) (Outcome, []warning, error) {
	out.Kind, out.Code, out.Fields = kindFailed, codeMissingAccount, []string{"AccountId"}
	source, _ := mapKey(strings.TrimSpace(cell(r.cells, ol.accountCol)))
	id, ok, err := b.ids.LookupRun(ctx, tx, source, "Account")
	if err != nil || !ok || len(ol.mirrorFields) == 0 {
		return out, nil, err
	}
	a, err := ops.Read(ctx, "Account", id, ol.mirrorFields...)
	if err != nil {
		return out, nil, err
	}
	cid, _ := a["PersonContactId"].(string)
	if cid == "" {
		return out, nil, nil
	}
	var warns []warning
	for j, col := range ol.mirrorColumns {
		raw := cell(r.cells, col.Index)
		expected, _, fault := bulk.CellToValue(col.Field, raw, "insert")
		if raw != "" && len(col.Field.ReferenceTo) > 0 {
			target, found, err := b.resolve(ctx, col.Field, raw)
			if err != nil {
				return out, nil, err
			}
			if found {
				expected = target
			}
		}
		if fault != nil || fmt.Sprint(expected) != fmt.Sprint(a[ol.mirrorFields[j+1]]) {
			warns = []warning{{codeDiffers, ""}}
			break
		}
	}
	out.Kind, out.Code, out.Fields = kindSkipped, codeMerged, nil
	return out, warns, b.ids.Bind(ctx, tx, key, "Contact", cid)
}
