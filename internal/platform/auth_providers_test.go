package platform

import (
	"context"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func providerNames(t *testing.T, list []AuthProvider, e error) string {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
	var out []string
	for _, p := range list {
		state := "off"
		if p.Active {
			state = "on"
		}
		out = append(out, p.Name+":"+p.Label+":"+p.Match+":"+state)
	}
	return strings.Join(out, " ")
}

func TestAuthProviders(t *testing.T) {
	f, other := newWriteFixture(t), newWriteFixture(t)
	ctx := context.Background()
	// Names are unique on the server, so each run needs its own.
	name := "idp-" + strings.ToLower(strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, f.tenant))
	in := AuthProvider{Name: name, Tenant: f.tenant, Label: "One", Issuer: "https://idp.example.com/", ClientID: "app", Match: "sub"}
	if e := f.s.SetAuthProvider(ctx, in); e != nil {
		t.Fatal(e)
	}
	list := func() string {
		t.Helper()
		v, e := f.s.ListAuthProviders(ctx, f.tenant)
		return providerNames(t, v, e)
	}
	if got := list(); got != name+":One:sub:on" {
		t.Fatal(got)
	}
	taken := in
	taken.Tenant, taken.Label = other.tenant, "Stolen"
	if e := f.s.SetAuthProvider(ctx, taken); e == nil || strings.Contains(e.Error(), f.tenant) {
		t.Fatalf("a name of another organization: %v", e)
	}
	if e := f.s.EnableAuthProvider(ctx, other.tenant, name, false); e == nil {
		t.Fatal("disabled another organization's provider")
	}
	if e := f.s.RemoveAuthProvider(ctx, other.tenant, name); e == nil {
		t.Fatal("removed another organization's provider")
	}
	if e := f.s.EnableAuthProvider(ctx, f.tenant, name, false); e != nil {
		t.Fatal(e)
	}
	// A change keeps it off.
	in.Label, in.Match = "Two", "email"
	if e := f.s.SetAuthProvider(ctx, in); e != nil {
		t.Fatal(e)
	}
	if got := list(); got != name+":Two:email:off" {
		t.Fatal(got)
	}
	active := func() bool {
		t.Helper()
		v, e := f.s.ActiveAuthProviders(ctx)
		return strings.Contains(" "+providerNames(t, v, e), " "+name+":")
	}
	if active() {
		t.Fatal("a disabled provider is active")
	}
	if e := f.s.EnableAuthProvider(ctx, f.tenant, name, true); e != nil || !active() {
		t.Fatalf("enable: %v", e)
	}
	if e := f.s.RemoveAuthProvider(ctx, f.tenant, name); e != nil || list() != "" {
		t.Fatalf("remove: %v", e)
	}
	if e := f.s.RemoveAuthProvider(ctx, f.tenant, name); e == nil {
		t.Fatal("removed twice")
	}
	in.Tenant = f.tenant + "-missing"
	if e := f.s.SetAuthProvider(ctx, in); e == nil || !strings.Contains(e.Error(), "organization") {
		t.Fatalf("unknown organization: %v", e)
	}
}

func TestAuthProviderValidation(t *testing.T) {
	good := AuthProvider{Name: "idp", Tenant: "acme", Label: "IdP", Issuer: "https://idp.example.com", ClientID: "app", Match: "sub"}
	if e := good.Validate(); e != nil {
		t.Fatal(e)
	}
	for what, change := range map[string]func(*AuthProvider){
		"empty name": func(p *AuthProvider) { p.Name = "" }, "capital": func(p *AuthProvider) { p.Name = "Idp" },
		"digit first": func(p *AuthProvider) { p.Name = "1dp" }, "underscore": func(p *AuthProvider) { p.Name = "my_idp" },
		"slash": func(p *AuthProvider) { p.Name = "a/b" }, "new line": func(p *AuthProvider) { p.Name = "idp\n" },
		"long name": func(p *AuthProvider) { p.Name = "a" + strings.Repeat("b", 40) },
		"no tenant": func(p *AuthProvider) { p.Tenant = "" }, "no label": func(p *AuthProvider) { p.Label = " " },
		"long label": func(p *AuthProvider) { p.Label = strings.Repeat("x", 81) }, "label with a line break": func(p *AuthProvider) { p.Label = "a\nb" },
		"plain HTTP": func(p *AuthProvider) { p.Issuer = "http://idp.example.com" }, "no host": func(p *AuthProvider) { p.Issuer = "https://" },
		"query": func(p *AuthProvider) { p.Issuer += "/?a=b" }, "fragment": func(p *AuthProvider) { p.Issuer += "/#a" },
		"password in the issuer": func(p *AuthProvider) { p.Issuer = "https://a:b@idp.example.com" },
		"no client":              func(p *AuthProvider) { p.ClientID = "" }, "match": func(p *AuthProvider) { p.Match = "name" },
	} {
		p := good
		change(&p)
		if p.Validate() == nil {
			t.Errorf("%s accepted", what)
		}
	}
}

func TestSecretVariable(t *testing.T) {
	for name, want := range map[string]string{"my-idp": "SALESCOMPEL_AUTH_SECRET_MY_IDP", "a1": "SALESCOMPEL_AUTH_SECRET_A1"} {
		if got := SecretVariable(name); got != want {
			t.Errorf("%s: %s", name, got)
		}
	}
}

// The server reads providers with its identity login and can't change them;
// the records login can't even read them.
func TestRuntimeCannotChangeProviders(t *testing.T) {
	newWriteFixture(t)
	ctx := context.Background()
	refused := func(url, statement string, want bool) {
		t.Helper()
		pool, e := pgxpool.New(ctx, os.Getenv(url))
		if e != nil {
			t.Fatal(e)
		}
		defer pool.Close()
		if _, e = pool.Exec(ctx, statement); (e != nil) != want || want && !strings.Contains(e.Error(), "42501") {
			t.Errorf("%s: %s: %v", url, statement, e)
		}
	}
	refused("TEST_IDENTITY_URL", "SELECT name FROM public.auth_providers", false)
	refused("TEST_IDENTITY_URL", "UPDATE public.auth_providers SET active=true", true)
	refused("TEST_IDENTITY_URL", "DELETE FROM public.auth_providers", true)
	refused("TEST_IDENTITY_URL", "INSERT INTO public.auth_providers DEFAULT VALUES", true)
	refused("TEST_RECORDS_URL", "SELECT name FROM public.auth_providers", true)
	s, e := OpenRuntime(ctx, StoreConfig{RecordsURL: os.Getenv("TEST_RECORDS_URL"), IdentityURL: os.Getenv("TEST_IDENTITY_URL")})
	if e != nil {
		t.Fatal(e)
	}
	s.Close()
}
