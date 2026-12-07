package metadeploy

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/mdapi"
)

// destructiveSetup deletes a Profile, PermissionSet or Layout. handled is false
// when the component does not exist, so the caller falls back to the stored
// component path and its "No T named" warning.
func destructiveSetup(ctx context.Context, s *Snapshot, c mdapi.Component) (msgs []mdapi.DeployMessage, step *Step, handled bool) {
	var exists, used bool
	var del string
	var args []any
	var usedQuery, inUse string
	switch c.Type {
	case "Profile":
		name := profileName(c.FullName)
		if _, seeded := seededProfiles[name]; seeded {
			m, _ := failure(c, "A standard profile can't be deleted")
			return m, nil, true
		}
		args = []any{s.Tenant, name}
		if err := s.Tx.QueryRow(ctx, "select exists(select from sc_setup.profiles where tenant_id=$1 and name=$2)", args...).Scan(&exists); err != nil || !exists {
			return failIf(c, err)
		}
		usedQuery = "select exists(select from sc_setup.users u join sc_setup.profiles p on (p.tenant_id,p.id)=(u.tenant_id,u.profile_id) where p.tenant_id=$1 and p.name=$2)"
		inUse = "This profile is assigned to users and can't be deleted"
		del = "delete from sc_setup.profiles where tenant_id=$1 and name=$2"
	case "PermissionSet":
		args = []any{s.Tenant, c.FullName}
		if err := s.Tx.QueryRow(ctx, "select exists(select from sc_setup.permission_sets where tenant_id=$1 and name=$2 and not is_owned_by_profile)", args...).Scan(&exists); err != nil || !exists {
			return failIf(c, err)
		}
		usedQuery = "select exists(select from sc_setup.permission_set_assignments a join sc_setup.permission_sets p on (p.tenant_id,p.id)=(a.tenant_id,a.permission_set_id) where p.tenant_id=$1 and p.name=$2)"
		inUse = "This permission set is assigned to users and can't be deleted"
		del = "delete from sc_setup.permission_sets where tenant_id=$1 and name=$2 and not is_owned_by_profile"
	case "Layout":
		obj, name, _ := strings.Cut(c.FullName, "-")
		args = []any{s.Tenant, obj, name}
		if err := s.Tx.QueryRow(ctx, "select exists(select from sc_setup.layouts l join sc_catalog.objects o on (o.tenant_id,o.id)=(l.tenant_id,l.object_id) where l.tenant_id=$1 and o.api_name=$2 and l.name=$3)", args...).Scan(&exists); err != nil || !exists {
			return failIf(c, err)
		}
		usedQuery = "select exists(select from sc_setup.layout_assignments a join sc_setup.layouts l on (l.tenant_id,l.id)=(a.tenant_id,a.layout_id) join sc_catalog.objects o on (o.tenant_id,o.id)=(l.tenant_id,l.object_id) where l.tenant_id=$1 and o.api_name=$2 and l.name=$3)"
		inUse = "This layout is assigned to profiles and can't be deleted"
		del = "delete from sc_setup.layouts where tenant_id=$1 and id=(select l.id from sc_setup.layouts l join sc_catalog.objects o on (o.tenant_id,o.id)=(l.tenant_id,l.object_id) where l.tenant_id=$1 and o.api_name=$2 and l.name=$3)"
	default:
		return nil, nil, false
	}
	if err := s.Tx.QueryRow(ctx, usedQuery, args...).Scan(&used); err != nil {
		m, _ := failure(c, err.Error())
		return m, nil, true
	}
	if used {
		m, _ := failure(c, inUse)
		return m, nil, true
	}
	return nil, &Step{func(ctx context.Context, tx pgx.Tx) (bool, bool, error) {
		if _, err := tx.Exec(ctx, del, args...); err != nil {
			return false, false, err
		}
		_, err := tx.Exec(ctx, "update sc_setup.revisions set revision=revision+1 where tenant_id=$1", s.Tenant)
		return err == nil, false, err
	}}, true
}
func failIf(c mdapi.Component, err error) ([]mdapi.DeployMessage, *Step, bool) {
	if err != nil {
		m, _ := failure(c, err.Error())
		return m, nil, true
	}
	return nil, nil, false
}
