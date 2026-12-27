package platform

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"

	"salescompel/internal/credentials"
	"salescompel/internal/credkeys"
	"salescompel/internal/metadeploy"
)

// Writes of the credential Setup endpoints. Each runs in one records
// transaction that takes credentials.Lock first. A write that clears
// secrets runs the identity transaction from inside it, so the records
// transaction commits after the secrets are gone: if that commit fails,
// the secrets stay cleared (fail closed) and the error is reported.

// bumpCredentialSetup raises the tenant's setup revision.
func bumpCredentialSetup(ctx context.Context, tx pgx.Tx, tenant string) error {
	_, err := tx.Exec(ctx, "UPDATE sc_setup.revisions SET revision=revision+1 WHERE tenant_id=$1", tenant)
	return err
}

// clearCredentialSecrets deletes every secret of the owners ids in an
// identity transaction. Its error never carries the database's text.
func (s *Store) clearCredentialSecrets(ctx context.Context, tenant string, kind credkeys.OwnerKind, ids []string) error {
	if len(ids) == 0 {
		return nil
	}
	err := s.identityWithin(ctx, tenant, func(tx pgx.Tx) error {
		for _, id := range ids {
			if _, err := credentials.DeleteSecrets(ctx, tx, tenant, kind, id); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return problem(500, "UNKNOWN_EXCEPTION", "The secrets could not be cleared.")
	}
	return nil
}

// refuseDroppedSecrets refuses a save that drops a principal holding
// secrets: the cascade would delete them, so it needs the same
// confirmation as a protocol change (D104-13). It runs on the records
// transaction, which holds Lock, and reads only the secrets' names.
func (s *Store) refuseDroppedSecrets(ctx context.Context, tenant string, stored *credentials.ExternalRow, ec *credentials.ExternalCredential) error {
	kept := make(map[string]bool, len(ec.Principals))
	for _, p := range ec.Principals {
		kept[credentials.FoldName(p.Name)] = true
	}
	var dropped []string
	for _, p := range stored.Principals {
		if !kept[credentials.FoldName(p.Name)] {
			dropped = append(dropped, p.ID)
		}
	}
	if len(dropped) == 0 {
		return nil
	}
	var names map[string][]string
	if err := s.identityWithin(ctx, tenant, func(tx pgx.Tx) error {
		var e error
		names, e = credentials.SecretNames(ctx, tx, tenant, credkeys.OwnerPrincipal, dropped)
		return e
	}); err != nil {
		return problem(500, "UNKNOWN_EXCEPTION", msgNotRead)
	}
	for _, id := range dropped {
		if len(names[id]) > 0 {
			return invalid("FIELD_INTEGRITY_EXCEPTION", msgClearDropped)
		}
	}
	return nil
}

// credentialName is the name a write saves under: the body's on POST; on
// PATCH the body's when it is the path's in another case, else the stored
// one. A body name that is another name is a rename, which is refused.
func credentialName(pathName string, body *string) (string, error) {
	if pathName == "" {
		if body == nil {
			return "", nil
		}
		return *body, nil
	}
	if body != nil && credentials.FoldName(*body) != credentials.FoldName(pathName) {
		return "", invalid("FIELD_INTEGRITY_EXCEPTION", msgNoRename)
	}
	if body != nil {
		return *body, nil
	}
	return "", nil
}

// writeNamed creates (pathName "") or replaces a Named Credential.
func writeNamed(ctx context.Context, s *Store, p Principal, r *http.Request, pathName string) (any, error) {
	var b namedBody
	if err := readRuleBody(r, &b); err != nil {
		return nil, err
	}
	name, err := credentialName(pathName, b.Name)
	if err != nil {
		return nil, err
	}
	err = s.within(ctx, p, func(sc *Store, p Principal) error {
		tx := sc.tx
		if err := credentials.Lock(ctx, tx, p.Tenant); err != nil {
			return err
		}
		var stored *credentials.NamedRow
		if pathName != "" {
			rows, err := credentials.ListNamed(ctx, tx, p.Tenant, pathName)
			if err != nil {
				return err
			}
			if len(rows) == 0 {
				return credentialNotFound("Named Credential")
			}
			if err := refusePendingChange(ctx, tx, p.Tenant, "NamedCredential", rows[0].Name); err != nil {
				return err
			}
			if stored = &rows[0]; name == "" {
				name = stored.Name
			}
		}
		nc, secrets, _, err := credentials.ParseNamedCredential(name, namedNode(&b))
		if err != nil {
			return credentialRefusal(err)
		}
		if len(secrets) > 0 {
			// No body field carries a password; this is a programming error.
			return problem(500, "UNKNOWN_EXCEPTION", "Request failed")
		}
		if stored == nil {
			same, err := credentials.ListNamed(ctx, tx, p.Tenant, nc.Name)
			if err != nil {
				return err
			}
			if len(same) > 0 {
				return invalid("DUPLICATE_VALUE", "A Named Credential named "+same[0].Name+" already exists.")
			}
			if pending, err := credentials.Pending(ctx, tx, p.Tenant, "NamedCredential", nc.Name); err != nil {
				return err
			} else if pending {
				return credentialPending(nc.Name)
			}
		} else {
			nc.Namespaces = stored.Namespaces
		}
		wasPassword := stored != nil && legacyPassword(stored.Kind, stored.Protocol)
		if wasPassword && !legacyPassword(nc.Kind, nc.Protocol) && !b.ConfirmProtocolChange {
			return invalid("FIELD_INTEGRITY_EXCEPTION", msgClearPassword)
		}
		external := ""
		if nc.Kind == credentials.SecuredEndpoint {
			e, err := credentials.LoadExternal(ctx, tx, p.Tenant, nc.ExternalCredential)
			if err != nil {
				return err
			}
			if e == nil {
				return invalid("FIELD_INTEGRITY_EXCEPTION", fmt.Sprintf("In field: externalCredential - no ExternalCredential named %s found", nc.ExternalCredential))
			}
			external = e.ID
		}
		res, err := credentials.SaveNamed(ctx, tx, credentials.NamedInput{Tenant: p.Tenant, User: p.User, Credential: nc, ExternalID: external, SecretsByCaller: true})
		if err != nil {
			return err
		}
		// Any existing row that is no Legacy Password loses its secrets, not
		// only one that was: no stale password returns on a later switch.
		if res.ClearSecrets && stored != nil {
			if err := sc.clearCredentialSecrets(ctx, p.Tenant, credkeys.OwnerNamedCredential, []string{res.ID}); err != nil {
				return err
			}
		}
		name = nc.Name
		if res.Changed {
			return bumpCredentialSetup(ctx, tx, p.Tenant)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return credentialViews(ctx, s, p, false, name, true)
}

// writeExternal creates (pathName "") or replaces an External Credential.
func writeExternal(ctx context.Context, s *Store, p Principal, r *http.Request, pathName string) (any, error) {
	var b externalBody
	if err := readRuleBody(r, &b); err != nil {
		return nil, err
	}
	name, err := credentialName(pathName, b.Name)
	if err != nil {
		return nil, err
	}
	err = s.within(ctx, p, func(sc *Store, p Principal) error {
		tx := sc.tx
		if err := credentials.Lock(ctx, tx, p.Tenant); err != nil {
			return err
		}
		var stored *credentials.ExternalRow
		if pathName != "" {
			rows, err := credentials.ListExternal(ctx, tx, p.Tenant, pathName)
			if err != nil {
				return err
			}
			if len(rows) == 0 {
				return credentialNotFound("External Credential")
			}
			if err := refusePendingChange(ctx, tx, p.Tenant, "ExternalCredential", rows[0].Name); err != nil {
				return err
			}
			if stored = &rows[0]; name == "" {
				name = stored.Name
			}
		}
		node, err := externalNode(&b)
		if err != nil {
			return err
		}
		ec, _, err := credentials.ParseExternalCredential(name, node)
		if err != nil {
			return credentialRefusal(err)
		}
		if stored == nil {
			same, err := credentials.LoadExternal(ctx, tx, p.Tenant, ec.Name)
			if err != nil {
				return err
			}
			if same != nil {
				return invalid("DUPLICATE_VALUE", "An External Credential named "+same.Name+" already exists.")
			}
			if pending, err := credentials.Pending(ctx, tx, p.Tenant, "ExternalCredential", ec.Name); err != nil {
				return err
			} else if pending {
				return credentialPending(ec.Name)
			}
		} else if stored.Protocol != ec.Protocol && !b.ConfirmProtocolChange {
			return invalid("FIELD_INTEGRITY_EXCEPTION", msgClearPrincipals)
		} else if !b.ConfirmProtocolChange {
			if err := sc.refuseDroppedSecrets(ctx, p.Tenant, stored, ec); err != nil {
				return err
			}
		}
		res, err := credentials.SaveExternalSetup(ctx, tx, p.Tenant, ec)
		if err != nil {
			return err
		}
		if res.ProtocolChanged {
			ids, err := credentials.PrincipalIDs(ctx, tx, p.Tenant, res.ID)
			if err != nil {
				return err
			}
			if err := sc.clearCredentialSecrets(ctx, p.Tenant, credkeys.OwnerPrincipal, ids); err != nil {
				return err
			}
		}
		name = ec.Name
		if res.Changed {
			return bumpCredentialSetup(ctx, tx, p.Tenant)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return credentialViews(ctx, s, p, true, name, true)
}

// deleteCredential deletes a credential; the cascade removes its parts and
// secrets. An External Credential that a Named Credential uses stays.
func deleteCredential(ctx context.Context, s *Store, p Principal, external bool, name string) error {
	return s.within(ctx, p, func(sc *Store, p Principal) error {
		tx := sc.tx
		if err := credentials.Lock(ctx, tx, p.Tenant); err != nil {
			return err
		}
		if !external {
			if err := refusePendingChange(ctx, tx, p.Tenant, "NamedCredential", name); err != nil {
				return err
			}
			// A deploy refuses this delete while a registration names the
			// credential; Setup applies the same rule.
			if err := metadeploy.RefuseNamedCredentialInUse(ctx, tx, p.Tenant, name); err != nil {
				return err
			}
			deleted, err := credentials.DeleteNamed(ctx, tx, p.Tenant, name)
			if err != nil {
				return err
			}
			if !deleted {
				return credentialNotFound("Named Credential")
			}
			return bumpCredentialSetup(ctx, tx, p.Tenant)
		}
		e, err := credentials.LoadExternal(ctx, tx, p.Tenant, name)
		if err != nil {
			return err
		}
		if e == nil {
			return credentialNotFound("External Credential")
		}
		if err := refusePendingChange(ctx, tx, p.Tenant, "ExternalCredential", e.Name); err != nil {
			return err
		}
		users, err := credentials.NamedUsing(ctx, tx, p.Tenant, e.Name)
		if err != nil {
			return err
		}
		if len(users) > 0 {
			return invalid("DELETE_FAILED", fmt.Sprintf("Cannot delete ExternalCredential %s: NamedCredential %s uses it.", e.Name, strings.Join(users, ", ")))
		}
		if _, err := credentials.DeleteExternal(ctx, tx, p.Tenant, e.Name); err != nil {
			return err
		}
		return bumpCredentialSetup(ctx, tx, p.Tenant)
	})
}
