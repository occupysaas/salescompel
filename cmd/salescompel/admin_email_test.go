package main

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"
)

// org set stores the email access level; an unset variable leaves it, and a
// value that isn't a level changes nothing.
func TestOrgSetEmailAccess(t *testing.T) {
	pool := adminFixture(t)
	var out bytes.Buffer
	if e := dispatch([]string{"user", "create"}, &out); e != nil {
		t.Fatal(e)
	}
	read := func() (level string) {
		if e := pool.QueryRow(context.Background(), "SELECT access_level FROM sc_flow.email_settings WHERE tenant_id=$1", os.Getenv("SALESCOMPEL_TENANT")).Scan(&level); e != nil {
			t.Fatal(e)
		}
		return level
	}
	if read() != "all" {
		t.Fatal(read())
	}
	for _, level := range []string{"none", "all", "system"} {
		t.Setenv("SALESCOMPEL_EMAIL_ACCESS", level)
		if e := dispatch([]string{"org", "set"}, &out); e != nil || read() != level {
			t.Fatal(level, e, read())
		}
	}
	t.Setenv("SALESCOMPEL_EMAIL_ACCESS", "")
	t.Setenv("SALESCOMPEL_DAILY_SINGLE_EMAILS", "20")
	if e := dispatch([]string{"org", "set"}, &out); e != nil || read() != "system" {
		t.Fatal(e, read())
	}
	for _, bad := range []string{"open", "ALL", " all"} {
		t.Setenv("SALESCOMPEL_EMAIL_ACCESS", bad)
		if e := dispatch([]string{"org", "set"}, &out); e == nil || !strings.Contains(e.Error(), "SALESCOMPEL_EMAIL_ACCESS") || read() != "system" {
			t.Fatalf("%q: %v %s", bad, e, read())
		}
	}
	t.Setenv("SALESCOMPEL_EMAIL_ACCESS", "none")
	t.Setenv("SALESCOMPEL_TENANT", os.Getenv("SALESCOMPEL_TENANT")+"-missing")
	if e := dispatch([]string{"org", "set"}, &out); e == nil {
		t.Fatal("a tenant that doesn't exist was accepted")
	}
}

// org set stores the daily list email maximum with the rules of single email,
// apart from it (D80-18).
func TestAdminDailyMassEmails(t *testing.T) {
	pool := adminFixture(t)
	var out bytes.Buffer
	if e := dispatch([]string{"user", "create"}, &out); e != nil {
		t.Fatal(e)
	}
	read := func() string {
		var s string
		if e := pool.QueryRow(context.Background(), "SELECT coalesce(daily_mass_emails::text,'none')||' '||coalesce(daily_single_emails::text,'none') FROM sc_catalog.settings WHERE tenant_id=$1", os.Getenv("SALESCOMPEL_TENANT")).Scan(&s); e != nil {
			t.Fatal(e)
		}
		return s
	}
	set := func(v string) error {
		t.Setenv("SALESCOMPEL_DAILY_MASS_EMAILS", v)
		return dispatch([]string{"org", "set"}, &out)
	}
	if read() != "none none" {
		t.Fatal(read())
	}
	if e := set("10"); e != nil || read() != "10 none" {
		t.Fatal(e, read())
	}
	for _, bad := range []string{"0", "-1", "abc", "1.5", "2147483648", "Default"} {
		if e := set(bad); e == nil || !strings.Contains(e.Error(), "SALESCOMPEL_DAILY_MASS_EMAILS") || read() != "10 none" {
			t.Fatalf("%q: %v %s", bad, e, read())
		}
	}
	t.Setenv("SALESCOMPEL_DAILY_SINGLE_EMAILS", "20")
	if e := set(""); e != nil || read() != "10 20" {
		t.Fatal(e, read())
	}
	t.Setenv("SALESCOMPEL_DAILY_SINGLE_EMAILS", "")
	if e := set("default"); e != nil || read() != "none 20" {
		t.Fatal(e, read())
	}
}
