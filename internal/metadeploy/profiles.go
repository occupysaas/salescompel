package metadeploy

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/mdapi"
	"salescompel/internal/recordid"
)

var seededProfiles = map[string]string{"System Administrator": "Admin", "Standard User": "Standard", "Read Only": "ReadOnly", "Minimum Access": "Minimum Access - Salesforce"}

func profileFullName(name string) string {
	if full, ok := seededProfiles[name]; ok {
		return full
	}
	return strings.ReplaceAll(url.QueryEscape(name), "+", " ")
}
func profileName(full string) string {
	for name, value := range seededProfiles {
		if full == value {
			return name
		}
	}
	name, err := url.PathUnescape(full)
	if err != nil {
		return full
	}
	return name
}
func init() {
	RegisterApplier("Profile", validator(permissionComponent))
	RegisterApplier("PermissionSet", validator(permissionComponent))
}

type permissionTarget struct{ tenant, set, profile string }
type permissionWrite func(context.Context, pgx.Tx, permissionTarget) (bool, error)

func permissionComponent(ctx context.Context, s *Snapshot, c mdapi.Component) ([]mdapi.DeployMessage, *Step) {
	profile := c.Type == "Profile"
	name := c.FullName
	p := permissionTarget{tenant: s.Tenant}
	var err error
	if profile {
		name = profileName(name)
		err = s.Tx.QueryRow(ctx, "select id,permission_set_id from sc_setup.profiles where tenant_id=$1 and name=$2", s.Tenant, name).Scan(&p.profile, &p.set)
	} else {
		err = s.Tx.QueryRow(ctx, "select id from sc_setup.permission_sets where tenant_id=$1 and name=$2 and not is_owned_by_profile", s.Tenant, name).Scan(&p.set)
	}
	create := errors.Is(err, pgx.ErrNoRows)
	if err != nil && !create {
		return failure(c, err.Error())
	}
	label := c.Node.Value("label")
	if create {
		if profile && c.Node.Value("userLicense") == "" {
			return failure(c, "userLicense is required")
		}
		if !profile && label == "" {
			return failure(c, "label is required")
		}
		p.set, err = recordid.New("0PS")
		if err != nil {
			return failure(c, err.Error())
		}
		if profile {
			p.profile, err = recordid.New("00e")
			if err != nil {
				return failure(c, err.Error())
			}
		}
	}
	var writes []permissionWrite
	var kept []string
	defaults := map[string]bool{}
	for _, n := range c.Node.Children {
		w, stored, err := permissionEntry(ctx, s, n, profile, defaults)
		if err != nil {
			return failure(c, err.Error())
		}
		if stored {
			kept = append(kept, n.Name)
		}
		if w != nil {
			writes = append(writes, w)
		}
	}
	var msgs []mdapi.DeployMessage
	if len(kept) > 0 {
		msgs = info(c)
		if s.storedElements != nil {
			slices.Sort(kept)
			s.storedElements[storedKey(c)] = slices.Compact(kept)
		}
	}
	return msgs, &Step{func(ctx context.Context, tx pgx.Tx) (bool, bool, error) {
		changed := create
		if create {
			if profile {
				_, err = tx.Exec(ctx, "insert into sc_setup.profiles(id,tenant_id,name,permission_set_id) values($1,$2,$3,$4)", p.profile, p.tenant, name, p.set)
				if err == nil {
					_, err = tx.Exec(ctx, "insert into sc_setup.permission_sets(id,tenant_id,name,label,is_owned_by_profile,profile_id) values($1,$2,$3,$4,true,$5)", p.set, p.tenant, "X"+p.profile, runeLabel(name), p.profile)
				}
			} else {
				_, err = tx.Exec(ctx, "insert into sc_setup.permission_sets(id,tenant_id,name,label) values($1,$2,$3,$4)", p.set, p.tenant, name, label)
			}
			if err != nil {
				return false, false, err
			}
		}
		for _, w := range writes {
			updated, err := w(ctx, tx, p)
			if err != nil {
				return false, false, err
			}
			changed = changed || updated
		}
		if changed {
			_, err = tx.Exec(ctx, "update sc_setup.revisions set revision=revision+1 where tenant_id=$1", s.Tenant)
		}
		return changed, create, err
	}}
}
func runeLabel(name string) string { r := []rune(name); return string(r[:min(len(r), 80)]) }
func missing(element, kind, name string) error {
	return fmt.Errorf("In field: %s - no %s named %s found", element, kind, name)
}
