package formula

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
	"salescompel/internal/recordid"
)

func standardSnapshot() *metadata.Snapshot {
	return &metadata.Snapshot{Tenant: "globals", Objects: metadata.StandardObjects()}
}

func TestParseGlobalReferences(t *testing.T) {
	for _, src := range []string{"$User.Id", "$Organization.Name", "$System.OriginDateTime", "$User.Manager.Name", "$Setup.X__c . Y__c"} {
		want := strings.Split(strings.ReplaceAll(src[1:], " ", ""), ".")
		g, ok := parsed(t, src).(*Global)
		if !ok || !slices.Equal(g.Parts, want) || g.Pos() != (Pos{1, 1}) {
			t.Fatalf("%s: %#v", src, g)
		}
	}
	b := parsed(t, "1 + $User.Id").(*Binary)
	if g := b.R.(*Global); g.Pos() != (Pos{1, 5}) {
		t.Fatal(g.Pos())
	}
	for _, src := range []string{"$", "$User", "$User.", "$ User.Id", "$1", "$.Id", "1 + $"} {
		if n, p := Parse(src); n != nil || len(p) != 1 || p[0].Code != CodeSyntax {
			t.Errorf("Parse(%q) = %v, %v", src, n, p)
		}
	}
}

func TestGlobalRefusals(t *testing.T) {
	for _, tc := range [][2]string{
		{"$User.Manager.Name", "Global $User.Manager.Name is not supported yet: relationship paths below a global"},
		{"$Setup.X__c.Y__c", "Global $Setup is not supported yet"},
		{"$Label.X", "Global $Label is not supported yet"},
		{"$Permission.X", "Global $Permission is not supported yet"},
		{"$Api.X", "Global $Api is not supported yet"},
		{"$Foo.Bar", "Global $Foo is not supported yet"},
		{"$ObjectType.Account", "Global $ObjectType is not supported yet"},
	} {
		for _, ctx := range []Context{ContextField, ContextValidation, ContextDefault} {
			p := Check(standardSnapshot(), "Account", tc[0], Options{Type: TAny, Context: ctx})
			if len(p) != 1 || p[0].Code != CodeUnsupportedFunction || p[0].Message != tc[1] || p[0].Pos != (Pos{1, 1}) {
				t.Fatalf("%s in %d: %v", tc[0], ctx, p)
			}
		}
	}
	for _, tc := range [][2]string{
		{"$User.NoSuchField", CodeUnknownField}, {"$System.Other", CodeUnknownField},
		{"$User.TimeZoneSidKey", CodePicklistUsage}, {"$Organization.TimeZoneSidKey", CodePicklistUsage},
	} {
		src := tc[0]
		p := Check(standardSnapshot(), "Account", src, Options{Type: TAny})
		if len(p) != 1 || p[0].Code != tc[1] || p[0].Pos != (Pos{1, strings.Index(src, ".") + 2}) {
			t.Fatalf("%s: %v", src, p)
		}
	}
	// A snapshot without the global's object refuses the global.
	if p := Check(probeSnapshot(), "Probe__c", "$Profile.Name", Options{Type: TAny}); len(p) != 1 || p[0].Code != CodeUnsupportedFunction || p[0].Message != "Global $Profile is not supported yet" {
		t.Fatal(p)
	}
	// A field without a column is refused.
	s := standardSnapshot()
	for i := range s.Objects {
		if s.Objects[i].Name == "User" {
			s.Objects[i].Fields = append(s.Objects[i].Fields, metadata.Field{Name: "Calc__c", Formula: &metadata.FormulaSpec{Source: "1"}, Options: metadata.Options{Kind: "Text"}})
		}
	}
	if p := Check(s, "Account", "$User.Calc__c", Options{Type: TAny}); len(p) != 1 || p[0].Code != CodeUnsupportedFieldType {
		t.Fatal(p)
	}
}

