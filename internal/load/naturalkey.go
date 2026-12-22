package load

import (
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
)

// Natural-key objects (spec "Natural-key objects") map to the target's own
// rows before any record loads. Their mappings go into the ID map with the
// target's object.

// naturalKeys maps every natural-key object in the input. Profiles come
// first, then roles (created when missing), then groups, which can name
// roles.
func (u *userPhase) naturalKeys() error {
	steps := []func() error{u.profiles, u.roles, u.groups, u.recordTypes, u.pricebooks, u.territories,
		func() error { return u.statuses("LeadStatus", "sc_setup.lead_statuses") },
		func() error { return u.statuses("OpportunityStage", "sc_setup.opportunity_stages") }}
	for _, step := range steps {
		if err := step(); err != nil {
			return err
		}
	}
	return u.forecastTypes()
}

// rows reads object's rows with a valid Id, in input order.
func (u *userPhase) rows(object string) ([]map[string]string, error) {
	o := objectFile(u.l.in, object)
	if o == nil {
		return nil, nil
	}
	var out []map[string]string
	err := eachRow(o, func(_ int, row map[string]string) error {
		if id, ok := normalizeID(row["id"]); ok {
			row["id"] = id
			out = append(out, row)
		}
		return nil
	})
	return out, err
}

// known reports whether source is already in the ID map or its aliases.
func (u *userPhase) known(source string) (bool, error) {
	_, _, ok, err := u.ids.Lookup(u.ctx, u.tx, source)
	return ok, err
}

// match binds source to the first ID query returns; no row is no match.
func (u *userPhase) match(source, object, query string, args ...any) (bool, error) {
	var target string
	err := u.tx.QueryRow(u.ctx, query, append([]any{u.l.opts.Tenant}, args...)...).Scan(&target)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, u.ids.Bind(u.ctx, u.tx, source, object, target)
}

func (u *userPhase) profiles() error {
	rows, err := u.rows("Profile")
	for _, r := range rows {
		ok, err := u.match(r["id"], "Profile", "SELECT id FROM sc_setup.profiles WHERE tenant_id=$1 AND lower(name COLLATE pg_c_utf8)=lower($2 COLLATE pg_c_utf8)", r["name"])
		if err != nil {
			return err
		}
		if !ok {
			if err = u.fallbackProfile(r["id"]); err != nil {
				return err
			}
		}
	}
	return err
}

// fallbackProfile maps an unmatched source profile to the --as user's,
// warning profile-mapped once per source profile.
func (u *userPhase) fallbackProfile(source string) error {
	u.counts.code("profile-mapped")
	return u.ids.Bind(u.ctx, u.tx, source, "Profile", u.l.actor.profile)
}

// roles matches by DeveloperName and creates the rest, then sets the
// created roles' parents once every role is mapped.
func (u *userPhase) roles() error {
	rows, err := u.rows("UserRole")
	if err != nil {
		return err
	}
	parents := map[string]string{} // created target -> source parent
	for _, r := range rows {
		// A role an earlier run mapped (or created, and was renamed since)
		// keeps its mapping; matching by name again would duplicate it.
		if mapped, err := u.known(r["id"]); err != nil || mapped {
			if err != nil {
				return err
			}
			continue
		}
		ok, err := u.match(r["id"], "UserRole", "SELECT id FROM sc_setup.user_roles WHERE tenant_id=$1 AND lower(developer_name COLLATE pg_c_utf8)=lower($2 COLLATE pg_c_utf8)", r["developername"])
		if err != nil || ok {
			if err != nil {
				return err
			}
			continue
		}
		name := firstNonEmpty(r["name"], r["developername"])
		id, err := u.ops.Create(u.ctx, "UserRole", map[string]any{"Name": clip(name, 80), "DeveloperName": r["developername"]})
		if err != nil {
			return err
		}
		if err = u.ids.Bind(u.ctx, u.tx, r["id"], "UserRole", id); err != nil {
			return err
		}
		if r["parentroleid"] != "" {
			parents[id] = r["parentroleid"]
		}
	}
	for id, parent := range parents {
		target, object, ok, err := u.ids.Lookup(u.ctx, u.tx, parent)
		if err != nil {
			return err
		}
		if ok && object == "UserRole" {
			if err = u.ops.Update(u.ctx, "UserRole", id, map[string]any{"ParentRoleId": target}); err != nil {
				return err
			}
		}
	}
	return nil
}

