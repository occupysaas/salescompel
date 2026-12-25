package metadeploy

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"salescompel/internal/credentials"
	"salescompel/internal/mdapi"
)

// remainderRow is a metadata_remainders row.
type remainderRow struct{ typ, name, xml string }

// remainders turns the access entries kept in permission set and profile
// remainders into access rows (D104-08) and removes them from the remainder.
// Each remainder converts in its own savepoint: one that is refused is
// rolled back, left as it is and named in the warning (attempt).
func (cv *conversion) remainders(ctx context.Context, tx pgx.Tx) error {
	rows, err := tx.Query(ctx, `select type,full_name,xml from sc_setup.metadata_remainders where tenant_id=$1 and type in ('PermissionSet','Profile') and strpos(xml,$2)>0
 order by type COLLATE "C",full_name COLLATE "C"`, cv.tenant, accessTag)
	if err != nil {
		return err
	}
	list, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (remainderRow, error) {
		var x remainderRow
		err := r.Scan(&x.typ, &x.name, &x.xml)
		return x, err
	})
	if err != nil {
		return err
	}
	for _, r := range list {
		ok, err := cv.attempt(ctx, tx, func(tx pgx.Tx) error { return cv.remainder(ctx, tx, r) })
		if err != nil {
			return err
		}
		if !ok {
			cv.left = append(cv.left, r.typ+" "+strconv.Quote(r.name))
		}
	}
	return nil
}

func (cv *conversion) remainder(ctx context.Context, tx pgx.Tx, r remainderRow) error {
	n, err := mdapi.ParseTree(r.name, []byte(r.xml))
	if err != nil {
		// It holds no credential secret: it stays as it is.
		cv.left = append(cv.left, r.typ+" "+strconv.Quote(r.name))
		return nil
	}
	if n.Child(accessTag) == nil {
		return nil
	}
	set, err := cv.target(ctx, tx, r)
	if err != nil {
		return err
	}
	// An entry is applied when its External Credential is in the table with
	// that principal and its permission set or profile exists; any other is
	// dropped and named, also when its External Credential is still stored
	// (refused or failed), so no later deploy of that name receives it.
	for _, e := range n.Children {
		if e.Name != accessTag {
			continue
		}
		value := strings.TrimSpace(e.Value("externalCredentialPrincipal"))
		label := fmt.Sprintf("%s %q: %q", r.typ, r.name, value)
		// A credential name holds no '-', so the first one ends it.
		external, principal, _ := strings.Cut(value, "-")
		if set == "" || external == "" || principal == "" {
			cv.dropped = append(cv.dropped, label)
			continue
		}
		id, found, err := credentials.PrincipalID(ctx, tx, cv.tenant, external, principal)
		if err != nil {
			return err
		}
		if !found {
			cv.dropped = append(cv.dropped, label)
			continue
		}
		enabled := e.Value("enabled") == "true"
		changed, err := credentials.SetPrincipalAccess(ctx, tx, cv.tenant, id, set, enabled)
		if err != nil {
			return err
		}
		if changed {
			cv.changed = true
			state := "disabled"
			if enabled {
				state = "enabled"
			}
			cv.applied = append(cv.applied, label+" ("+state+")")
		}
	}
	rest := slices.DeleteFunc(slices.Clone(n.Children), func(x *mdapi.Node) bool { return x.Name == accessTag })
	var tag pgconn.CommandTag
	if len(n.Attr) == 0 && len(rest) == 0 {
		tag, err = tx.Exec(ctx, "delete from sc_setup.metadata_remainders where tenant_id=$1 and type=$2 and full_name=$3", cv.tenant, r.typ, r.name)
	} else {
		xml := withoutPrincipalAccess(mdapi.Component{Type: r.typ, FullName: r.name, Node: n}, []byte(r.xml))
		tag, err = tx.Exec(ctx, "update sc_setup.metadata_remainders set xml=$4 where tenant_id=$1 and type=$2 and full_name=$3 and xml<>$4", cv.tenant, r.typ, r.name, xml)
	}
	if err != nil {
		return err
	}
	cv.changed = cv.changed || tag.RowsAffected() > 0
	return nil
}

// target is the permission set an entry of r grants on: the permission set
// of that name, or the profile's own set; "" when there is none.
func (cv *conversion) target(ctx context.Context, tx pgx.Tx, r remainderRow) (string, error) {
	var set *string
	var err error
	if r.typ == "Profile" {
		err = tx.QueryRow(ctx, "select permission_set_id from sc_setup.profiles where tenant_id=$1 and name=$2", cv.tenant, profileName(r.name)).Scan(&set)
	} else {
		err = tx.QueryRow(ctx, "select id from sc_setup.permission_sets where tenant_id=$1 and name=$2 and not is_owned_by_profile", cv.tenant, r.name).Scan(&set)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if set == nil {
		return "", nil
	}
	return *set, nil
}
