package metadeploy

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"salescompel/internal/contract"
	"salescompel/internal/credentials"
	"salescompel/internal/credkeys"
	"salescompel/internal/mdapi"
)

// Named and External Credentials (Plan 104, D104-02 to D104-09) live in their
// own tables. Validate parses and decides; the step only writes. A secret
// (a legacy password) is sealed in the step and written to
// credential_secrets; nothing of the file but the stripped node Parse
// returns is ever stored, and never as a metadata component.

// accessTag is the permission set and profile entry for principal access
// (D104-08).
const accessTag = "externalCredentialPrincipalAccesses"

func credentialType(kind string) bool {
	return kind == "NamedCredential" || kind == "ExternalCredential"
}

// lockCredentials takes the tenant's credential lock when an operation
// writes credential or principal access rows, or an External Service
// registration, which names a Named Credential that a Setup delete (under
// the same lock) refuses to remove while a registration names it. The steps
// take it again, which is harmless.
func lockCredentials(ctx context.Context, tx pgx.Tx, tenant string, ops []operation) error {
	for _, op := range ops {
		access := (op.c.Type == "PermissionSet" || op.c.Type == "Profile") && op.c.Node != nil && op.c.Node.Child(accessTag) != nil
		if credentialType(op.c.Type) || access || op.c.Type == externalServiceType {
			return credentials.Lock(ctx, tx, tenant)
		}
	}
	return nil
}

// namedRef is a Named Credential this deploy validates: its name and the
// folded name of its External Credential ("" for a Legacy one).
type namedRef struct{ name, external string }

// credentialState is what validate knows of the deploy's credentials: the
// keys, the External and Named Credentials it validated and the ones it
// deleted so far. Maps are keyed by folded name.
type credentialState struct {
	keys            *credkeys.Ring
	external        map[string]*credentials.ExternalCredential
	named           map[string]namedRef
	deletedNamed    map[string]bool
	deletedExternal map[string]bool

	// warnings are left by permission entries for the component being
	// validated; validate turns them into Warning messages.
	warnings []string
}

func (s *Snapshot) credState() *credentialState {
	if s.creds == nil {
		s.creds = &credentialState{}
	}
	st := s.creds
	if st.external == nil {
		st.external = map[string]*credentials.ExternalCredential{}
		st.named = map[string]namedRef{}
		st.deletedNamed = map[string]bool{}
		st.deletedExternal = map[string]bool{}
	}
	return st
}

// credentialWarnings adds the warnings permission entries left while c was
// validated, unless c failed.
func (s *Snapshot) credentialWarnings(c mdapi.Component, ms []mdapi.DeployMessage) []mdapi.DeployMessage {
	if s.creds == nil || len(s.creds.warnings) == 0 {
		return ms
	}
	texts := s.creds.warnings
	s.creds.warnings = nil
	if slices.ContainsFunc(ms, func(m mdapi.DeployMessage) bool { return !m.Success }) {
		return ms
	}
	for _, t := range texts {
		ms = append(ms, warning(c, t))
	}
	return ms
}

func refusalText(err error) string {
	var r *credentials.Refusal
	if errors.As(err, &r) {
		return r.Message
	}
	return "Invalid credential metadata"
}

func noKey() error {
	return contract.Invalid("FIELD_INTEGRITY_EXCEPTION", credkeys.ErrNoKey.Error())
}

// credentialFailure turns a refusal of the store into the component's
// failure; other errors fail the deploy.
func credentialFailure(err error) error {
	switch {
	case errors.Is(err, credkeys.ErrNoKey):
		return noKey()
	case errors.Is(err, credentials.ErrSecretOwner):
		return contract.Invalid("FIELD_INTEGRITY_EXCEPTION", err.Error())
	}
	return err
}

// remainderText is the stripped node as stored, or "" when it holds nothing.
// The parser refuses a secret name or a URL secret in an element it keeps
// there (checkKept); credentials.Redacted is a second line, so no URL
// secret is stored in a remainder.
func remainderText(stripped *mdapi.Node) string {
	if stripped == nil || len(stripped.Children) == 0 && len(stripped.Attr) == 0 {
		return ""
	}
	return string(credentials.Redacted(stripped).Marshal())
}

// externalKnown reports an External Credential this deploy validated, or one
// in the table that it has not deleted.
func (st *credentialState) externalKnown(ctx context.Context, s *Snapshot, name string) (bool, error) {
	key := credentials.FoldName(name)
	if st.external[key] != nil {
		return true, nil
	}
	if st.deletedExternal[key] {
		return false, nil
	}
	e, err := credentials.LoadExternal(ctx, s.Tx, s.Tenant, name)
	return e != nil, err
}