func TestGlobalTypesAndReads(t *testing.T) {
	for _, tc := range []struct {
		src   string
		typ   Type
		reads bool
	}{
		{"$User.IsActive", TBool, true}, {"$user.id", TText, true}, {"$Organization.Name", TText, true},
		{"$Profile.Name", TText, true}, {"$UserRole.Name", TText, true}, {"$System.OriginDateTime", TDateTime, false},
		{"TEXT($User.TimeZoneSidKey)", TText, true}, {"Name", TText, false},
	} {
		c, p := Compile(standardSnapshot(), "Account", tc.src, Options{Type: TAny})
		fieldReads := 0
		if tc.src == "Name" {
			fieldReads = 1
		}
		if len(p) > 0 || c.Type != tc.typ || c.ReadsUser != tc.reads || len(c.Reads) != fieldReads {
			t.Fatalf("%s: %+v %v", tc.src, c, p)
		}
	}
}

func TestDefaultContextRefusesFields(t *testing.T) {
	for _, src := range []string{"Name", "$User.Alias & Name", "LEN(Name)"} {
		p := Check(standardSnapshot(), "Account", src, Options{Type: TAny, Context: ContextDefault})
		if len(p) != 1 || p[0].Code != CodeFieldInDefault || p[0].Message != "Default values can't reference fields of the record" {
			t.Fatalf("%s: %v", src, p)
		}
	}
	for _, src := range []string{"$User.Id", "$Organization.Name & 'x'", "TODAY() + 1"} {
		if p := Check(standardSnapshot(), "Account", src, Options{Type: TAny, Context: ContextDefault}); len(p) > 0 {
			t.Fatalf("%s: %v", src, p)
		}
	}
	if p := Check(standardSnapshot(), "Account", "ISNEW()", Options{Type: TAny, Context: ContextDefault}); len(p) != 1 || p[0].Code != CodeFunctionContext {
		t.Fatal(p)
	}
}

func TestGlobalUnboundUser(t *testing.T) {
	s := standardSnapshot()
	c := checkedFor(t, s, "Account", "$User.Id", TText)
	r := NewTableResolver(s, "r", time.Time{}, time.UTC, 1)
	if _, err := c.SQL(r); err == nil || !strings.Contains(err.Error(), "no user is bound") {
		t.Fatal(err)
	}
	// EvalAll fails before it queries, through its embedded resolver.
	if _, err := EvalAll(t.Context(), nil, s, []*Checked{c}, "Account", Env{}, []WriteRow{{}}); err == nil || !strings.Contains(err.Error(), "no user is bound") {
		t.Fatal(err)
	}
	r = NewTableResolver(s, "r", time.Time{}, time.UTC, 1)
	r.BindUser("005000000000001AAA")
	sql, err := c.SQL(r)
	if err != nil || !strings.Contains(sql, `"sc_setup"."users" u WHERE u.tenant_id=$1::text AND u.id=$2::text`) || !slices.Equal(r.Args(), []any{"globals", "005000000000001AAA"}) {
		t.Fatal(sql, r.Args(), err)
	}
	// $Organization and $System read no user.
	for _, c := range []*Checked{checkedFor(t, s, "Account", "$Organization.Name", TText), checkedFor(t, s, "Account", "$System.OriginDateTime", TDateTime)} {
		if _, err := c.SQL(NewTableResolver(s, "r", time.Time{}, time.UTC, 1)); err != nil {
			t.Fatal(err)
		}
	}
}

// addGlobalUser adds a user of tenant with the given alias and role.
func addGlobalUser(t *testing.T, tx pgx.Tx, tenant, alias, role string) string {
	t.Helper()
	id, err := recordid.New("005")
	if err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("%s.%s@example.invalid", alias, tenant)
	if _, err = tx.Exec(t.Context(), "INSERT INTO public.users(id,tenant_id,username,username_canonical,password_hash,role) VALUES($1,$2,$3,$3,'','restricted')", id, tenant, name); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(t.Context(), `INSERT INTO sc_setup.users(id,tenant_id,username,username_canonical,last_name,alias,email,profile_id,time_zone_sid_key,locale_sid_key,language_locale_key,email_encoding_key,user_role_id)
		SELECT $1,$2,$3,$3,'Global',$4,$3,id,'America/Los_Angeles','en_US','en_US','UTF-8',NULLIF($5::text,'') FROM sc_setup.profiles WHERE tenant_id=$2 AND name='Standard User'`, id, tenant, name, alias, role); err != nil {
		t.Fatal(err)
	}
	return id
}

