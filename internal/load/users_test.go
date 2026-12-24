package load

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/recordid"
)

const userHeader = "Id,Username,FirstName,LastName,Email,Alias,TimeZoneSidKey,LocaleSidKey,LanguageLocaleKey,EmailEncodingKey,ProfileId,UserRoleId,IsActive\n"

// userRow is one synthetic User.csv line.
func userRow(id, username, email, profile string) string {
	return strings.Join([]string{id, username, "Ada", "Source", email, "asrc", "Europe/London", "en_GB", "en_US", "UTF-8", profile, "", "true"}, ",") + "\n"
}

func (tt *testTenant) usersFile(body string) string {
	tt.t.Helper()
	path := filepath.Join(tt.t.TempDir(), "users.csv")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		tt.t.Fatal(err)
	}
	return path
}

func (tt *testTenant) mapped(l *Loader, source string) (string, string) {
	tt.t.Helper()
	var target, object string
	tt.inTx(func(tx pgx.Tx) {
		var ok bool
		var err error
		target, object, ok, err = NewIDMap(l.run).Lookup(tt.ctx, tx, source)
		if err != nil || !ok {
			tt.t.Fatalf("%s not mapped: %v", source, err)
		}
	})
	return target, object
}

func (tt *testTenant) userCounts(l *Loader) UserCounts {
	tt.t.Helper()
	var c UserCounts
	raw := tt.text("SELECT counts::text FROM sc_load.steps WHERE tenant_id=$1 AND run_id=$2 AND phase='users' AND object='User'", l.run.ID)
	if err := json.Unmarshal([]byte(raw), &c); err != nil {
		tt.t.Fatal(err)
	}
	return c
}

func (tt *testTenant) newID(prefix string) string {
	tt.t.Helper()
	id, err := recordid.New(prefix)
	if err != nil {
		tt.t.Fatal(err)
	}
	return id
}

func (tt *testTenant) mustLoadUsers(l *Loader) {
	tt.t.Helper()
	if err := l.loadUsers(tt.ctx); err != nil {
		tt.t.Fatal(err)
	}
}

func TestUsersMatchByUsernameThenEmail(t *testing.T) {
	tt := newTestTenant(t)
	byName, byEmail := tt.newID("005"), tt.newID("005")
	tt.addUser(byName, tt.tenant+".name@example.invalid", "x1@example.invalid", "Standard User", true)
	tt.addUser(byEmail, tt.tenant+".email@example.invalid", tt.tenant+".mail@example.invalid", "Standard User", true)
	tt.addUser(tt.newID("005"), tt.tenant+".d1@example.invalid", tt.tenant+".dup@example.invalid", "Standard User", true)
	tt.addUser(tt.newID("005"), tt.tenant+".d2@example.invalid", tt.tenant+".dup@example.invalid", "Standard User", true)
	s1, s2, s3 := sfID("005000000000Sa1"), sfID("005000000000Sa2"), sfID("005000000000Sa3")
	in, _ := writeCSVs(t, map[string]string{"User.csv": userHeader +
		userRow(s1, strings.ToUpper(tt.tenant)+".NAME@example.invalid", "other@example.invalid", "") +
		userRow(s2, tt.tenant+".new2@example.invalid", strings.ToUpper(tt.tenant)+".MAIL@example.invalid", "") +
		userRow(s3, tt.tenant+".new3@example.invalid", tt.tenant+".dup@example.invalid", "")})
	l := tt.loader(in, "h", Options{})
	tt.mustLoadUsers(l)
	if got, _ := tt.mapped(l, s1); got != byName {
		t.Fatalf("username match: %s, want %s", got, byName)
	}
	if got, _ := tt.mapped(l, s2); got != byEmail {
		t.Fatalf("email match: %s, want %s", got, byEmail)
	}
	if got, _ := tt.mapped(l, s3); got != s3 {
		t.Fatalf("ambiguous email: %s, want created with source id", got)
	}
	if c := tt.userCounts(l); c.Matched != 2 || c.Created != 1 || len(c.CreatedUsers) != 1 {
		t.Fatalf("counts %+v", c)
	}
	if l.run.Phase != "users" {
		t.Fatalf("phase %q after the users phase", l.run.Phase)
	}
}

