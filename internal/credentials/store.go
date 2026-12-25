package credentials

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/credkeys"
	"salescompel/internal/recordid"
)

// The tables of D104-02 are written here, always inside a transaction that
// the caller opened and scoped to the tenant (salescompel.tenant_id), and
// every statement also names the tenant. A name matches as the unique indexes
// do: lower(name COLLATE "C"), A to Z only.

// Row id prefixes (assumed: no public source names a key prefix for these
// setup entities).
const (
	PrefixNamed     = "0XA"
	PrefixExternal  = "0pt"
	PrefixPrincipal = "0pu"
	PrefixSecret    = "0XS"
)

// byName matches the name column against $2.
const byName = `lower(name COLLATE "C")=lower($2::text COLLATE "C")`

// Lock takes the tenant's credential lock until tx ends. Deploy, delete,
// Setup and key rotation take it, and so does the conversion of rows stored
// before Plan 104 (metadeploy.ConvertStoredCredentials), after the revision
// lock as a deploy does, so they never interleave. Every write that changes
// a secret owner's kind or deletes an owner must take it: PutSecretChecked
// relies on it (D104-46).
func Lock(ctx context.Context, tx pgx.Tx, tenant string) error {
	_, err := tx.Exec(ctx, "select pg_advisory_xact_lock(35104,hashtext($1))", tenant)
	return err
}

// FoldName folds a credential or principal name as the tables' unique
// indexes do (A to Z only).
func FoldName(s string) string { return foldKey(s) }

// SaveResult says what a save did. Changed is true whenever the row, its
// headers, parameters, principals or secrets changed, and for a new row.
type SaveResult struct {
	ID               string
	Created, Changed bool
	ProtocolChanged  bool // ExternalCredential only
	// SecretsWritten counts the secrets sealed and stored.
	SecretsWritten int64
	// ClearSecrets: a NamedInput.SecretsByCaller save that would have
	// deleted the credential's secrets; the caller deletes them.
	ClearSecrets bool
}

// StoredExternal is an External Credential row with its principals.
type StoredExternal struct {
	ID, Name, Protocol string
	Principals         []StoredPrincipal
}

// StoredPrincipal is a principal row.
type StoredPrincipal struct{ ID, Name string }

// Principal finds a principal by name, in any case.
func (e *StoredExternal) Principal(name string) (StoredPrincipal, bool) {
	for _, p := range e.Principals {
		if foldKey(p.Name) == foldKey(name) {
			return p, true
		}
	}
	return StoredPrincipal{}, false
}

// LoadExternal returns the External Credential named name, or nil.
func LoadExternal(ctx context.Context, tx pgx.Tx, tenant, name string) (*StoredExternal, error) {
	e := &StoredExternal{}
	err := tx.QueryRow(ctx, `select id,name,protocol from sc_setup.external_credentials where tenant_id=$1 and `+byName, tenant, name).Scan(&e.ID, &e.Name, &e.Protocol)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, "select id,name from sc_setup.external_credential_principals where tenant_id=$1 and credential_id=$2 order by sequence_number,id", tenant, e.ID)
	if err != nil {
		return nil, err
	}
	e.Principals, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (StoredPrincipal, error) {
		var p StoredPrincipal
		err := r.Scan(&p.ID, &p.Name)
		return p, err
	})
	return e, err
}

// NamedExists reports a Named Credential row named name.
func NamedExists(ctx context.Context, tx pgx.Tx, tenant, name string) (bool, error) {
	var ok bool
	err := tx.QueryRow(ctx, `select exists(select from sc_setup.named_credentials where tenant_id=$1 and `+byName+`)`, tenant, name).Scan(&ok)
	return ok, err
}

// NamedUsing lists the Named Credentials that name the External Credential
// named external, sorted.
func NamedUsing(ctx context.Context, tx pgx.Tx, tenant, external string) ([]string, error) {
	rows, err := tx.Query(ctx, `select n.name from sc_setup.named_credentials n join sc_setup.external_credentials e on (e.tenant_id,e.id)=(n.tenant_id,n.external_credential_id)
 where n.tenant_id=$1 and lower(e.name COLLATE "C")=lower($2::text COLLATE "C") order by n.name COLLATE "C"`, tenant, external)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowTo[string])
}

