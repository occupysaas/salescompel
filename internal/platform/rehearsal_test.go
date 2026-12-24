package platform

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"
)

func rehearsalTenant(t *testing.T, s *Store) (tenant, admin string) {
	t.Helper()
	tenant = fmt.Sprintf("rehearsal%d", time.Now().UnixNano())
	admin, err := s.CreateRehearsalTenant(t.Context(), tenant)
	if err != nil {
		t.Fatal(err)
	}
	return tenant, admin
}

func TestCreateRehearsalTenant(t *testing.T) {
	s := testStore(t)
	ctx := t.Context()
	tenant, admin := rehearsalTenant(t, s)
	t.Cleanup(func() { s.pool.Exec(context.Background(), "DELETE FROM tenants WHERE id=$1", tenant) })
	if want := "rehearsal-admin@" + tenant + ".invalid"; admin != want {
		t.Fatalf("administrator %q, want %q", admin, want)
	}
	marked := func(id string) (v bool) {
		t.Helper()
		if err := s.pool.QueryRow(ctx, "SELECT rehearsal FROM public.tenants WHERE id=$1", id).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	if !marked(tenant) {
		t.Fatal("tenant is not marked")
	}
	var n int
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM sc_setup.users u JOIN sc_setup.profiles p ON p.tenant_id=u.tenant_id AND p.id=u.profile_id
		WHERE u.tenant_id=$1 AND u.is_active AND u.username=$2 AND p.name='System Administrator'`, tenant, admin).Scan(&n); err != nil || n != 1 {
		t.Fatal(n, err)
	}
	if _, err := s.CreateRehearsalTenant(ctx, tenant); !errors.Is(err, ErrTenantExists) {
		t.Fatal(err)
	}
	ordinary := dryTenant(t, s).Tenant
	if _, err := s.CreateRehearsalTenant(ctx, ordinary); !errors.Is(err, ErrTenantExists) {
		t.Fatal(err)
	}
	if marked(ordinary) {
		t.Fatal("an ordinary tenant was marked")
	}
}
