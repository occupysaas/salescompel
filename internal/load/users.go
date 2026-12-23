package load

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/bundle"
	"salescompel/internal/fieldtype"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"salescompel/internal/records"
)

// UserCounts is the users phase's tally, stored as the counts of its
// sc_load.steps row (phase users, object User) for the load report.
// CreatedUsers lists the target IDs of created and placeholder users, for
// the administrator to review.
type UserCounts struct {
	Created      int            `json:"created"`
	Matched      int            `json:"matched"`
	Already      int            `json:"alreadyLoaded"`
	Placeholders int            `json:"placeholders"`
	Skipped      int            `json:"skipped"`
	Codes        map[string]int `json:"codes"`
	CreatedUsers []string       `json:"createdUsers"`
}

func (c *UserCounts) code(name string) { c.Codes[name]++ }

// ErrActingUser means the --as user is missing, inactive or lacks Modify
// All Data.
var ErrActingUser = errors.New("load: the --as user must be an active user with Modify All Data")

// actingUser is the --as user: owner of skipped users' and queues' records,
// and the source of defaults for created users.
type actingUser struct{ id, username, profile, tz, locale, lang, encoding string }

// resolveActor finds Options.ActingUser by username, or the tenant's
// default owner (the first active System Administrator) when it is empty.
func (l *Loader) resolveActor(ctx context.Context) error {
	if l.actor != nil {
		return nil
	}
	a, err := findActor(ctx, l.db, l.opts.Tenant, l.opts.ActingUser)
	if err == nil {
		l.actor = a
	}
	return err
}

// DefaultActor returns the active load actor with ModifyAllData.
func DefaultActor(ctx context.Context, db DB, tenant, username string) (id, name string, err error) {
	a, err := findActor(ctx, db, tenant, username)
	if err != nil {
		return "", "", err
	}
	return a.id, a.username, nil
}

func findActor(ctx context.Context, db DB, tenant, username string) (*actingUser, error) {
	a := &actingUser{}
	query := `SELECT u.id,u.username,u.profile_id,u.time_zone_sid_key,u.locale_sid_key,u.language_locale_key,u.email_encoding_key
		FROM sc_setup.users u JOIN sc_setup.profiles p ON p.tenant_id=u.tenant_id AND p.id=u.profile_id
		WHERE u.tenant_id=$1 AND u.is_active AND ($2='' OR u.username_canonical=lower($2))
		ORDER BY (p.name='System Administrator') DESC,u.id LIMIT 1`
	err := withTenant(ctx, db, tenant, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, query, tenant, username).Scan(&a.id, &a.username, &a.profile, &a.tz, &a.locale, &a.lang, &a.encoding)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrActingUser
		}
		if err != nil {
			return err
		}
		perms, _, err := policy.LoadPermissions(ctx, tx, tenant, a.id)
		if err != nil {
			return err
		}
		if !perms.System().ModifyAllData {
			return ErrActingUser
		}
		return nil
	})
	return a, err
}

// sourceUser is one User.csv row.
type sourceUser struct {
	id, username, first, last, email, alias, tz, locale, lang, encoding, profile, role, federation string
	deltaFields                                                                                    map[string]string
}

// userPhase is the state of one users phase transaction.
type userPhase struct {
	ctx      context.Context
	l        *Loader
	tx       pgx.Tx
	ops      *records.Tx
	ids      *IDMap
	mapping  UserMapping
	counts   UserCounts
	reserved map[string]bool // usernames and IDs taken in this transaction
}