func nullable(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// SaveExternal creates or replaces the External Credential ec. A kept row
// keeps its id; principals match by name, so a kept principal keeps its id,
// secrets and access, and a dropped one is deleted with them. A changed
// protocol clears every principal's secrets.
func SaveExternal(ctx context.Context, tx pgx.Tx, tenant string, ec *ExternalCredential) (SaveResult, error) {
	return saveExternal(ctx, tx, tenant, ec, true)
}

func saveExternal(ctx context.Context, tx pgx.Tx, tenant string, ec *ExternalCredential, clearSecrets bool) (SaveResult, error) {
	var r SaveResult
	var protocol string
	err := tx.QueryRow(ctx, `select id,protocol from sc_setup.external_credentials where tenant_id=$1 and `+byName+` for update`, tenant, ec.Name).Scan(&r.ID, &protocol)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		if r.ID, err = recordid.New(PrefixExternal); err != nil {
			return r, err
		}
		if _, err = tx.Exec(ctx, "insert into sc_setup.external_credentials(id,tenant_id,name,label,description,protocol) values($1,$2,$3,$4,$5,$6)",
			r.ID, tenant, ec.Name, ec.Label, nullable(ec.Description), ec.Protocol); err != nil {
			return r, err
		}
		r.Created = true
	case err != nil:
		return r, err
	default:
		tag, err := tx.Exec(ctx, `update sc_setup.external_credentials set name=$3,label=$4,description=$5,protocol=$6 where tenant_id=$1 and id=$2
 and (name,label,description,protocol) is distinct from ($3,$4,$5,$6)`, tenant, r.ID, ec.Name, ec.Label, nullable(ec.Description), ec.Protocol)
		if err != nil {
			return r, err
		}
		r.Changed = tag.RowsAffected() > 0
		if protocol != ec.Protocol {
			r.ProtocolChanged = true
			if clearSecrets {
				if _, err = DeletePrincipalSecrets(ctx, tx, tenant, r.ID); err != nil {
					return r, err
				}
			}
		}
	}
	changed, err := replaceParameters(ctx, tx, tenant, r.ID, ec.Parameters)
	if err != nil {
		return r, err
	}
	r.Changed = r.Changed || changed
	if changed, err = syncPrincipals(ctx, tx, tenant, r.ID, ec.Principals); err != nil {
		return r, err
	}
	r.Changed = r.Changed || changed
	return r, finishSave(ctx, tx, "external_credentials", tenant, &r)
}

// finishSave bumps the revision of a kept row that changed; a new row is
// changed and starts at revision 1.
func finishSave(ctx context.Context, tx pgx.Tx, table, tenant string, r *SaveResult) error {
	if r.Created {
		r.Changed = true
		return nil
	}
	if !r.Changed {
		return nil
	}
	_, err := tx.Exec(ctx, "update sc_setup."+table+" set revision=revision+1 where tenant_id=$1 and id=$2", tenant, r.ID)
	return err
}

type paramRow struct {
	typ, name, value string
	seq              *int
}

func replaceParameters(ctx context.Context, tx pgx.Tx, tenant, id string, params []Parameter) (bool, error) {
	rows, err := tx.Query(ctx, "select type,name,value,sequence_number from sc_setup.external_credential_parameters where tenant_id=$1 and credential_id=$2", tenant, id)
	if err != nil {
		return false, err
	}
	old, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (paramRow, error) {
		var p paramRow
		err := r.Scan(&p.typ, &p.name, &p.value, &p.seq)
		return p, err
	})
	if err != nil {
		return false, err
	}
	want := make([]paramRow, len(params))
	for i, p := range params {
		want[i] = paramRow{p.Type, p.Name, p.Value, p.Sequence}
	}
	if sameParams(old, want) {
		return false, nil
	}
	if _, err = tx.Exec(ctx, "delete from sc_setup.external_credential_parameters where tenant_id=$1 and credential_id=$2", tenant, id); err != nil {
		return false, err
	}
	for _, p := range want {
		if _, err = tx.Exec(ctx, "insert into sc_setup.external_credential_parameters(tenant_id,credential_id,type,name,value,sequence_number) values($1,$2,$3,$4,$5,$6)",
			tenant, id, p.typ, p.name, p.value, p.seq); err != nil {
			return false, err
		}
	}
	return true, nil
}