func addGlobalRole(t *testing.T, tx pgx.Tx, tenant, name string) string {
	t.Helper()
	id, err := recordid.New("00E")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(t.Context(), "INSERT INTO sc_setup.user_roles(id,tenant_id,name,developer_name) VALUES($1,$2,$3,$3)", id, tenant, name); err != nil {
		t.Fatal(err)
	}
	return id
}

func evalGlobal(t *testing.T, tx pgx.Tx, s *metadata.Snapshot, src string, typ Type, user string) Result {
	t.Helper()
	got, err := Eval(t.Context(), tx, s, checkedFor(t, s, probeObject, src, typ), probeObject, Env{User: user}, []map[string]any{{}})
	if err != nil || len(got) != 1 {
		t.Fatal(src, got, err)
	}
	return got[0]
}

func TestGlobalEvalSeeded(t *testing.T) {
	tx, tenant, s := newProbeTenant(t)
	role := addGlobalRole(t, tx, tenant, "Sales")
	user := addGlobalUser(t, tx, tenant, "alpha", role)
	noRole := addGlobalUser(t, tx, tenant, "beta", "")
	for _, tc := range []struct {
		src, user string
		typ       Type
		want      any
	}{
		{"$User.Alias", user, TText, "alpha"}, {"$User.Alias", noRole, TText, "beta"},
		{"$User.IsActive", user, TBool, true}, {"$User.Id", user, TText, user},
		{"$Profile.Name", user, TText, "Standard User"}, {"$UserRole.Name", user, TText, "Sales"},
		{"$UserRole.Name", noRole, TText, nil}, {"ISBLANK($UserRole.Name)", noRole, TBool, true},
		{"$Organization.Name", user, TText, tenant}, {"$Organization.Name & $User.Alias", noRole, TText, tenant + "beta"},
	} {
		if got := evalGlobal(t, tx, s, tc.src, tc.typ, tc.user); got != (Result{Value: tc.want}) {
			t.Errorf("%s as %s: %+v, want %v", tc.src, tc.user, got, tc.want)
		}
	}
	got := evalGlobal(t, tx, s, "$System.OriginDateTime", TDateTime, "")
	if at, ok := got.Value.(time.Time); !ok || got.Err || !at.Equal(time.Date(1900, 1, 1, 0, 0, 0, 0, time.UTC)) {
		t.Fatal(got)
	}
}

func TestGlobalEvalOtherTenant(t *testing.T) {
	tx, tenant, s := newProbeTenant(t)
	ctx := t.Context()
	other := tenant + "-other"
	if _, err := tx.Exec(ctx, "INSERT INTO tenants(id) VALUES($1)", other); err != nil {
		t.Fatal(err)
	}
	if _, err := metadata.SeedTenant(ctx, tx, other); err != nil {
		t.Fatal(err)
	}
	foreign := addGlobalUser(t, tx, other, "gamma", addGlobalRole(t, tx, other, "Foreign"))
	if _, err := tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", tenant); err != nil {
		t.Fatal(err)
	}
	// The other tenant's user id, bound in this tenant, reads nothing.
	for _, src := range []string{"$User.Alias", "$Profile.Name", "$UserRole.Name", "$User.Id"} {
		if got := evalGlobal(t, tx, s, src, TText, foreign); got != (Result{}) {
			t.Errorf("%s read %+v across tenants", src, got)
		}
	}
	if got := evalGlobal(t, tx, s, "$User.IsActive", TBool, foreign); got != (Result{}) {
		t.Errorf("IsActive read %+v across tenants", got)
	}
	if got := evalGlobal(t, tx, s, "$Organization.Name", TText, foreign); got != (Result{Value: tenant}) {
		t.Fatalf("organization %+v, want %s", got, tenant)
	}
}