func TestUsersCreatedInactive(t *testing.T) {
	tt := newTestTenant(t)
	taken := tt.tenant + ".taken@example.invalid"
	tt.addUser(tt.newID("005"), taken, "t@example.invalid", "Standard User", true)
	tt.addUser(tt.newID("005"), taken+".migrated1", "t1@example.invalid", "Standard User", true)
	s1, s2 := sfID("005000000000Cr1"), sfID("005000000000Cr2")
	in, _ := writeCSVs(t, map[string]string{"User.csv": userHeader +
		userRow(s1, taken, tt.tenant+".c1@example.invalid", "") +
		userRow(tt.admin, tt.tenant+".c2@example.invalid", tt.tenant+".c2@example.invalid", "") +
		userRow(s2, tt.tenant+".c3@example.invalid", tt.tenant+".c3@example.invalid", "")})
	file := tt.usersFile("SourceUserId,Target\n" + s1 + ",create\n" + tt.admin + ",CREATE\n")
	l := tt.loader(in, "h", Options{UsersFile: file})
	tt.mustLoadUsers(l)

	if got, _ := tt.mapped(l, s1); got != s1 {
		t.Fatalf("created user id %s, want source %s", got, s1)
	}
	if got := tt.text("SELECT username FROM sc_setup.users WHERE tenant_id=$1 AND id=$2", s1); got != taken+".migrated2" {
		t.Fatalf("username %s, want suffix .migrated2", got)
	}
	row := tt.text(`SELECT concat_ws('|',first_name,last_name,email,alias,time_zone_sid_key,locale_sid_key,is_active::text)
		FROM sc_setup.users WHERE tenant_id=$1 AND id=$2`, s1)
	if want := "Ada|Source|" + tt.tenant + ".c1@example.invalid|asrc|Europe/London|en_GB|false"; row != want {
		t.Fatalf("created user %s, want %s", row, want)
	}
	if n := tt.count("SELECT count(*) FROM public.users WHERE tenant_id=$1 AND id=$2 AND password_hash=''", s1); n != 1 {
		t.Fatal("created user has a password")
	}
	if n := tt.count("SELECT count(*) FROM public.oauth_app_jwt_users j JOIN public.users u ON u.id=j.user_id WHERE u.tenant_id=$1 AND u.id=$2", s1); n != 0 {
		t.Fatal("created user has a login method")
	}
	// The admin's ID is taken, so that source user gets a new one.
	remapped, _ := tt.mapped(l, tt.admin)
	if remapped == tt.admin || !strings.HasPrefix(remapped, "005") {
		t.Fatalf("taken source id mapped to %s", remapped)
	}
	if n := tt.count("SELECT count(*) FROM sc_setup.users WHERE tenant_id=$1 AND NOT is_active"); n != 3 {
		t.Fatalf("inactive users %d, want 3", n)
	}
	if c := tt.userCounts(l); c.Created != 3 {
		t.Fatalf("counts %+v", c)
	}
}

func TestUsersMappingFileWins(t *testing.T) {
	tt := newTestTenant(t)
	byName, chosen := tt.newID("005"), tt.newID("005")
	tt.addUser(byName, tt.tenant+".name@example.invalid", "n@example.invalid", "Standard User", true)
	tt.addUser(chosen, tt.tenant+".chosen@example.invalid", "c@example.invalid", "Standard User", true)
	s1 := sfID("005000000000Mf1")
	in, _ := writeCSVs(t, map[string]string{"User.csv": userHeader + userRow(s1, tt.tenant+".name@example.invalid", "n@example.invalid", "")})
	file := tt.usersFile("SourceUserId,Target\n" + s1[:15] + "," + strings.ToUpper(tt.tenant) + ".CHOSEN@example.invalid\n")
	l := tt.loader(in, "h", Options{UsersFile: file})
	tt.mustLoadUsers(l)
	if got, _ := tt.mapped(l, s1); got != chosen {
		t.Fatalf("mapped to %s, want the file's %s", got, chosen)
	}
}

