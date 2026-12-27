package extsvc

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/openapi"
)

// Summary is a registration as the Setup list shows it, with the count of its
// operations and of the active ones. It holds neither document.
type Summary struct {
	Name, Label, Description, NamedCredential string
	Status, ProviderType                      string
	SystemVersion                             int
	SourceVersion, SourceFormat               string
	Operations, ActiveOperations              int
}

// List returns every registration of the tenant, ordered by name ignoring
// case and then by name. It reads no document and no source.
func List(ctx context.Context, tx pgx.Tx, tenant string) ([]Summary, error) {
	rows, err := tx.Query(ctx, `select r.name,r.label,coalesce(r.description,''),coalesce(r.named_credential,''),r.status,r.provider_type,
 r.system_version,r.source_version,r.source_format,coalesce(o.total,0)::int,coalesce(o.active,0)::int
 from sc_setup.external_service_registrations r
 left join (select registration_id,count(*) as total,count(*) filter (where active) as active
  from sc_setup.external_service_operations where tenant_id=$1 group by registration_id) o on o.registration_id=r.id
 where r.tenant_id=$1 order by lower(r.name COLLATE "C"),r.name COLLATE "C"`, tenant)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, func(r pgx.CollectableRow) (Summary, error) {
		var s Summary
		err := r.Scan(&s.Name, &s.Label, &s.Description, &s.NamedCredential, &s.Status, &s.ProviderType,
			&s.SystemVersion, &s.SourceVersion, &s.SourceFormat, &s.Operations, &s.ActiveOperations)
		return s, err
	})
}

// LoadNotes returns the conversion notes and warnings stored with the
// registration id, as Store wrote them: an entry marked as a warning is a
// warning, any other a note. A row that is gone has none.
func LoadNotes(ctx context.Context, tx pgx.Tx, tenant, id string) (notes, warnings []openapi.Note, err error) {
	var rows []noteRow
	err = tx.QueryRow(ctx, `select notes from sc_setup.external_service_registrations where tenant_id=$1 and id=$2`, tenant, id).Scan(&rows)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	for _, r := range rows {
		n := openapi.Note{Code: r.Code, Pointer: r.Pointer, Text: r.Text}
		if r.Warning {
			warnings = append(warnings, n)
		} else {
			notes = append(notes, n)
		}
	}
	return notes, warnings, nil
}