func namedCredential(ctx context.Context, s *Snapshot, c mdapi.Component) ([]mdapi.DeployMessage, *Step) {
	nc, secrets, stripped, err := credentials.ParseNamedCredential(c.FullName, c.Node)
	if err != nil {
		return failure(c, refusalText(err))
	}
	st := s.credState()
	if nc.Kind == credentials.SecuredEndpoint {
		ok, err := st.externalKnown(ctx, s, nc.ExternalCredential)
		if err != nil {
			return failure(c, err.Error())
		}
		if !ok {
			return failure(c, missing("externalCredential", "ExternalCredential", nc.ExternalCredential).Error())
		}
	}
	key := credentials.FoldName(nc.Name)
	st.named[key] = namedRef{nc.Name, credentials.FoldName(nc.ExternalCredential)}
	delete(st.deletedNamed, key)
	tenant, user, keys, xml := s.Tenant, s.User, st.keys, remainderText(stripped)
	return nil, &Step{func(ctx context.Context, tx pgx.Tx) (bool, bool, error) {
		if len(secrets) > 0 && keys == nil {
			return false, false, noKey()
		}
		if err := credentials.Lock(ctx, tx, tenant); err != nil {
			return false, false, err
		}
		external := ""
		if nc.Kind == credentials.SecuredEndpoint {
			e, err := credentials.LoadExternal(ctx, tx, tenant, nc.ExternalCredential)
			if err != nil {
				return false, false, err
			}
			if e == nil {
				return false, false, contract.Invalid("FIELD_INTEGRITY_EXCEPTION", missing("externalCredential", "ExternalCredential", nc.ExternalCredential).Error())
			}
			external = e.ID
		}
		r, err := credentials.SaveNamed(ctx, tx, credentials.NamedInput{Tenant: tenant, User: user, Credential: nc, ExternalID: external, Secrets: secrets, Keys: keys})
		if err != nil {
			return false, false, credentialFailure(err)
		}
		return finishCredential(ctx, tx, tenant, c, xml, r)
	}}
}

func protocolChangedText(name string) string {
	return fmt.Sprintf("The authentication protocol of %s changed: the secrets of its principals were cleared. Enter them again in Setup.", name)
}

func changedSinceText(name string) string {
	return "ExternalCredential " + name + " changed after this deploy was validated. Deploy it again."
}

func externalCredential(ctx context.Context, s *Snapshot, c mdapi.Component) ([]mdapi.DeployMessage, *Step) {
	ec, stripped, err := credentials.ParseExternalCredential(c.FullName, c.Node)
	if err != nil {
		return failure(c, refusalText(err))
	}
	st := s.credState()
	key := credentials.FoldName(ec.Name)
	var ms []mdapi.DeployMessage
	warned := false
	if !st.deletedExternal[key] {
		stored, err := credentials.LoadExternal(ctx, s.Tx, s.Tenant, ec.Name)
		if err != nil {
			return failure(c, err.Error())
		}
		if warned = stored != nil && stored.Protocol != ec.Protocol; warned {
			ms = append(ms, warning(c, protocolChangedText(ec.Name)))
		}
	}
	st.external[key] = ec
	tenant, xml := s.Tenant, remainderText(stripped)
	return ms, &Step{func(ctx context.Context, tx pgx.Tx) (bool, bool, error) {
		if err := credentials.Lock(ctx, tx, tenant); err != nil {
			return false, false, err
		}
		r, err := credentials.SaveExternal(ctx, tx, tenant, ec)
		if err != nil {
			return false, false, credentialFailure(err)
		}
		// Validate read the protocol in its own transaction. Secrets cleared
		// without the warning, or a warning for secrets kept, rolls back.
		if r.ProtocolChanged != warned {
			return false, false, contract.Invalid("FIELD_INTEGRITY_EXCEPTION", changedSinceText(ec.Name))
		}
		return finishCredential(ctx, tx, tenant, c, xml, r)
	}}
}

// finishCredential writes the stripped remainder, drops rows stored before
// Plan 104 (their bytes may hold a password) and bumps the setup revision.
func finishCredential(ctx context.Context, tx pgx.Tx, tenant string, c mdapi.Component, xml string, r credentials.SaveResult) (bool, bool, error) {
	dropped, err := dropStoredCredential(ctx, tx, tenant, c, true)
	if err != nil {
		return false, false, err
	}
	var tag pgconn.CommandTag
	if xml == "" {
		tag, err = tx.Exec(ctx, "delete from sc_setup.metadata_remainders where tenant_id=$1 and type=$2 and full_name=$3", tenant, c.Type, c.FullName)
	} else {
		tag, err = tx.Exec(ctx, `insert into sc_setup.metadata_remainders values($1,$2,$3,$4) on conflict(tenant_id,type,full_name) do update set xml=excluded.xml where metadata_remainders.xml<>excluded.xml`, tenant, c.Type, c.FullName, xml)
	}
	if err != nil {
		return false, false, err
	}
	changed := r.Changed || dropped || tag.RowsAffected() > 0
	if changed {
		if err := bumpSetupRevision(ctx, tx, tenant); err != nil {
			return false, false, err
		}
	}
	return changed, r.Created, nil
}