func sameParams(old, want []paramRow) bool {
	if len(old) != len(want) {
		return false
	}
	byKey := make(map[string]paramRow, len(old))
	for _, p := range old {
		byKey[p.typ+"\x00"+foldKey(p.name)] = p
	}
	for _, p := range want {
		o, ok := byKey[p.typ+"\x00"+foldKey(p.name)]
		if !ok || o.name != p.name || o.value != p.value || (o.seq == nil) != (p.seq == nil) || (o.seq != nil && *o.seq != *p.seq) {
			return false
		}
	}
	return true
}

type principalRow struct {
	id, name string
	seq      int
	set      *string
}

func syncPrincipals(ctx context.Context, tx pgx.Tx, tenant, id string, principals []Principal) (bool, error) {
	rows, err := tx.Query(ctx, "select id,name,sequence_number,permission_set_name from sc_setup.external_credential_principals where tenant_id=$1 and credential_id=$2", tenant, id)
	if err != nil {
		return false, err
	}
	old, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (principalRow, error) {
		var p principalRow
		err := r.Scan(&p.id, &p.name, &p.seq, &p.set)
		return p, err
	})
	if err != nil {
		return false, err
	}
	wanted := make(map[string]bool, len(principals))
	for _, p := range principals {
		wanted[foldKey(p.Name)] = true
	}
	changed := false
	byKey := make(map[string]principalRow, len(old))
	for _, o := range old {
		if wanted[foldKey(o.name)] {
			byKey[foldKey(o.name)] = o
			continue
		}
		// The cascade removes its secrets and access rows.
		if _, err = tx.Exec(ctx, "delete from sc_setup.external_credential_principals where tenant_id=$1 and id=$2", tenant, o.id); err != nil {
			return false, err
		}
		changed = true
	}
	for _, p := range principals {
		if o, ok := byKey[foldKey(p.Name)]; ok {
			tag, err := tx.Exec(ctx, `update sc_setup.external_credential_principals set name=$3,sequence_number=$4,permission_set_name=$5 where tenant_id=$1 and id=$2
 and (name,sequence_number,permission_set_name) is distinct from ($3,$4,$5)`, tenant, o.id, p.Name, p.Sequence, nullable(p.PermissionSet))
			if err != nil {
				return false, err
			}
			changed = changed || tag.RowsAffected() > 0
			continue
		}
		pid, err := recordid.New(PrefixPrincipal)
		if err != nil {
			return false, err
		}
		if _, err = tx.Exec(ctx, "insert into sc_setup.external_credential_principals(id,tenant_id,credential_id,name,sequence_number,permission_set_name) values($1,$2,$3,$4,$5,$6)",
			pid, tenant, id, p.Name, p.Sequence, nullable(p.PermissionSet)); err != nil {
			return false, err
		}
		changed = true
	}
	return changed, nil
}

// NamedInput is what SaveNamed writes.
type NamedInput struct {
	Tenant, User string
	Credential   *NamedCredential
	// ExternalID is the row id of a SecuredEndpoint's External Credential.
	ExternalID string
	// Secrets are the secrets Parse found; Keys seals them.
	Secrets []Secret
	Keys    *credkeys.Ring
	// SecretsByCaller (Setup): no secret is written or deleted here; see
	// SaveResult.ClearSecrets.
	SecretsByCaller bool
}