// loadUsers runs the users phase (spec "Users and owners") in one
// transaction: natural-key objects, then each User.csv user, then user and
// queue IDs that appear only in owner and audit columns. It records its
// counts and completes the phase in the same transaction, so a crash leaves
// nothing half done. A completed phase isn't run again.
func (l *Loader) loadUsers(ctx context.Context) error {
	if l.run.Done("users") {
		return nil
	}
	if err := l.resolveActor(ctx); err != nil {
		return err
	}
	var mapping UserMapping
	if l.opts.UsersFile != "" {
		f, err := os.Open(l.opts.UsersFile)
		if err != nil {
			return err
		}
		mapping, err = ReadUserMapping(f)
		f.Close()
		if err != nil {
			return err
		}
	}
	users, err := sourceUsers(l.in)
	if err != nil {
		return err
	}
	userRefs, queueRefs, err := ownerRefs(l.in)
	if err != nil {
		return err
	}
	return l.records.Within(ctx, l.principal(), func(tx pgx.Tx, ops *records.Tx) error {
		u := &userPhase{ctx: ctx, l: l, tx: tx, ops: ops, ids: l.idMap(), mapping: mapping,
			counts: UserCounts{Codes: map[string]int{}, CreatedUsers: []string{}}, reserved: map[string]bool{}}
		u.ids.Reset()
		if err := u.naturalKeys(); err != nil {
			return err
		}
		inFile := map[string]bool{}
		for _, s := range users {
			inFile[s.id] = true
			if err := u.user(s); err != nil {
				return fmt.Errorf("users phase, source user %s: %w", s.id, err)
			}
		}
		for _, id := range userRefs {
			if inFile[id] {
				continue
			}
			if err := u.user(sourceUser{id: id}); err != nil {
				return fmt.Errorf("users phase, source user %s: %w", id, err)
			}
		}
		for _, id := range queueRefs {
			if _, _, ok, err := u.ids.Lookup(ctx, tx, id); err != nil || ok {
				if err != nil {
					return err
				}
				continue
			}
			if err := u.queue(id); err != nil {
				return err
			}
		}
		counts, err := json.Marshal(u.counts)
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `INSERT INTO sc_load.steps(run_id,tenant_id,phase,object,pass,counts,done) VALUES($1,$2,'users','User',0,$3,true)
			ON CONFLICT(run_id,phase,object,pass) DO UPDATE SET counts=excluded.counts,done=true`, l.run.ID, l.run.Tenant, counts); err != nil {
			return err
		}
		return l.run.CompletePhase(ctx, tx, "users")
	})
}

// user applies the five rules to one source user. A user known only from
// an owner or audit column has no fields; created, it is a placeholder.
func (u *userPhase) user(s sourceUser) error {
	if target, _, ok, err := u.ids.Lookup(u.ctx, u.tx, s.id); err != nil || ok {
		if ok {
			u.counts.Already++
			if s.deltaFields != nil && !u.l.delta.Rerun {
				return u.checkUserChange(target, s.deltaFields)
			}
		}
		return err
	}
	switch target, named := u.mapping[s.id]; {
	case named && target == "skip":
		u.counts.Skipped++
		u.counts.code("user-skipped")
		return u.ids.Bind(u.ctx, u.tx, s.id, "User", u.l.actor.id)
	case named && target == "create":
		return u.create(s)
	case named:
		ok, err := u.match(s.id, "User", "SELECT id FROM sc_setup.users WHERE tenant_id=$1 AND username_canonical=lower($2)", target)
		if err == nil && !ok {
			err = errors.New("the users file names a target user that doesn't exist")
		}
		if ok {
			u.counts.Matched++
		}
		return err
	}
	if s.username != "" {
		ok, err := u.match(s.id, "User", "SELECT id FROM sc_setup.users WHERE tenant_id=$1 AND username_canonical=lower($2)", s.username)
		if err != nil || ok {
			if ok {
				u.counts.Matched++
			}
			return err
		}
	}
	if s.email != "" {
		var n int
		var id string
		if err := u.tx.QueryRow(u.ctx, "SELECT count(*),coalesce(min(id),'') FROM sc_setup.users WHERE tenant_id=$1 AND lower(email COLLATE pg_c_utf8)=lower($2 COLLATE pg_c_utf8)", u.l.opts.Tenant, s.email).Scan(&n, &id); err != nil {
			return err
		}
		if n == 1 {
			u.counts.Matched++
			return u.ids.Bind(u.ctx, u.tx, s.id, "User", id)
		}
	}
	return u.create(s)
}

