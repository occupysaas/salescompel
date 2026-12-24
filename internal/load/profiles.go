package load

import (
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
)

// standardProfiles are the standard profiles whose metadata has another name
// than their row: a deploy creates them under the metadata's name.
var standardProfiles = map[string]string{"contract manager": "ContractManager", "marketing user": "MarketingProfile",
	"solution manager": "SolutionManager", "minimum access - salesforce": "Minimum Access"}

func (u *userPhase) profiles() error {
	rows, err := u.rows("Profile")
	for _, r := range rows {
		ok, err := u.match(r["id"], "Profile", `SELECT id FROM sc_setup.profiles WHERE tenant_id=$1 AND lower(name COLLATE pg_c_utf8) IN (lower($2 COLLATE pg_c_utf8),lower($3 COLLATE pg_c_utf8))
			ORDER BY lower(name COLLATE pg_c_utf8)=lower($2 COLLATE pg_c_utf8) DESC LIMIT 1`, r["name"], standardProfiles[strings.ToLower(r["name"])])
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

// fallbackProfile maps an unmatched source profile to the profile that grants
// least, warning profile-mapped once per source profile.
func (u *userPhase) fallbackProfile(source string) error {
	u.counts.code("profile-mapped")
	target, err := u.leastProfile()
	if err != nil {
		return err
	}
	return u.ids.Bind(u.ctx, u.tx, source, "Profile", target)
}

// leastProfile is Minimum Access, or without it a profile that administers
// nothing. An unknown profile must not become the --as user's, which is an
// administrator's.
func (u *userPhase) leastProfile() (string, error) {
	var id string
	err := u.tx.QueryRow(u.ctx, `SELECT p.id FROM sc_setup.profiles p JOIN sc_setup.permission_sets s ON s.tenant_id=p.tenant_id AND s.id=p.permission_set_id
		WHERE p.tenant_id=$1 AND NOT (s.permissions_modify_all_data OR s.permissions_view_all_data OR s.permissions_manage_users)
		ORDER BY (p.name='Minimum Access') DESC,(p.name='Standard User') DESC,p.id LIMIT 1`, u.l.opts.Tenant).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", errors.New("load: the tenant has no profile without administrator rights for users whose profile is unknown")
	}
	return id, err
}

// profileFor maps a source profile ID, falling back to leastProfile
// (profile-mapped once per source profile).
func (u *userPhase) profileFor(source string) (string, error) {
	if source == "" {
		return u.leastProfile()
	}
	target, object, ok, err := u.ids.Lookup(u.ctx, u.tx, source)
	if err != nil || ok && object == "Profile" {
		return target, err
	}
	if _, valid := normalizeID(source); valid && !ok {
		if err = u.fallbackProfile(source); err != nil {
			return "", err
		}
	}
	return u.leastProfile()
}
