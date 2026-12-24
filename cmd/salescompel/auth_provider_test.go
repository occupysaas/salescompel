package main

import (
	"bytes"
	"log"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"salescompel/internal/oidc/oidctest"
	"salescompel/internal/platform"
)

func TestAuthProviderCommand(t *testing.T) {
	adminFixture(t)
	if _, e := createUser(t); e != nil {
		t.Fatal(e)
	}
	tenant := os.Getenv("SALESCOMPEL_TENANT")
	name := "cli-" + strconv.FormatInt(time.Now().UnixNano(), 36)
	variable := "SALESCOMPEL_AUTH_SECRET_" + strings.ToUpper(strings.ReplaceAll(name, "-", "_"))
	t.Setenv(variable, oidctest.Secret)
	call := func(args ...string) (string, error) {
		t.Helper()
		var out bytes.Buffer
		e := dispatch(append([]string{"auth-provider"}, args...), &out)
		if strings.Contains(out.String(), oidctest.Secret) || e != nil && strings.Contains(e.Error(), oidctest.Secret) {
			t.Fatal("the secret was printed")
		}
		return out.String(), e
	}
	idp := oidctest.New(t)
	set := func(more ...string) (string, error) {
		return call(append([]string{"set", "--tenant", tenant, "--name", name, "--label", "Made up", "--issuer", idp.URL, "--client-id", oidctest.ClientID}, more...)...)
	}
	out, e := set("--match", "email")
	if e != nil || !strings.Contains(out, "/services/authcallback/"+name) || !strings.Contains(out, variable) {
		t.Fatal(out, e)
	}
	if out, e = call("list", "--tenant", tenant); e != nil || !strings.Contains(out, name) || !strings.Contains(out, "email") || !strings.Contains(out, idp.URL) {
		t.Fatal(out, e)
	}
	if out, e = call("check", "--tenant", tenant, "--name", name); e != nil || !strings.Contains(out, "secret") {
		t.Fatal(out, e)
	}
	s, e := platform.OpenOperator(t.Context(), os.Getenv("MIGRATION_DATABASE_URL"))
	if e != nil {
		t.Fatal(e)
	}
	defer s.Close()
	var lines bytes.Buffer
	log.SetOutput(&lines)
	defer log.SetOutput(os.Stderr)
	logAuthProviders(t.Context(), s)
	t.Setenv(variable, "")
	logAuthProviders(t.Context(), s)
	t.Setenv(variable, oidctest.Secret)
	if got := lines.String(); !strings.Contains(got, name+": on") || !strings.Contains(got, name+": off, "+variable+" is not set") || strings.Contains(got, oidctest.Secret) {
		t.Fatal(got)
	}
	idp.Issuer = idp.URL + "/"
	if out, e = call("check", "--tenant", tenant, "--name", name); e == nil || !strings.Contains(e.Error(), idp.URL+"/") {
		t.Fatal(out, e)
	}
	for _, args := range [][]string{{"disable"}, {"enable"}, {"remove"}} {
		if out, e = call(args[0], "--tenant", tenant, "--name", name); e != nil {
			t.Fatal(args, out, e)
		}
	}
	for what, args := range map[string][]string{
		"no subcommand": {}, "unknown": {"rename", "--tenant", tenant, "--name", name}, "check without a provider": {"check", "--tenant", tenant, "--name", name},
		"no name": {"enable", "--tenant", tenant}, "no tenant": {"list"}, "extra": {"list", "--tenant", tenant, "extra"}, "bad flag": {"set", "--secret", "x"},
		"bad name": {"set", "--tenant", tenant, "--name", "Bad", "--label", "x", "--issuer", idp.URL, "--client-id", "x"},
	} {
		if out, e = call(args...); e == nil {
			t.Errorf("%s: %s", what, out)
		}
	}
	if out, e = set("--match", "name"); e == nil {
		t.Fatal(out)
	}
}