func TestUsersSkip(t *testing.T) {
	tt := newTestTenant(t)
	s1 := sfID("005000000000Sk1")
	in, _ := writeCSVs(t, map[string]string{
		"User.csv":    userHeader + userRow(s1, tt.tenant+".skip@example.invalid", "s@example.invalid", ""),
		"Account.csv": "Id,Name,OwnerId,CreatedById\n" + sfID("001000000000Ac1") + ",A," + s1 + "," + s1 + "\n",
	})
	l := tt.loader(in, "h", Options{UsersFile: tt.usersFile("SourceUserId,Target\n" + s1 + ",skip\n")})
	tt.mustLoadUsers(l)
	if got, _ := tt.mapped(l, s1); got != tt.admin {
		t.Fatalf("skipped user maps to %s, want the acting user", got)
	}
	if n := tt.count("SELECT count(*) FROM sc_setup.users WHERE tenant_id=$1"); n != 1 {
		t.Fatalf("users %d: a skipped user was created", n)
	}
	if c := tt.userCounts(l); c.Skipped != 1 || c.Codes["user-skipped"] != 1 {
		t.Fatalf("counts %+v", c)
	}
}

func TestUnknownOwnerPlaceholder(t *testing.T) {
	tt := newTestTenant(t)
	unknown := sfID("005000000000Un1")
	in, _ := writeCSVs(t, map[string]string{
		"Account.csv": "Id,Name,OwnerId\n" + sfID("001000000000Ac1") + ",A," + unknown[:15] + "\n",
	})
	l := tt.loader(in, "h", Options{})
	tt.mustLoadUsers(l)
	if got, _ := tt.mapped(l, unknown); got != unknown {
		t.Fatalf("placeholder id %s, want %s", got, unknown)
	}
	if got := tt.text("SELECT name||'|'||is_active::text FROM sc_setup.users WHERE tenant_id=$1 AND id=$2", unknown); got != "Migrated user "+unknown+"|false" {
		t.Fatalf("placeholder %s", got)
	}
	if c := tt.userCounts(l); c.Placeholders != 1 || c.Codes["user-placeholder"] != 1 || len(c.CreatedUsers) != 1 {
		t.Fatalf("counts %+v", c)
	}
}

func TestQueueOwnerMapped(t *testing.T) {
	tt := newTestTenant(t)
	queue, bare := sfID("00G000000000Qu1"), sfID("00G000000000Qu2")
	in, _ := writeCSVs(t, map[string]string{
		"Group.csv":   "Id,Name,DeveloperName,Type,RelatedId\n" + queue + ",Support,Support,Queue,\n",
		"Account.csv": "Id,Name,OwnerId\n" + sfID("001000000000Ac1") + ",A," + queue + "\n" + sfID("001000000000Ac2") + ",B," + bare + "\n",
	})
	l := tt.loader(in, "h", Options{})
	tt.mustLoadUsers(l)
	for _, q := range []string{queue, bare} {
		if got, _ := tt.mapped(l, q); got != tt.admin {
			t.Fatalf("queue %s owner maps to %s, want the acting user", q, got)
		}
	}
	if c := tt.userCounts(l); c.Codes["owner-queue-mapped"] != 2 {
		t.Fatalf("counts %+v", c)
	}
	if n := tt.count("SELECT count(*) FROM sc_setup.groups WHERE tenant_id=$1 AND name='Support'"); n != 0 {
		t.Fatal("a queue was created as a group")
	}
}