// dropStoredCredential deletes the component rows stored before Plan 104
// under c's name in any case, and the remainders under its name in any case
// (all of them, or only other spellings when keep is set).
func dropStoredCredential(ctx context.Context, tx pgx.Tx, tenant string, c mdapi.Component, keep bool) (bool, error) {
	components, err := tx.Exec(ctx, "delete from sc_setup.metadata_components where tenant_id=$1 and type=$2 and lower(full_name)=lower($3)", tenant, c.Type, c.FullName)
	if err != nil {
		return false, err
	}
	query := "delete from sc_setup.metadata_remainders where tenant_id=$1 and type=$2 and lower(full_name)=lower($3)"
	if keep {
		query += " and full_name<>$3"
	}
	remainders, err := tx.Exec(ctx, query, tenant, c.Type, c.FullName)
	if err != nil {
		return false, err
	}
	return components.RowsAffected() > 0 || remainders.RowsAffected() > 0, nil
}

// principalAccess reads one externalCredentialPrincipalAccesses entry of a
// permission set or profile (D104-08). The entry is never kept in the
// remainder. Its External Credential absent: dropped with a warning. Present
// but without the principal: the component fails.
func principalAccess(ctx context.Context, s *Snapshot, n *mdapi.Node) (permissionWrite, bool, error) {
	st := s.credState()
	value := strings.TrimSpace(n.Value("externalCredentialPrincipal"))
	// A credential name holds no '-', so the first one ends it.
	external, principal, _ := strings.Cut(value, "-")
	key := credentials.FoldName(external)
	var names []string
	known := false
	if ec := st.external[key]; ec != nil {
		known = true
		for _, p := range ec.Principals {
			names = append(names, p.Name)
		}
	} else if external != "" && !st.deletedExternal[key] {
		stored, err := credentials.LoadExternal(ctx, s.Tx, s.Tenant, external)
		if err != nil {
			return nil, false, err
		}
		if stored != nil {
			known = true
			for _, p := range stored.Principals {
				names = append(names, p.Name)
			}
		}
	}
	if !known {
		st.warnings = append(st.warnings, fmt.Sprintf("%s %s was not applied: no ExternalCredential named %s", accessTag, value, external))
		return nil, false, nil
	}
	if principal == "" || !slices.ContainsFunc(names, func(name string) bool { return credentials.FoldName(name) == credentials.FoldName(principal) }) {
		return nil, false, fmt.Errorf("In field: externalCredentialPrincipal - no NamedPrincipal named %s found in ExternalCredential %s", principal, external)
	}
	enabled := n.Value("enabled") == "true"
	return func(ctx context.Context, tx pgx.Tx, p permissionTarget) (bool, error) {
		id, found, err := credentials.PrincipalID(ctx, tx, p.tenant, external, principal)
		if err != nil {
			return false, err
		}
		if !found {
			return false, fmt.Errorf("In field: externalCredentialPrincipal - no NamedPrincipal named %s found in ExternalCredential %s", principal, external)
		}
		return credentials.SetPrincipalAccess(ctx, tx, p.tenant, id, p.set, enabled)
	}, false, nil
}

// withoutPrincipalAccess is the remainder text of a permission set or
// profile: the file, without its principal access entries.
func withoutPrincipalAccess(c mdapi.Component, raw []byte) string {
	if (c.Type != "PermissionSet" && c.Type != "Profile") || c.Node == nil || c.Node.Child(accessTag) == nil {
		return string(raw)
	}
	pruned := *c.Node
	pruned.Children = slices.DeleteFunc(slices.Clone(c.Node.Children), func(n *mdapi.Node) bool { return n.Name == accessTag })
	return string(pruned.Marshal())
}

// namedBeforeExternal moves a destructive manifest's NamedCredential entries
// before its first ExternalCredential entry, so an External Credential and
// the Named Credentials that use it can be deleted together. Nothing else
// moves.
func namedBeforeExternal(types []mdapi.PackageType) []mdapi.PackageType {
	first := slices.IndexFunc(types, func(t mdapi.PackageType) bool { return t.Name == "ExternalCredential" })
	if first < 0 {
		return types
	}
	out := slices.Clone(types[:first])
	for _, t := range types[first:] {
		if t.Name == "NamedCredential" {
			out = append(out, t)
		}
	}
	for _, t := range types[first:] {
		if t.Name != "NamedCredential" {
			out = append(out, t)
		}
	}
	return out
}
