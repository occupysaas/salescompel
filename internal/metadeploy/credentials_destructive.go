package metadeploy

import (
	"context"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/contract"
	"salescompel/internal/credentials"
	"salescompel/internal/mdapi"
)

func inUseText(external, named string) string {
	return fmt.Sprintf("Cannot delete ExternalCredential %s: NamedCredential %s uses it.", external, named)
}

// users lists the Named Credentials that will still name the External
// Credential external when this deploy reaches its delete.
func (st *credentialState) users(ctx context.Context, s *Snapshot, external string) ([]string, error) {
	names, err := credentials.NamedUsing(ctx, s.Tx, s.Tenant, external)
	if err != nil {
		return nil, err
	}
	key := credentials.FoldName(external)
	var out []string
	for _, n := range names {
		k := credentials.FoldName(n)
		if _, redeployed := st.named[k]; !redeployed && !st.deletedNamed[k] {
			out = append(out, n)
		}
	}
	for k, ref := range st.named {
		if ref.external == key && !st.deletedNamed[k] {
			out = append(out, ref.name)
		}
	}
	slices.Sort(out)
	return out, nil
}

// destructiveCredential deletes a credential (D104-08, spec "Redeploy").
// handled is false for a name with no row, which takes the stored component
// path (rows stored before Plan 104) and its missing-component warning.
func destructiveCredential(ctx context.Context, s *Snapshot, c mdapi.Component) ([]mdapi.DeployMessage, *Step, bool) {
	st := s.credState()
	key := credentials.FoldName(c.FullName)
	tenant := s.Tenant
	if c.Type == "NamedCredential" {
		if _, inDeploy := st.named[key]; !inDeploy {
			ok, err := credentials.NamedExists(ctx, s.Tx, tenant, c.FullName)
			if err != nil {
				m, _ := failure(c, err.Error())
				return m, nil, true
			}
			if !ok {
				return nil, nil, false
			}
		}
		if m, used := s.namedCredentialUsed(ctx, c); used {
			return m, nil, true
		}
		st.deletedNamed[key] = true
		delete(st.named, key)
		return nil, &Step{func(ctx context.Context, tx pgx.Tx) (bool, bool, error) {
			if err := credentials.Lock(ctx, tx, tenant); err != nil {
				return false, false, err
			}
			if err := refuseNamedInUse(ctx, tx, tenant, c.FullName); err != nil {
				return false, false, err
			}
			deleted, err := credentials.DeleteNamed(ctx, tx, tenant, c.FullName)
			if err != nil {
				return false, false, err
			}
			return dropDeletedCredential(ctx, tx, tenant, c, deleted)
		}}, true
	}
	if st.external[key] == nil {
		stored, err := credentials.LoadExternal(ctx, s.Tx, tenant, c.FullName)
		if err != nil {
			m, _ := failure(c, err.Error())
			return m, nil, true
		}
		if stored == nil {
			return nil, nil, false
		}
	}
	users, err := st.users(ctx, s, c.FullName)
	if err != nil {
		m, _ := failure(c, err.Error())
		return m, nil, true
	}
	if len(users) > 0 {
		m, _ := failure(c, inUseText(c.FullName, users[0]))
		return m, nil, true
	}
	st.deletedExternal[key] = true
	delete(st.external, key)
	return nil, &Step{func(ctx context.Context, tx pgx.Tx) (bool, bool, error) {
		if err := credentials.Lock(ctx, tx, tenant); err != nil {
			return false, false, err
		}
		users, err := credentials.NamedUsing(ctx, tx, tenant, c.FullName)
		if err != nil {
			return false, false, err
		}
		if len(users) > 0 {
			return false, false, contract.Invalid("DELETE_FAILED", inUseText(c.FullName, users[0]))
		}
		deleted, err := credentials.DeleteExternal(ctx, tx, tenant, c.FullName)
		if err != nil {
			return false, false, err
		}
		return dropDeletedCredential(ctx, tx, tenant, c, deleted)
	}}, true
}

func dropDeletedCredential(ctx context.Context, tx pgx.Tx, tenant string, c mdapi.Component, deleted bool) (bool, bool, error) {
	dropped, err := dropStoredCredential(ctx, tx, tenant, c, false)
	if err != nil {
		return false, false, err
	}
	if deleted || dropped {
		if err := bumpSetupRevision(ctx, tx, tenant); err != nil {
			return false, false, err
		}
	}
	return deleted || dropped, false, nil
}
