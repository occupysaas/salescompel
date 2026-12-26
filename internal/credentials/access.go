package credentials

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
)

// UserPrincipal returns the principal of the External Credential named external
// that user may use, the one with the lowest sequence (then name), or
// found=false (D104-08, spec "Principal access"). A user may use a principal
// when the permission set its principal element names (by name, in any
// case) is assigned to the user, or when one of the user's permission sets
// or the profile's own set has an access row for it. The name never matches
// a profile's own set. An inactive or unknown user may use none, and a
// principal whose permission set name matches no permission set grants
// nothing by name.
func UserPrincipal(ctx context.Context, tx pgx.Tx, tenant, user, external string) (StoredPrincipal, bool, error) {
	var p StoredPrincipal
	err := tx.QueryRow(ctx, `with sets as (
 select a.permission_set_id id from sc_setup.permission_set_assignments a
  join sc_setup.users u on (u.tenant_id,u.id)=(a.tenant_id,a.assignee_id)
  where a.tenant_id=$1 and u.id=$2 and u.is_active
 union
 select r.permission_set_id from sc_setup.users u join sc_setup.profiles r on (r.tenant_id,r.id)=(u.tenant_id,u.profile_id)
  where u.tenant_id=$1 and u.id=$2 and u.is_active and r.permission_set_id is not null)
select p.id,p.name from sc_setup.external_credential_principals p
 join sc_setup.external_credentials e on (e.tenant_id,e.id)=(p.tenant_id,p.credential_id)
 where p.tenant_id=$1 and lower(e.name COLLATE "C")=lower($3::text COLLATE "C")
 and (exists(select from sc_setup.external_credential_principal_access x join sets s on s.id=x.permission_set_id
   where x.tenant_id=$1 and x.principal_id=p.id)
  or exists(select from sc_setup.permission_sets ps join sets s on s.id=ps.id
   where ps.tenant_id=$1 and not ps.is_owned_by_profile and p.permission_set_name is not null
   and lower(ps.name COLLATE "C")=lower(p.permission_set_name COLLATE "C")))
 order by p.sequence_number,p.name COLLATE "C" limit 1`, tenant, user, external).Scan(&p.ID, &p.Name)
	if errors.Is(err, pgx.ErrNoRows) {
		return StoredPrincipal{}, false, nil
	}
	if err != nil {
		return StoredPrincipal{}, false, err
	}
	return p, true, nil
}
