package credentials

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// NamedRow is a Named Credential as Setup shows it: its row id, revision
// and model (headers and namespaces included).
type NamedRow struct {
	ID       string
	Revision int64
	NamedCredential
}

// PrincipalRow is a principal row as Setup shows it.
type PrincipalRow struct {
	ID, Name      string
	Sequence      int
	PermissionSet string
}

// ExternalRow is an External Credential as Setup shows it: row id,
// revision, model fields, parameters, principals with ids, and the Named
// Credentials that use it (sorted).
type ExternalRow struct {
	ID                                 string
	Revision                           int64
	Name, Label, Description, Protocol string
	Parameters                         []Parameter
	Principals                         []PrincipalRow
	UsedBy                             []string
}

// Principal finds a principal by name, in any case.
func (e *ExternalRow) Principal(name string) (PrincipalRow, bool) {
	for _, p := range e.Principals {
		if foldKey(p.Name) == foldKey(name) {
			return p, true
		}
	}
	return PrincipalRow{}, false
}

// ListNamed returns the Named Credential named name, or every one when
// name is empty, ordered by name (case folded, then as stored).
func ListNamed(ctx context.Context, tx pgx.Tx, tenant, name string) ([]NamedRow, error) {
	rows, err := tx.Query(ctx, `select n.id,n.revision,n.name,n.label,coalesce(n.description,''),n.kind,n.callout_status,n.generate_authorization_header,
 n.allow_merge_fields_in_header,n.allow_merge_fields_in_body,coalesce(n.url,''),coalesce(e.name,''),coalesce(n.principal_type,''),
 coalesce(n.protocol,''),coalesce(n.username,''),n.namespaces
 from sc_setup.named_credentials n left join sc_setup.external_credentials e on (e.tenant_id,e.id)=(n.tenant_id,n.external_credential_id)
 where n.tenant_id=$1 and ($2::text='' or lower(n.name COLLATE "C")=lower($2::text COLLATE "C"))
 order by lower(n.name COLLATE "C"),n.name COLLATE "C"`, tenant, name)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (NamedRow, error) {
		var n NamedRow
		err := r.Scan(&n.ID, &n.Revision, &n.Name, &n.Label, &n.Description, &n.Kind, &n.CalloutStatus, &n.GenerateAuthorizationHeader,
			&n.AllowMergeFieldsInHeader, &n.AllowMergeFieldsInBody, &n.URL, &n.ExternalCredential, &n.PrincipalType, &n.Protocol, &n.Username, &n.Namespaces)
		return n, err
	})
	if err != nil || len(out) == 0 {
		return out, err
	}
	index := map[string]int{}
	ids := make([]string, len(out))
	for i, n := range out {
		index[n.ID], ids[i] = i, n.ID
	}
	err = scanInto(ctx, tx, tenant, ids, `select credential_id,name,value,sequence_number from sc_setup.named_credential_headers
 where tenant_id=$1 and credential_id=any($2) order by sequence_number,name COLLATE "C"`, func(r pgx.Rows) error {
		var id string
		var h Header
		if err := r.Scan(&id, &h.Name, &h.Value, &h.Sequence); err != nil {
			return err
		}
		n := &out[index[id]]
		n.Headers = append(n.Headers, h)
		return nil
	})
	return out, err
}

// ListExternal returns the External Credential named name, or every one
// when name is empty, ordered by name (case folded, then as stored).
func ListExternal(ctx context.Context, tx pgx.Tx, tenant, name string) ([]ExternalRow, error) {
	rows, err := tx.Query(ctx, `select id,revision,name,label,coalesce(description,''),protocol from sc_setup.external_credentials
 where tenant_id=$1 and ($2::text='' or lower(name COLLATE "C")=lower($2::text COLLATE "C"))
 order by lower(name COLLATE "C"),name COLLATE "C"`, tenant, name)
	if err != nil {
		return nil, err
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (ExternalRow, error) {
		var e ExternalRow
		err := r.Scan(&e.ID, &e.Revision, &e.Name, &e.Label, &e.Description, &e.Protocol)
		return e, err
	})
	if err != nil || len(out) == 0 {
		return out, err
	}
	index := map[string]int{}
	ids := make([]string, len(out))
	for i, e := range out {
		index[e.ID], ids[i] = i, e.ID
	}
	if err := scanInto(ctx, tx, tenant, ids, `select credential_id,type,name,value,sequence_number from sc_setup.external_credential_parameters
 where tenant_id=$1 and credential_id=any($2) order by type COLLATE "C",sequence_number nulls last,name COLLATE "C"`, func(r pgx.Rows) error {
		var id string
		var p Parameter
		if err := r.Scan(&id, &p.Type, &p.Name, &p.Value, &p.Sequence); err != nil {
			return err
		}
		e := &out[index[id]]
		e.Parameters = append(e.Parameters, p)
		return nil
	}); err != nil {
		return nil, err
	}
	if err := scanInto(ctx, tx, tenant, ids, `select credential_id,id,name,sequence_number,coalesce(permission_set_name,'') from sc_setup.external_credential_principals
 where tenant_id=$1 and credential_id=any($2) order by sequence_number,name COLLATE "C"`, func(r pgx.Rows) error {
		var id string
		var p PrincipalRow
		if err := r.Scan(&id, &p.ID, &p.Name, &p.Sequence, &p.PermissionSet); err != nil {
			return err
		}
		e := &out[index[id]]
		e.Principals = append(e.Principals, p)
		return nil
	}); err != nil {
		return nil, err
	}
	// The same order as NamedUsing.
	err = scanInto(ctx, tx, tenant, ids, `select external_credential_id,name from sc_setup.named_credentials
 where tenant_id=$1 and external_credential_id=any($2) order by name COLLATE "C"`, func(r pgx.Rows) error {
		var id, named string
		if err := r.Scan(&id, &named); err != nil {
			return err
		}
		e := &out[index[id]]
		e.UsedBy = append(e.UsedBy, named)
		return nil
	})
	return out, err
}

// scanInto runs query with the tenant and ids and calls scan for each row.
func scanInto(ctx context.Context, tx pgx.Tx, tenant string, ids []string, query string, scan func(pgx.Rows) error) error {
	rows, err := tx.Query(ctx, query, tenant, ids)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := scan(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}
