package main

import (
	"bytes"
	"context"
	"os"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// passwordHash reads a user's stored password hash by username.
func passwordHash(t *testing.T, pool *pgxpool.Pool, username string) string {
	t.Helper()
	var h string
	if e := pool.QueryRow(context.Background(), "SELECT password_hash FROM users WHERE username_canonical=lower($1)", username).Scan(&h); e != nil {
		t.Fatal(e)
	}
	return h
}

func createUser(t *testing.T) (string, error) {
	t.Helper()
	var out bytes.Buffer
	e := dispatch([]string{"user", "create"}, &out)
	return strings.TrimSpace(out.String()), e
}

// A second create with SALESCOMPEL_IF_EXISTS=keep leaves the user as it is
// and prints its id, so `docker compose up` can run again (D50-05).
func TestUserCreateKeepExisting(t *testing.T) {
	pool := adminFixture(t)
	first, e := createUser(t)
	if e != nil {
		t.Fatal(e)
	}
	hash := passwordHash(t, pool, os.Getenv("SALESCOMPEL_USERNAME"))
	t.Setenv("SALESCOMPEL_IF_EXISTS", "keep")
	t.Setenv("SALESCOMPEL_PASSWORD", "another-password")
	t.Setenv("SALESCOMPEL_USERNAME", strings.ToUpper(os.Getenv("SALESCOMPEL_USERNAME")))
	again, e := createUser(t)
	if e != nil || again != first {
		t.Fatalf("second create: %q %v, want %q", again, e, first)
	}
	if passwordHash(t, pool, os.Getenv("SALESCOMPEL_USERNAME")) != hash {
		t.Fatal("keep changed the password")
	}
}

// keep never reaches into another tenant: the username is taken there.
func TestUserCreateKeepOtherTenant(t *testing.T) {
	adminFixture(t)
	if _, e := createUser(t); e != nil {
		t.Fatal(e)
	}
	t.Setenv("SALESCOMPEL_IF_EXISTS", "keep")
	t.Setenv("SALESCOMPEL_TENANT", os.Getenv("SALESCOMPEL_TENANT")+"-other")
	if out, e := createUser(t); e == nil {
		t.Fatalf("create in another tenant: %q", out)
	}
}

func TestUserCreateIfExistsInvalid(t *testing.T) {
	adminFixture(t)
	t.Setenv("SALESCOMPEL_IF_EXISTS", "yes")
	if _, e := createUser(t); e == nil || e.Error() != "SALESCOMPEL_IF_EXISTS must be keep or empty" {
		t.Fatal(e)
	}
}

func TestUserCreateShortPassword(t *testing.T) {
	adminFixture(t)
	t.Setenv("SALESCOMPEL_PASSWORD", "11-chars-pw")
	if _, e := createUser(t); e == nil || e.Error() != "password must be at least 12 characters" {
		t.Fatal(e)
	}
}