func TestProfileMappedByName(t *testing.T) {
	tt := newTestTenant(t)
	p1, p2 := sfID("00e000000000Pr1"), sfID("00e000000000Pr2")
	// Metadata names some standard profiles by another name than their rows.
	p3, p4 := sfID("00e000000000Pr3"), sfID("00e000000000Pr4")
	contract := tt.newID("00e")
	tt.inTx(func(tx pgx.Tx) {
		set := tt.newID("0PS")
		for _, q := range []string{"INSERT INTO sc_setup.profiles(id,tenant_id,name,permission_set_id) VALUES($3,$2,'ContractManager',$1)",
			"INSERT INTO sc_setup.permission_sets(id,tenant_id,name,label,is_owned_by_profile,profile_id) VALUES($1,$2,'XCM','ContractManager',true,$3)"} {
			if _, err := tx.Exec(tt.ctx, q, set, tt.tenant, contract); err != nil {
				t.Fatal(err)
			}
		}
	})
	s1, s2 := sfID("005000000000Pf1"), sfID("005000000000Pf2")
	in, _ := writeCSVs(t, map[string]string{
		"Profile.csv": "Id,Name\n" + p1 + ",standard user\n" + p2 + ",Gone Profile\n" + p3 + ",Contract Manager\n" + p4 + ",Minimum Access - Salesforce\n",
		"User.csv": userHeader + userRow(s1, tt.tenant+".p1@example.invalid", "p1@example.invalid", p1) +
			userRow(s2, tt.tenant+".p2@example.invalid", "p2@example.invalid", p2),
	})
	l := tt.loader(in, "h", Options{})
	tt.mustLoadUsers(l)
	standard := tt.text("SELECT id FROM sc_setup.profiles WHERE tenant_id=$1 AND name='Standard User'")
	least := tt.text("SELECT id FROM sc_setup.profiles WHERE tenant_id=$1 AND name='Minimum Access'")
	for source, want := range map[string]string{p3: contract, p4: least} {
		if got, _ := tt.mapped(l, source); got != want {
			t.Errorf("standard profile %s: %s, want %s", source, got, want)
		}
	}
	if got, _ := tt.mapped(l, p1); got != standard {
		t.Fatalf("profile by name: %s, want %s", got, standard)
	}
	if got, _ := tt.mapped(l, p2); got != least {
		t.Fatalf("unmatched profile: %s, want Minimum Access %s", got, least)
	}
	if got := tt.text("SELECT profile_id FROM sc_setup.users WHERE tenant_id=$1 AND id=$2", s1); got != standard {
		t.Fatalf("user profile %s", got)
	}
	if got := tt.text("SELECT profile_id FROM sc_setup.users WHERE tenant_id=$1 AND id=$2", s2); got != least {
		t.Fatalf("fallback user profile %s", got)
	}
	if c := tt.userCounts(l); c.Codes["profile-mapped"] != 1 {
		t.Fatalf("counts %+v", c)
	}
}

func TestNaturalKeysMapped(t *testing.T) {
	tt := newTestTenant(t)
	rt := tt.newID("012")
	tt.exec(`INSERT INTO sc_setup.record_types(id,tenant_id,sobject_type,developer_name,name,created_by,modified_by) VALUES($1,$2,'Account','Partner','Partner',$3,$3)`, rt, tt.tenant, tt.admin)
	srcRT, srcPB, srcLS, srcStage := sfID("012000000000Rt1"), sfID("01s000000000Pb1"), sfID("01J000000000Ls1"), sfID("01J000000000St1")
	r1, r2, g1 := sfID("00E000000000Ro1"), sfID("00E000000000Ro2"), sfID("00G000000000Gr1")
	in, _ := writeCSVs(t, map[string]string{
		"RecordType.csv":       "Id,SobjectType,DeveloperName,Name\n" + srcRT + ",Account,partner,Partner\n" + sfID("012000000000Rt2") + ",Account,Missing,Missing\n",
		"Pricebook2.csv":       "Id,Name,IsStandard\n" + srcPB + ",Standard,true\n" + sfID("01s000000000Pb2") + ",Other,false\n",
		"LeadStatus.csv":       "Id,ApiName,MasterLabel\n" + srcLS + ",Working,Contacted\n",
		"OpportunityStage.csv": "Id,ApiName,MasterLabel\n" + srcStage + ",Nope,Prospecting\n",
		"UserRole.csv":         "Id,Name,DeveloperName,ParentRoleId\n" + r2 + ",Rep,Rep," + r1 + "\n" + r1 + ",Boss,Boss,\n",
		"Group.csv":            "Id,Name,DeveloperName,Type,RelatedId\n" + g1 + ",Team,Team,Regular,\n",
	})
	l := tt.loader(in, "h", Options{})
	tt.mustLoadUsers(l)
	if got, object := tt.mapped(l, srcRT); got != rt || object != "RecordType" {
		t.Fatalf("record type %s %s", got, object)
	}
	if n := tt.count("SELECT count(*) FROM sc_load.id_map WHERE tenant_id=$1 AND object IN ('RecordType','Pricebook2')"); n != 2 {
		t.Fatalf("record type and price book rows %d, want 2 (no row for the unmatched or non-standard)", n)
	}
	if got, _ := tt.mapped(l, srcPB); got != tt.text("SELECT id FROM public.pricebooks WHERE tenant_id=$1 AND is_standard") {
		t.Fatalf("standard price book %s", got)
	}
	if got, _ := tt.mapped(l, srcLS); got != tt.text("SELECT id FROM sc_setup.lead_statuses WHERE tenant_id=$1 AND api_name='Contacted'") {
		t.Fatalf("lead status %s", got)
	}
	if got, _ := tt.mapped(l, srcStage); got != tt.text("SELECT id FROM sc_setup.opportunity_stages WHERE tenant_id=$1 AND master_label='Prospecting'") {
		t.Fatalf("stage by label %s", got)
	}
	boss, _ := tt.mapped(l, r1)
	rep, _ := tt.mapped(l, r2)
	if got := tt.text("SELECT coalesce(parent_role_id,'') FROM sc_setup.user_roles WHERE tenant_id=$1 AND id=$2", rep); got != boss {
		t.Fatalf("created role parent %s, want %s", got, boss)
	}
	if got, _ := tt.mapped(l, g1); got != tt.text("SELECT id FROM sc_setup.groups WHERE tenant_id=$1 AND developer_name='Team'") {
		t.Fatalf("public group %s", got)
	}
}