// SaveNamed creates or replaces a Named Credential. A Legacy one without a
// password keeps its stored secret; one whose protocol is not Password, or a
// SecuredEndpoint, loses its secrets. With secrets to seal and no keys it
// returns credkeys.ErrNoKey before it writes anything.
func SaveNamed(ctx context.Context, tx pgx.Tx, in NamedInput) (SaveResult, error) {
	var r SaveResult
	nc := in.Credential
	if len(in.Secrets) > 0 && in.SecretsByCaller {
		return r, errors.New("a Setup save carries no secrets")
	}
	if len(in.Secrets) > 0 && in.Keys == nil {
		return r, credkeys.ErrNoKey
	}
	namespaces := nc.Namespaces
	if namespaces == nil {
		namespaces = map[string]string{}
	}
	var external, principalType, protocol, username any
	if nc.Kind == Legacy {
		principalType, protocol, username = nc.PrincipalType, nc.Protocol, nullable(nc.Username)
	} else {
		if in.ExternalID == "" {
			return r, errors.New("a SecuredEndpoint Named Credential needs its External Credential")
		}
		external = in.ExternalID
	}
	values := []any{nc.Name, nc.Label, nullable(nc.Description), nc.Kind, nc.CalloutStatus, nc.GenerateAuthorizationHeader,
		nc.AllowMergeFieldsInHeader, nc.AllowMergeFieldsInBody, nullable(nc.URL), external, principalType, protocol, username, namespaces}
	err := tx.QueryRow(ctx, `select id from sc_setup.named_credentials where tenant_id=$1 and `+byName+` for update`, in.Tenant, nc.Name).Scan(&r.ID)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		if r.ID, err = recordid.New(PrefixNamed); err != nil {
			return r, err
		}
		if _, err = tx.Exec(ctx, `insert into sc_setup.named_credentials(id,tenant_id,name,label,description,kind,callout_status,generate_authorization_header,
 allow_merge_fields_in_header,allow_merge_fields_in_body,url,external_credential_id,principal_type,protocol,username,namespaces)
 values($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16::jsonb)`, append([]any{r.ID, in.Tenant}, values...)...); err != nil {
			return r, err
		}
		r.Created = true
	case err != nil:
		return r, err
	default:
		tag, err := tx.Exec(ctx, `update sc_setup.named_credentials set name=$3,label=$4,description=$5,kind=$6,callout_status=$7,generate_authorization_header=$8,
 allow_merge_fields_in_header=$9,allow_merge_fields_in_body=$10,url=$11,external_credential_id=$12,principal_type=$13,protocol=$14,username=$15,namespaces=$16::jsonb
 where tenant_id=$1 and id=$2 and (name,label,description,kind,callout_status,generate_authorization_header,allow_merge_fields_in_header,allow_merge_fields_in_body,
 url,external_credential_id,principal_type,protocol,username,namespaces) is distinct from ($3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16::jsonb)`,
			append([]any{in.Tenant, r.ID}, values...)...)
		if err != nil {
			return r, err
		}
		r.Changed = tag.RowsAffected() > 0
	}
	changed, err := replaceHeaders(ctx, tx, in.Tenant, r.ID, nc.Headers)
	if err != nil {
		return r, err
	}
	r.Changed = r.Changed || changed
	if (nc.Kind != Legacy || nc.Protocol != "Password") && in.SecretsByCaller {
		r.ClearSecrets = true
	} else if nc.Kind != Legacy || nc.Protocol != "Password" {
		cleared, err := DeleteSecrets(ctx, tx, in.Tenant, credkeys.OwnerNamedCredential, r.ID)
		if err != nil {
			return r, err
		}
		r.Changed = r.Changed || cleared > 0
	} else {
		for _, s := range in.Secrets {
			owner := credkeys.Owner{Tenant: in.Tenant, Kind: credkeys.OwnerNamedCredential, ID: r.ID, Name: s.Name}
			written, err := PutSecret(ctx, tx, in.Keys, owner, in.User, []byte(s.Value))
			if err != nil {
				return r, err
			}
			if written {
				r.SecretsWritten++
			}
		}
		r.Changed = r.Changed || r.SecretsWritten > 0
	}
	return r, finishSave(ctx, tx, "named_credentials", in.Tenant, &r)
}

