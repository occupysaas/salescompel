package credentials

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/mdapi"
)

// ReadNamed returns the Named Credential named name as its tables hold it,
// for retrieve (D104-25), or nil. It reads no secret: a Legacy one's
// password is in credential_secrets only.
func ReadNamed(ctx context.Context, tx pgx.Tx, tenant, name string) (*NamedCredential, error) {
	nc := &NamedCredential{}
	var id string
	err := tx.QueryRow(ctx, `select n.id,n.name,n.label,coalesce(n.description,''),n.kind,n.callout_status,n.generate_authorization_header,
 n.allow_merge_fields_in_header,n.allow_merge_fields_in_body,coalesce(n.url,''),coalesce(e.name,''),coalesce(n.principal_type,''),
 coalesce(n.protocol,''),coalesce(n.username,''),n.namespaces
 from sc_setup.named_credentials n left join sc_setup.external_credentials e on (e.tenant_id,e.id)=(n.tenant_id,n.external_credential_id)
 where n.tenant_id=$1 and lower(n.name COLLATE "C")=lower($2::text COLLATE "C")`, tenant, name).Scan(
		&id, &nc.Name, &nc.Label, &nc.Description, &nc.Kind, &nc.CalloutStatus, &nc.GenerateAuthorizationHeader,
		&nc.AllowMergeFieldsInHeader, &nc.AllowMergeFieldsInBody, &nc.URL, &nc.ExternalCredential, &nc.PrincipalType,
		&nc.Protocol, &nc.Username, &nc.Namespaces)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `select name,value,sequence_number from sc_setup.named_credential_headers where tenant_id=$1 and credential_id=$2
 order by sequence_number,name COLLATE "C"`, tenant, id)
	if err != nil {
		return nil, err
	}
	nc.Headers, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Header, error) {
		var h Header
		err := r.Scan(&h.Name, &h.Value, &h.Sequence)
		return h, err
	})
	return nc, err
}

// ReadExternal returns the External Credential named name as its tables
// hold it, for retrieve, or nil. Principals' secrets are not read.
func ReadExternal(ctx context.Context, tx pgx.Tx, tenant, name string) (*ExternalCredential, error) {
	ec := &ExternalCredential{}
	var id string
	err := tx.QueryRow(ctx, `select id,name,label,coalesce(description,''),protocol from sc_setup.external_credentials where tenant_id=$1 and `+byName,
		tenant, name).Scan(&id, &ec.Name, &ec.Label, &ec.Description, &ec.Protocol)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `select type,name,value,sequence_number from sc_setup.external_credential_parameters where tenant_id=$1 and credential_id=$2
 order by type COLLATE "C",sequence_number nulls last,name COLLATE "C"`, tenant, id)
	if err != nil {
		return nil, err
	}
	if ec.Parameters, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Parameter, error) {
		var p Parameter
		err := r.Scan(&p.Type, &p.Name, &p.Value, &p.Sequence)
		return p, err
	}); err != nil {
		return nil, err
	}
	rows, err = tx.Query(ctx, `select name,sequence_number,coalesce(permission_set_name,'') from sc_setup.external_credential_principals
 where tenant_id=$1 and credential_id=$2 order by sequence_number,name COLLATE "C"`, tenant, id)
	if err != nil {
		return nil, err
	}
	ec.Principals, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (Principal, error) {
		var p Principal
		err := r.Scan(&p.Name, &p.Sequence, &p.PermissionSet)
		return p, err
	})
	return ec, err
}

// secretWords mark an element or attribute name that may carry a secret:
// the legacy password and the legacy token and secret fields. A deploy
// refuses such a name outside the model (checkKept), and retrieve and the
// dry run strip it from bytes stored before Plan 104 (Redacted).
var secretWords = []string{"password", "token", "secret"}

func secretName(name string) bool {
	lower := foldKey(name)
	return slices.ContainsFunc(secretWords, func(w string) bool { return strings.Contains(lower, w) })
}

// WithoutSecrets returns a copy of n without the elements and attributes
// whose name holds password, token or secret in any ASCII case, at any
// depth (D104-25). Retrieve uses it on a credential built from its tables;
// stored or sent bytes go through Redacted, which also strips URL secrets.
// n is not changed.
func WithoutSecrets(n *mdapi.Node) *mdapi.Node {
	if n == nil {
		return nil
	}
	out := &mdapi.Node{Name: n.Name, Text: n.Text, Line: n.Line, Col: n.Col}
	for _, a := range n.Attr {
		if !secretName(a.Name.Local) {
			out.Attr = append(out.Attr, a)
		}
	}
	for _, c := range n.Children {
		if !secretName(c.Name) {
			out.Children = append(out.Children, WithoutSecrets(c))
		}
	}
	return out
}
