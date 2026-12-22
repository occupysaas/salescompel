package records

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5/pgconn"
)

// Executor runs SQL in the caller's tenant transaction.
type Executor interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}

// closureSQL rebuilds the tenant's derived sharing tables ($1 tenant) from
// roles, groups, members and users (shr-05). It runs in the writing
// transaction, so a concurrent reader sees either the old or the new closure,
// never a mix: both statements commit together.
//
// user_groups: an active user is in the Role group of their role, the
// RoleAndSubordinates(Internal) groups of their role and every role above it,
// the Organization group, every Regular group naming them, and transitively
// every group naming one of those groups.
//
// user_principals: for each active user, themselves, their groups, every
// user (active or not) in a role strictly below theirs, and the groups of
// those subordinates (D34-25: an inactive user is in no group).
//
// Plan 82 (D82-04, D82-05): only the territories of the active model count.
// A user assigned to a territory is in its Territory group and in the
// TerritoryAndSubordinates groups of it and every territory above it. Their
// principals also hold that territory and every territory below it, by ID
// and by Territory group, so an account assigned to a child territory is
// reachable from its parents.
const closureSQL = `
DELETE FROM sc_sharing.user_groups WHERE tenant_id=$1;
DELETE FROM sc_sharing.user_principals WHERE tenant_id=$1;
WITH RECURSIVE
anc(role_id,ancestor_id) AS (
 SELECT id,id FROM sc_setup.user_roles WHERE tenant_id=$1
 UNION SELECT a.role_id,r.parent_role_id FROM anc a JOIN sc_setup.user_roles r ON r.tenant_id=$1 AND r.id=a.ancestor_id WHERE r.parent_role_id IS NOT NULL),
active AS (SELECT id,user_role_id FROM sc_setup.users WHERE tenant_id=$1 AND is_active),
live(id,parent_id) AS (
 SELECT t.id,t.parent_territory2_id FROM sc_setup.territory2 t
  JOIN sc_setup.territory2_models m ON m.tenant_id=t.tenant_id AND m.id=t.territory2_model_id AND m.state='Active' WHERE t.tenant_id=$1),
tanc(territory_id,ancestor_id) AS (
 SELECT id,id FROM live
 UNION SELECT a.territory_id,l.parent_id FROM tanc a JOIN live l ON l.id=a.ancestor_id WHERE l.parent_id IS NOT NULL),
terr(user_id,territory_id) AS (
 SELECT a.user_id,a.territory2_id FROM sc_setup.user_territory2_associations a JOIN live l ON l.id=a.territory2_id
  JOIN active u ON u.id=a.user_id WHERE a.tenant_id=$1),
base(user_id,group_id) AS (
 SELECT u.id,g.id FROM active u JOIN sc_setup.groups g ON g.tenant_id=$1 AND g.type='Role' AND g.role_id=u.user_role_id
 UNION SELECT u.id,g.id FROM active u JOIN anc ON anc.role_id=u.user_role_id
  JOIN sc_setup.groups g ON g.tenant_id=$1 AND g.type IN ('RoleAndSubordinates','RoleAndSubordinatesInternal') AND g.role_id=anc.ancestor_id
 UNION SELECT ut.user_id,g.id FROM terr ut JOIN sc_setup.groups g ON g.tenant_id=$1 AND g.type='Territory' AND g.territory2_id=ut.territory_id
 UNION SELECT ut.user_id,g.id FROM terr ut JOIN tanc ON tanc.territory_id=ut.territory_id
  JOIN sc_setup.groups g ON g.tenant_id=$1 AND g.type='TerritoryAndSubordinates' AND g.territory2_id=tanc.ancestor_id
 UNION SELECT u.id,g.id FROM active u JOIN sc_setup.groups g ON g.tenant_id=$1 AND g.type='Organization'
 UNION SELECT u.id,m.group_id FROM active u JOIN sc_setup.group_members m ON m.tenant_id=$1 AND m.user_or_group_id=u.id),
nest(user_id,group_id) AS (
 SELECT user_id,group_id FROM base
 UNION SELECT n.user_id,m.group_id FROM nest n JOIN sc_setup.group_members m ON m.tenant_id=$1 AND m.user_or_group_id=n.group_id)
INSERT INTO sc_sharing.user_groups(tenant_id,user_id,group_id) SELECT $1,user_id,group_id FROM nest;
WITH RECURSIVE
anc(role_id,ancestor_id) AS (
 SELECT id,id FROM sc_setup.user_roles WHERE tenant_id=$1
 UNION SELECT a.role_id,r.parent_role_id FROM anc a JOIN sc_setup.user_roles r ON r.tenant_id=$1 AND r.id=a.ancestor_id WHERE r.parent_role_id IS NOT NULL),
active AS (SELECT id,user_role_id FROM sc_setup.users WHERE tenant_id=$1 AND is_active),
sub(user_id,sub_id) AS (
 SELECT u.id,s.id FROM active u JOIN anc ON anc.ancestor_id=u.user_role_id AND anc.role_id<>u.user_role_id
  JOIN sc_setup.users s ON s.tenant_id=$1 AND s.user_role_id=anc.role_id),
live(id,parent_id) AS (
 SELECT t.id,t.parent_territory2_id FROM sc_setup.territory2 t
  JOIN sc_setup.territory2_models m ON m.tenant_id=t.tenant_id AND m.id=t.territory2_model_id AND m.state='Active' WHERE t.tenant_id=$1),
tanc(territory_id,ancestor_id) AS (
 SELECT id,id FROM live
 UNION SELECT a.territory_id,l.parent_id FROM tanc a JOIN live l ON l.id=a.ancestor_id WHERE l.parent_id IS NOT NULL),
reach(user_id,territory_id) AS (
 SELECT a.user_id,tanc.territory_id FROM sc_setup.user_territory2_associations a JOIN active u ON u.id=a.user_id
  JOIN tanc ON tanc.ancestor_id=a.territory2_id WHERE a.tenant_id=$1)
INSERT INTO sc_sharing.user_principals(tenant_id,user_id,principal_id)
 SELECT $1,id,id FROM active
 UNION SELECT $1,user_id,group_id FROM sc_sharing.user_groups WHERE tenant_id=$1
 UNION SELECT $1,user_id,sub_id FROM sub
 UNION SELECT $1,s.user_id,g.group_id FROM sub s JOIN sc_sharing.user_groups g ON g.tenant_id=$1 AND g.user_id=s.sub_id
 UNION SELECT $1,user_id,territory_id FROM reach
 UNION SELECT $1,s.user_id,r.territory_id FROM sub s JOIN reach r ON r.user_id=s.sub_id
 UNION SELECT $1,r.user_id,g.id FROM reach r JOIN sc_setup.groups g ON g.tenant_id=$1 AND g.type='Territory' AND g.territory2_id=r.territory_id`