func TestUsersPhaseIdempotent(t *testing.T) {
	tt := newTestTenant(t)
	s1, unknown := sfID("005000000000Id1"), sfID("005000000000Id2")
	files := map[string]string{
		"User.csv":    userHeader + userRow(s1, tt.tenant+".i1@example.invalid", "i1@example.invalid", ""),
		"Account.csv": "Id,Name,OwnerId\n" + sfID("001000000000Ac1") + ",A," + unknown + "\n",
	}
	in, _ := writeCSVs(t, files)
	opts := Options{Tenant: tt.tenant, ActingUser: tt.login}
	first := New(tt.pool, testBinder{tt.pool}, opts)
	first.in = in
	run, unlock, err := OpenRun(tt.ctx, tt.pool, tt.tenant, "first", sfID("00D000000000001"), tt.login, opts)
	if err != nil {
		t.Fatal(err)
	}
	first.run = run
	t.Cleanup(unlock)
	tt.mustLoadUsers(first)
	tt.mustLoadUsers(first) // a completed phase is not run again
	unlock()
	before := tt.count("SELECT count(*) FROM sc_setup.users WHERE tenant_id=$1")
	if err = Abandon(tt.ctx, tt.pool, tt.tenant); err != nil {
		t.Fatal(err)
	}
	// Another input from the same org: every user is already mapped.
	second := tt.loader(in, "second", Options{})
	tt.mustLoadUsers(second)
	if after := tt.count("SELECT count(*) FROM sc_setup.users WHERE tenant_id=$1"); after != before {
		t.Fatalf("users %d after a second run, %d before", after, before)
	}
	if c := tt.userCounts(second); c.Already != 2 || c.Created != 0 || c.Placeholders != 0 {
		t.Fatalf("second run counts %+v", c)
	}
}

// A skipped user stays with the acting user in a later run that has no
// users file and sees the user only in an owner column (an alias, not a run
// redirect).
func TestSkipAliasAcrossRuns(t *testing.T) {
	tt := newTestTenant(t)
	same, skipped := sfID("005000000000Ar1"), sfID("005000000000Ar2")
	first, _ := writeCSVs(t, map[string]string{"User.csv": userHeader +
		userRow(same, tt.login, tt.login, "") + // the acting user becomes an ID map target
		userRow(skipped, tt.tenant+".gone@example.invalid", "gone@example.invalid", "")})
	l := tt.loader(first, "first", Options{UsersFile: tt.usersFile("SourceUserId,Target\n" + skipped + ",skip\n")})
	tt.mustLoadUsers(l)
	if n := tt.count("SELECT count(*) FROM sc_load.id_alias WHERE tenant_id=$1 AND source_id=$2", skipped); n != 1 {
		t.Fatalf("aliases for the skipped user: %d", n)
	}
	tt.unlockAll()
	if err := Abandon(tt.ctx, tt.pool, tt.tenant); err != nil {
		t.Fatal(err)
	}
	second, _ := writeCSVs(t, map[string]string{"Account.csv": "Id,Name,OwnerId\n" + sfID("001000000000Ar1") + ",A," + skipped + "\n"})
	l2 := tt.loader(second, "second", Options{})
	tt.mustLoadUsers(l2)
	if got, _ := tt.mapped(l2, skipped); got != tt.admin {
		t.Fatalf("skipped user in the second run maps to %s, want the acting user", got)
	}
	if n := tt.count("SELECT count(*) FROM sc_setup.users WHERE tenant_id=$1 AND name LIKE 'Migrated user%'"); n != 0 {
		t.Fatalf("placeholders %d: the second run forgot the skip", n)
	}
}