type headerRow struct {
	name, value string
	seq         int
}

func replaceHeaders(ctx context.Context, tx pgx.Tx, tenant, id string, headers []Header) (bool, error) {
	rows, err := tx.Query(ctx, "select name,value,sequence_number from sc_setup.named_credential_headers where tenant_id=$1 and credential_id=$2", tenant, id)
	if err != nil {
		return false, err
	}
	old, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (headerRow, error) {
		var h headerRow
		err := r.Scan(&h.name, &h.value, &h.seq)
		return h, err
	})
	if err != nil {
		return false, err
	}
	same := len(old) == len(headers)
	byKey := make(map[string]headerRow, len(old))
	for _, h := range old {
		byKey[foldKey(h.name)] = h
	}
	for _, h := range headers {
		o, ok := byKey[foldKey(h.Name)]
		same = same && ok && o == headerRow{h.Name, h.Value, h.Sequence}
	}
	if same {
		return false, nil
	}
	if _, err = tx.Exec(ctx, "delete from sc_setup.named_credential_headers where tenant_id=$1 and credential_id=$2", tenant, id); err != nil {
		return false, err
	}
	for _, h := range headers {
		if _, err = tx.Exec(ctx, "insert into sc_setup.named_credential_headers(tenant_id,credential_id,name,value,sequence_number) values($1,$2,$3,$4,$5)",
			tenant, id, h.Name, h.Value, h.Sequence); err != nil {
			return false, err
		}
	}
	return true, nil
}

// DeleteNamed deletes the Named Credential named name; its headers and
// secrets go with it.
func DeleteNamed(ctx context.Context, tx pgx.Tx, tenant, name string) (bool, error) {
	tag, err := tx.Exec(ctx, `delete from sc_setup.named_credentials where tenant_id=$1 and `+byName, tenant, name)
	return tag.RowsAffected() > 0, err
}

// DeleteExternal deletes the External Credential named name; its
// parameters, principals, their secrets and access rows go with it. A Named
// Credential that still names it makes the delete fail (ON DELETE RESTRICT).
func DeleteExternal(ctx context.Context, tx pgx.Tx, tenant, name string) (bool, error) {
	tag, err := tx.Exec(ctx, `delete from sc_setup.external_credentials where tenant_id=$1 and `+byName, tenant, name)
	return tag.RowsAffected() > 0, err
}

// PrincipalID returns the id of the principal of the External Credential
// named external.
func PrincipalID(ctx context.Context, tx pgx.Tx, tenant, external, principal string) (string, bool, error) {
	var id string
	err := tx.QueryRow(ctx, `select p.id from sc_setup.external_credential_principals p join sc_setup.external_credentials e on (e.tenant_id,e.id)=(p.tenant_id,p.credential_id)
 where p.tenant_id=$1 and lower(e.name COLLATE "C")=lower($2::text COLLATE "C") and lower(p.name COLLATE "C")=lower($3::text COLLATE "C")`, tenant, external, principal).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	return id, err == nil, err
}

// SetPrincipalAccess grants (enabled) or revokes the principal for the
// permission set (a profile's own set for a profile). It reports a change.
func SetPrincipalAccess(ctx context.Context, tx pgx.Tx, tenant, principalID, permissionSetID string, enabled bool) (bool, error) {
	query := "insert into sc_setup.external_credential_principal_access(tenant_id,principal_id,permission_set_id) values($1,$2,$3) on conflict do nothing"
	if !enabled {
		query = "delete from sc_setup.external_credential_principal_access where tenant_id=$1 and principal_id=$2 and permission_set_id=$3"
	}
	tag, err := tx.Exec(ctx, query, tenant, principalID, permissionSetID)
	return tag.RowsAffected() > 0, err
}