// RebuildSharing recomputes the tenant's closure tables. Call it in the same
// transaction as any change to roles, groups, members, User.UserRoleId or
// User.IsActive.
func RebuildSharing(ctx context.Context, db Executor, tenant string) error {
	// Serialize rebuilds per tenant on the row setup writes update
	// (bumpRevision): two concurrent rebuilds would otherwise both insert
	// the same closure rows.
	if _, err := db.Exec(ctx, "SELECT 1 FROM sc_setup.revisions WHERE tenant_id=$1 FOR UPDATE", tenant); err != nil {
		return err
	}
	// The closure tables are rewritten wholesale, so their planner
	// statistics are always stale and a nested loop over them is
	// quadratic. Hash joins for these statements only; the transaction's
	// previous setting is restored afterwards.
	for _, stmt := range []string{
		"SELECT set_config('salescompel.nestloop',current_setting('enable_nestloop'),true)",
		"SET LOCAL enable_nestloop = off",
	} {
		if _, err := db.Exec(ctx, stmt); err != nil {
			return err
		}
	}
	// Parameters need one statement per call.
	for _, stmt := range strings.Split(closureSQL, ";\n") {
		if _, err := db.Exec(ctx, stmt, tenant); err != nil {
			return err
		}
	}
	_, err := db.Exec(ctx, "SELECT set_config('enable_nestloop',current_setting('salescompel.nestloop'),true)")
	return err
}