// A role or public group an earlier run created and an administrator then
// renamed isn't created again by a later run.
func TestRenamedRoleAndGroupNotRecreated(t *testing.T) {
	tt := newTestTenant(t)
	role, group := sfID("00E000000000Rn1"), sfID("00G000000000Rn1")
	in, _ := writeCSVs(t, map[string]string{
		"UserRole.csv": "Id,Name,DeveloperName,ParentRoleId\n" + role + ",Boss,Boss,\n",
		"Group.csv":    "Id,Name,DeveloperName,Type,RelatedId\n" + group + ",Team,Team,Regular,\n",
	})
	l := tt.loader(in, "first", Options{})
	tt.mustLoadUsers(l)
	tt.exec("UPDATE sc_setup.user_roles SET developer_name='Chief',name='Chief' WHERE tenant_id=$1 AND developer_name='Boss'", tt.tenant)
	tt.exec("UPDATE sc_setup.groups SET developer_name='Crew',name='Crew' WHERE tenant_id=$1 AND developer_name='Team'", tt.tenant)
	roles := tt.count("SELECT count(*) FROM sc_setup.user_roles WHERE tenant_id=$1")
	groups := tt.count("SELECT count(*) FROM sc_setup.groups WHERE tenant_id=$1")
	tt.unlockAll()
	if err := Abandon(tt.ctx, tt.pool, tt.tenant); err != nil {
		t.Fatal(err)
	}
	tt.mustLoadUsers(tt.loader(in, "second", Options{}))
	if n := tt.count("SELECT count(*) FROM sc_setup.user_roles WHERE tenant_id=$1"); n != roles {
		t.Fatalf("roles %d, %d before: a renamed role was created again", n, roles)
	}
	if n := tt.count("SELECT count(*) FROM sc_setup.groups WHERE tenant_id=$1"); n != groups {
		t.Fatalf("groups %d, %d before: a renamed group was created again", n, groups)
	}
}

// Plan 124: a created user keeps the source's Federation ID. One that is
// taken, also in another case, is left out and counted.
func TestLoadUsersFederationID(t *testing.T) {
	tt := newTestTenant(t)
	tt.exec("UPDATE sc_setup.users SET federation_identifier='Taken@example.invalid' WHERE tenant_id=$1 AND id=$2", tt.tenant, tt.admin)
	ids := []string{sfID("005000000000Fe1"), sfID("005000000000Fe2"), sfID("005000000000Fe3"), sfID("005000000000Fe4")}
	body := strings.TrimSuffix(userHeader, "\n") + ",FederationIdentifier\n"
	for i, fed := range []string{"ada@example.invalid", "ADA@example.invalid", "taken@example.invalid", strings.Repeat("x", 513)} {
		name := tt.tenant + ".fed" + string(rune('a'+i)) + "@example.invalid"
		body += strings.TrimSuffix(userRow(ids[i], name, name, ""), "\n") + "," + fed + "\n"
	}
	in, _ := writeCSVs(t, map[string]string{"User.csv": body})
	l := tt.loader(in, "h", Options{})
	tt.mustLoadUsers(l)
	for i, want := range []string{"ada@example.invalid", "", "", ""} {
		if got := tt.text("SELECT coalesce(federation_identifier,'') FROM sc_setup.users WHERE tenant_id=$1 AND id=$2", ids[i]); got != want {
			t.Errorf("user %d has %q, want %q", i, got, want)
		}
	}
	if c := tt.userCounts(l); c.Created != 4 || c.Codes["user-federation-id-dropped"] != 3 {
		t.Fatalf("counts %+v", c)
	}
}