// Compare only supplied user fields. A repeated row in the overlap and
// a user mentioned only as an owner or audit reference need no warning.
func (u *userPhase) checkUserChange(target string, fields map[string]string) error {
	var current map[string]string
	err := u.tx.QueryRow(u.ctx, `SELECT jsonb_build_object(
		'username',username,'firstname',first_name,'lastname',last_name,'email',email,'alias',alias,
		'timezonesidkey',time_zone_sid_key,'localesidkey',locale_sid_key,'languagelocalekey',language_locale_key,
		'emailencodingkey',email_encoding_key,'profileid',profile_id,'userroleid',user_role_id,'isactive',is_active::text,'federationidentifier',federation_identifier)
		FROM sc_setup.users WHERE tenant_id=$1 AND id=$2`, u.l.run.Tenant, target).Scan(&current)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return err
	}
	if current == nil {
		u.counts.code(codeUserNotUpdated)
		return nil
	}
	for name, value := range current {
		want, supplied := fields[name]
		if !supplied {
			continue
		}
		switch name {
		case "profileid", "userroleid":
			if want != "" {
				id, _, found, err := u.ids.Lookup(u.ctx, u.tx, want)
				if err != nil {
					return err
				}
				if found {
					want = id
				}
			}
		case "isactive":
			if active, err := strconv.ParseBool(want); err == nil {
				want = strconv.FormatBool(active)
			}
		}
		if want != value {
			u.counts.code(codeUserNotUpdated)
			break
		}
	}
	return nil
}

// create makes an inactive user with no password or login method, keeping
// the source ID when it is free. A user without source fields is a
// placeholder named "Migrated user <source ID>".
func (u *userPhase) create(s sourceUser) error {
	a := u.l.actor
	placeholder := s.username == "" && s.last == ""
	username := s.username
	if !validUsername(username) {
		username = "user." + strings.ToLower(s.id) + "@migrated.invalid"
	}
	username, err := u.freeUsername(username)
	if err != nil {
		return err
	}
	email := s.email
	if !fieldtype.ValidEmail(email) || len(email) > 128 {
		email = username
	}
	data := map[string]any{
		"Username": username, "Email": email, "IsActive": false,
		"LastName":          clip(firstNonEmpty(s.last, "Migrated user "+s.id), 80),
		"Alias":             clip(firstNonEmpty(s.alias, "migrated"), 8),
		"TimeZoneSidKey":    pick(s.tz, metadata.TimeZoneSidKeys, a.tz),
		"LocaleSidKey":      pick(s.locale, metadata.LocaleSidKeys, a.locale),
		"LanguageLocaleKey": pick(s.lang, metadata.LanguageLocaleKeys, a.lang),
		"EmailEncodingKey":  pick(s.encoding, metadata.EmailEncodingKeys, a.encoding),
	}
	if s.first != "" {
		data["FirstName"] = clip(s.first, 40)
	}
	if data["ProfileId"], err = u.profileFor(s.profile); err != nil {
		return err
	}
	if s.role != "" {
		target, object, ok, err := u.ids.Lookup(u.ctx, u.tx, s.role)
		if err != nil {
			return err
		}
		if ok && object == "UserRole" {
			data["UserRoleId"] = target
		}
	}
	if data["FederationIdentifier"], err = u.freeFederationID(s.federation); err != nil {
		return err
	}
	free, err := u.idFree(s.id)
	if err != nil {
		return err
	}
	if free {
		data["Id"] = s.id
	}
	id, err := u.ops.Create(u.ctx, "User", data)
	if err != nil {
		return err
	}
	u.reserved[strings.ToLower(username)], u.reserved[id] = true, true
	u.counts.CreatedUsers = append(u.counts.CreatedUsers, id)
	if placeholder {
		u.counts.Placeholders++
		u.counts.code("user-placeholder")
	} else {
		u.counts.Created++
	}
	return u.ids.Bind(u.ctx, u.tx, s.id, "User", id)
}