// groups maps public groups by DeveloperName (creating missing ones), role
// groups through their role, the organization group to the tenant's, and
// queues, which can't own records here, to the --as user.
func (u *userPhase) groups() error {
	rows, err := u.rows("Group")
	if err != nil {
		return err
	}
	for _, r := range rows {
		var ok bool
		if r["type"] != "Queue" {
			// As for roles: an earlier run's mapping wins over the name.
			if ok, err = u.known(r["id"]); err != nil {
				return err
			}
			if ok {
				continue
			}
		}
		switch t := r["type"]; t {
		case "Queue":
			err = u.queue(r["id"])
			ok = true
		case "Regular":
			ok, err = u.match(r["id"], "Group", "SELECT id FROM sc_setup.groups WHERE tenant_id=$1 AND type='Regular' AND lower(developer_name COLLATE pg_c_utf8)=lower($2 COLLATE pg_c_utf8)", r["developername"])
			if err == nil && !ok && r["developername"] != "" {
				var id string
				id, err = u.ops.Create(u.ctx, "Group", map[string]any{"Name": clip(firstNonEmpty(r["name"], r["developername"]), 40), "DeveloperName": r["developername"]})
				if err == nil {
					err = u.ids.Bind(u.ctx, u.tx, r["id"], "Group", id)
				}
			}
		case "Organization":
			_, err = u.match(r["id"], "Group", "SELECT id FROM sc_setup.groups WHERE tenant_id=$1 AND type='Organization'")
		case "Role", "RoleAndSubordinates", "RoleAndSubordinatesInternal":
			var role, object string
			role, object, ok, err = u.ids.Lookup(u.ctx, u.tx, r["relatedid"])
			if err == nil && ok && object == "UserRole" {
				_, err = u.match(r["id"], "Group", "SELECT id FROM sc_setup.groups WHERE tenant_id=$1 AND related_id=$2 AND type=$3", role, t)
			}
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// queue maps a source queue to the --as user, warning owner-queue-mapped.
func (u *userPhase) queue(source string) error {
	u.counts.code("owner-queue-mapped")
	return u.ids.Bind(u.ctx, u.tx, source, "User", u.l.actor.id)
}

func (u *userPhase) recordTypes() error {
	rows, err := u.rows("RecordType")
	for _, r := range rows {
		if _, err := u.match(r["id"], "RecordType", `SELECT id FROM sc_setup.record_types WHERE tenant_id=$1
			AND lower(sobject_type COLLATE pg_c_utf8)=lower($2 COLLATE pg_c_utf8) AND lower(developer_name COLLATE pg_c_utf8)=lower($3 COLLATE pg_c_utf8)`, r["sobjecttype"], r["developername"]); err != nil {
			return err
		}
	}
	return err
}

// pricebooks maps the source's standard price book to the tenant's; other
// price books load as records.
func (u *userPhase) pricebooks() error {
	rows, err := u.rows("Pricebook2")
	for _, r := range rows {
		if !strings.EqualFold(r["isstandard"], "true") && r["isstandard"] != "1" {
			continue
		}
		if _, err := u.match(r["id"], "Pricebook2", "SELECT id FROM public.pricebooks WHERE tenant_id=$1 AND is_standard"); err != nil {
			return err
		}
	}
	return err
}

// statuses maps lead statuses and opportunity stages by ApiName, else
// MasterLabel.
func (u *userPhase) statuses(object, table string) error {
	rows, err := u.rows(object)
	for _, r := range rows {
		if _, err := u.match(r["id"], object, `SELECT id FROM `+table+` WHERE tenant_id=$1
			AND (lower(api_name COLLATE pg_c_utf8)=lower($2 COLLATE pg_c_utf8) OR lower(master_label COLLATE pg_c_utf8)=lower($3 COLLATE pg_c_utf8)) ORDER BY lower(api_name COLLATE pg_c_utf8)=lower($2 COLLATE pg_c_utf8) DESC LIMIT 1`, r["apiname"], r["masterlabel"]); err != nil {
			return err
		}
	}
	return err
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// clip cuts s to n runes.
func clip(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}
