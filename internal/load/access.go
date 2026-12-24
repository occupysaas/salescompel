package load

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"
)

// Access rows. Permission sets and their object and field permissions move
// as metadata; a load matches the sets by name, so that assignments load as
// records. Public group members load as records too.
const (
	codeSetManaged   = "permission-set-managed"
	codeSetGroup     = "permission-set-group"
	codeSetOfProfile = "profile-permission-set"
	codeSetUnmatched = "permission-set-unmatched"
	codeGroupType    = "group-type-unsupported"
)

// metadataObjects move as metadata, so a load skips their rows.
var metadataObjects = []string{"AssignmentRule", "EmailTemplate", "ObjectPermissions", "FieldPermissions",
	"ObjectTerritory2AssignmentRule", "ObjectTerritory2AssignmentRuleItem", "RuleTerritory2Association"}

// MovesAsMetadata reports whether object's rows are left to the metadata.
func MovesAsMetadata(object string) bool { return in(metadataObjects, object) }

// LeftOutAccess is the code for a PermissionSet or Group source row that has
// no counterpart here, or "" when it should have one. cell returns the row's
// value for a column.
func LeftOutAccess(object string, cell func(column string) string) string {
	switch object {
	case "PermissionSet":
		switch {
		case strings.EqualFold(cell("IsOwnedByProfile"), "true"):
			return ""
		case cell("NamespacePrefix") != "":
			return codeSetManaged
		case strings.EqualFold(cell("Type"), "Group"):
			return codeSetGroup
		}
	case "Group":
		switch cell("Type") {
		case "", "Regular", "Organization", "Role", "RoleAndSubordinates", "RoleAndSubordinatesInternal":
		default:
			return codeGroupType
		}
	}
	return ""
}

// permissionSets maps a profile's own set through the profile, and the other
// sets by name, with their namespace as metadata names them. Sets are never
// created: their CSV rows hold only part of what they grant.
func (u *userPhase) permissionSets() error {
	rows, err := u.rows("PermissionSet")
	if err != nil {
		return err
	}
	for _, r := range rows {
		if known, err := u.known(r["id"]); err != nil {
			return err
		} else if known {
			continue
		}
		if strings.EqualFold(r["isownedbyprofile"], "true") {
			profile, ok, err := u.mapped(r["profileid"], "Profile")
			if err == nil && ok {
				ok, err = u.match(r["id"], "PermissionSet", "SELECT permission_set_id FROM sc_setup.profiles WHERE tenant_id=$1 AND id=$2", profile)
			}
			if err != nil {
				return err
			}
			if !ok {
				u.counts.code(codeSetUnmatched)
			}
			continue
		}
		name := r["name"]
		if ns := r["namespaceprefix"]; ns != "" {
			name = ns + "__" + name
		}
		ok, err := u.match(r["id"], "PermissionSet", `SELECT id FROM sc_setup.permission_sets WHERE tenant_id=$1 AND NOT is_owned_by_profile
			AND lower(name COLLATE pg_c_utf8)=lower($2 COLLATE pg_c_utf8)`, name)
		if err != nil {
			return err
		}
		if !ok {
			code := LeftOutAccess("PermissionSet", func(column string) string { return r[strings.ToLower(column)] })
			u.counts.code(firstNonEmpty(code, codeSetUnmatched))
		}
	}
	return nil
}

// accessParent finds the rows of an access object whose parent has no
// counterpart here.
type accessParent struct {
	column int
	left   map[string]string // source parent ID -> code
}

// newAccessParent is nil for an object without such a parent.
func (l *Loader) newAccessParent(object string, header []string) (*accessParent, error) {
	parent, column := "", ""
	switch object {
	case "PermissionSetAssignment":
		parent, column = "PermissionSet", "PermissionSetId"
	case "GroupMember":
		parent, column = "Group", "GroupId"
	default:
		return nil, nil
	}
	a := &accessParent{column: colIndex(header, column), left: map[string]string{}}
	file := objectFile(l.in, parent)
	if file == nil {
		return a, nil
	}
	return a, eachRow(file, func(_ int, r map[string]string) error {
		if id, ok := normalizeID(r["id"]); ok {
			if code := LeftOutAccess(parent, func(column string) string { return r[strings.ToLower(column)] }); code != "" {
				a.left[id] = code
			}
		}
		return nil
	})
}

// skip returns the code to skip a row with, or "" to load it.
func (a *accessParent) skip(ctx context.Context, tx pgx.Tx, ids *IDMap, tenant string, cells []string) (string, error) {
	source, ok := normalizeID(cell(cells, a.column))
	if !ok {
		return "", nil
	}
	target, object, found, err := ids.Lookup(ctx, tx, source)
	if err != nil {
		return "", err
	}
	if !found || object == "User" { // a queue maps to the acting user
		return a.left[source], nil
	}
	if object != "PermissionSet" {
		return "", nil
	}
	// SalesCompel assigns a profile's own set with the profile.
	var owned bool
	err = tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM sc_setup.permission_sets WHERE tenant_id=$1 AND id=$2 AND is_owned_by_profile)", tenant, target).Scan(&owned)
	if owned {
		return codeSetOfProfile, err
	}
	return "", err
}