// profileFor maps a source profile ID, falling back to the --as user's
// profile (profile-mapped once per source profile).
func (u *userPhase) profileFor(source string) (string, error) {
	if source == "" {
		return u.l.actor.profile, nil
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
	return u.l.actor.profile, nil
}

// freeUsername is base, or base suffixed .migrated1, .migrated2 … when a
// user in any tenant has it. Usernames are global, so the check reads the
// operator pool's credential table.
func (u *userPhase) freeUsername(base string) (string, error) {
	for n := 0; n < 1000; n++ {
		name := base
		if n > 0 {
			name = base + ".migrated" + strconv.Itoa(n)
		}
		if !validUsername(name) {
			break
		}
		if u.reserved[strings.ToLower(name)] {
			continue
		}
		var taken bool
		if err := u.l.db.QueryRow(u.ctx, "SELECT EXISTS(SELECT FROM public.users WHERE username_canonical=lower($1))", name).Scan(&taken); err != nil {
			return "", err
		}
		if !taken {
			return name, nil
		}
	}
	return "", errors.New("no free username for a created user")
}

// idFree applies the source ID rules to a user ID: a valid 005 ID that no
// user in any tenant has (credential IDs are global) and no ID map row in
// the tenant targets.
func (u *userPhase) idFree(id string) (bool, error) {
	if n, ok := normalizeID(id); !ok || n != id || !strings.HasPrefix(id, "005") || u.reserved[id] {
		return false, nil
	}
	var taken bool
	if err := u.l.db.QueryRow(u.ctx, "SELECT EXISTS(SELECT FROM public.users WHERE id=$1)", id).Scan(&taken); err != nil || taken {
		return false, err
	}
	err := u.tx.QueryRow(u.ctx, "SELECT EXISTS(SELECT FROM sc_load.id_map WHERE tenant_id=$1 AND target_id=$2)", u.l.opts.Tenant, id).Scan(&taken)
	return !taken, err
}

func validUsername(s string) bool {
	return s != "" && len(s) <= 80 && len(s) == len([]rune(s)) && fieldtype.ValidEmail(s)
}

// pick is v when it is one of values, else fallback.
func pick(v string, values []string, fallback string) string {
	if slices.Contains(values, v) {
		return v
	}
	return fallback
}

// sourceUsers reads User.csv.
func sourceUsers(in *bundle.Input) ([]sourceUser, error) {
	o := objectFile(in, "User")
	if o == nil {
		return nil, nil
	}
	var out []sourceUser
	err := eachRow(o, func(_ int, r map[string]string) error {
		id, ok := normalizeID(r["id"])
		if !ok || !strings.HasPrefix(id, "005") {
			return nil
		}
		s := sourceUser{id: id, username: r["username"], first: r["firstname"], last: r["lastname"],
			email: r["email"], alias: r["alias"], tz: r["timezonesidkey"], locale: r["localesidkey"],
			lang: r["languagelocalekey"], encoding: r["emailencodingkey"], profile: r["profileid"], role: r["userroleid"], federation: r["federationidentifier"]}
		if in.Manifest != nil && in.Manifest.Delta != nil {
			s.deltaFields = r
		}
		out = append(out, s)
		return nil
	})
	return out, err
}

// ownerRefs collects the user and queue IDs in every object's owner and
// audit columns, sorted.
func ownerRefs(in *bundle.Input) (users, queues []string, err error) {
	seen := map[string]bool{}
	names := make([]string, 0, len(in.Objects))
	for name := range in.Objects {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		err = eachRow(in.Objects[name], func(_ int, r map[string]string) error {
			for _, col := range []string{"ownerid", "createdbyid", "lastmodifiedbyid"} {
				id, ok := normalizeID(r[col])
				if !ok || seen[id] {
					continue
				}
				seen[id] = true
				switch id[:3] {
				case "005":
					users = append(users, id)
				case "00G":
					queues = append(queues, id)
				}
			}
			return nil
		})
		if err != nil {
			return nil, nil, err
		}
	}
	sort.Strings(users)
	sort.Strings(queues)
	return users, queues, nil
}

// ActingUsername is the resolved --as user's name ("" before Run resolves
// it), so a deploy callback can attribute its work to the right user.
func (l *Loader) ActingUsername() string {
	if l.actor == nil {
		return ""
	}
	return l.actor.username
}
