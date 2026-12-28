package platform

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"salescompel/internal/callout"
	"salescompel/internal/credentials"
	"salescompel/internal/credkeys"
)

// errCalloutRead hides a database error of the callout source: its text is
// never passed on.
var errCalloutRead = errors.New("callout credential could not be read")

// calloutSource loads a callout's credential (Plan 104 Task 13). It reads
// the credential rows, headers, parameters and the user's principal in one
// read-only transaction of the records login, then the owner's secrets in
// one transaction of the identity login (D104-07). Both end before Load
// returns, so no transaction is open during the network call. The records
// read runs on the Store's small callout pool, not its main pool.
type calloutSource struct{ s *Store }

var _ callout.Source = calloutSource{}

// Load implements callout.Source.
func (c calloutSource) Load(ctx context.Context, tenant, user, credential string) (*callout.Loaded, error) {
	s := c.s
	if s == nil || tenant == "" {
		return nil, errors.New("tenant required")
	}
	// A small pool of its own, never the request's (spec "Running an action"
	// 3): a callout is loaded while a segment's records connection is given
	// back.
	side, err := s.calloutSide(ctx)
	if err != nil {
		return nil, errCalloutRead
	}
	var ld *callout.Loaded
	// Its own read-only, tenant-scoped transaction rather than s.within or a
	// request's (s.tx): a callout runs after the request's work is committed,
	// and s.within needs a resolved Principal and loads the catalog, which a
	// credential read doesn't use. Repeatable read makes the credential,
	// header, parameter and principal reads one snapshot, so a Setup save
	// between them can't mix two versions.
	err = pgx.BeginTxFunc(ctx, side.pool, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "select set_config('salescompel.tenant_id',$1,true)", tenant); err != nil {
			return err
		}
		var err error
		ld, err = readCallout(ctx, tx, tenant, user, credential)
		return err
	})
	if err != nil {
		return nil, errCalloutRead
	}
	if ld == nil {
		return nil, nil
	}
	if ld.Named.CalloutStatus != "Enabled" {
		// A credential that cannot run: Do refuses it, so no secret is read.
		return ld, nil
	}
	kind, owner := credkeys.OwnerNamedCredential, ld.Named.ID
	switch {
	case ld.Named.Kind == credentials.Legacy:
	case ld.Principal != nil:
		kind, owner = credkeys.OwnerPrincipal, ld.Principal.ID
	default:
		// No principal: Do refuses the callout; no secret is read.
		return ld, nil
	}
	err = s.identityWithin(ctx, tenant, func(tx pgx.Tx) error {
		opened, err := credentials.OpenSecrets(ctx, tx, s.keys, kind, tenant, owner)
		if err != nil {
			return err
		}
		ld.Secrets = make([]callout.OpenSecret, len(opened))
		for i, o := range opened {
			// The value is shared, not copied, so Loaded.Clear zeroes it.
			ld.Secrets[i] = callout.OpenSecret{ID: o.ID, Name: o.Name, ChangedAt: o.ChangedAt, Value: o.Value}
		}
		return nil
	})
	if err != nil {
		ld.Clear()
		// OpenSecrets and identityWithin return fixed texts (a missing key
		// names the variable, a database error only its SQLSTATE); a
		// transaction error is replaced.
		var known bool
		for _, e := range []error{credkeys.ErrNoKey, credkeys.ErrUnknownKey, credkeys.ErrOpen, credkeys.ErrOwner, errNoIdentityPool} {
			known = known || errors.Is(err, e)
		}
		if known {
			return nil, err
		}
		return nil, errCalloutRead
	}
	return ld, nil
}

// readCallout reads the Named Credential named credential, its headers, its
// External Credential with its parameters, and the principal user may use,
// or nil when there is no such Named Credential.
func readCallout(ctx context.Context, tx pgx.Tx, tenant, user, credential string) (*callout.Loaded, error) {
	ld := &callout.Loaded{}
	nc := &ld.Named
	var external string
	err := tx.QueryRow(ctx, `select id,name,kind,callout_status,coalesce(url,''),generate_authorization_header,allow_merge_fields_in_header,
 allow_merge_fields_in_body,coalesce(principal_type,''),coalesce(protocol,''),coalesce(username,''),revision,coalesce(external_credential_id,'')
 from sc_setup.named_credentials where tenant_id=$1 and lower(name COLLATE "C")=lower($2::text COLLATE "C")`, tenant, credential).Scan(
		&nc.ID, &nc.Name, &nc.Kind, &nc.CalloutStatus, &nc.URL, &nc.GenerateAuthorizationHeader, &nc.AllowMergeFieldsInHeader,
		&nc.AllowMergeFieldsInBody, &nc.PrincipalType, &nc.Protocol, &nc.Username, &nc.Revision, &external)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `select name,value,sequence_number from sc_setup.named_credential_headers where tenant_id=$1 and credential_id=$2
 order by sequence_number,name COLLATE "C"`, tenant, nc.ID)
	if err != nil {
		return nil, err
	}
	if nc.Headers, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (callout.Header, error) {
		var h callout.Header
		err := r.Scan(&h.Name, &h.Value, &h.Sequence)
		return h, err
	}); err != nil {
		return nil, err
	}
	if nc.Kind != credentials.SecuredEndpoint || external == "" {
		return ld, nil
	}
	ec := &callout.ExternalCredential{}
	if err = tx.QueryRow(ctx, "select id,name,protocol,revision from sc_setup.external_credentials where tenant_id=$1 and id=$2",
		tenant, external).Scan(&ec.ID, &ec.Name, &ec.Protocol, &ec.Revision); err != nil {
		return nil, err
	}
	rows, err = tx.Query(ctx, `select type,name,value,coalesce(sequence_number,0) from sc_setup.external_credential_parameters
 where tenant_id=$1 and credential_id=$2 order by type COLLATE "C",sequence_number nulls last,name COLLATE "C"`, tenant, ec.ID)
	if err != nil {
		return nil, err
	}
	if ec.Parameters, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (callout.Parameter, error) {
		var p callout.Parameter
		err := r.Scan(&p.Type, &p.Name, &p.Value, &p.Sequence)
		return p, err
	}); err != nil {
		return nil, err
	}
	ld.External = ec
	// UserPrincipal counts an access row on the profile's own permission
	// set as a grant (D104-21), and an inactive user may use none.
	p, found, err := credentials.UserPrincipal(ctx, tx, tenant, user, ec.Name)
	if err != nil {
		return nil, err
	}
	if found {
		ld.Principal = &callout.Principal{ID: p.ID, Name: p.Name}
	}
	return ld, nil
}
