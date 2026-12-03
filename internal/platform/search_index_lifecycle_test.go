package platform

import (
	"context"
	"errors"
	"testing"

	"salescompel/internal/search"
)

func TestSearchBackfillUnprovisionedTenant(t *testing.T) {
	s := testStore(t)
	p, _ := principals(t, s)
	ctx := context.Background()
	tenant := p.Tenant + "-app"
	if _, e := s.pool.Exec(ctx, "INSERT INTO tenants(id) VALUES($1)", tenant); e != nil {
		t.Fatal(e)
	}
	defer s.pool.Exec(ctx, "DELETE FROM tenants WHERE id=$1", tenant)
	urls := limitedURLs(t)
	runtime, e := OpenRuntime(ctx, StoreConfig{urls[0], urls[1]})
	if e != nil {
		t.Fatal(e)
	}
	defer runtime.Close()
	// An OAuth app can create a tenant before it has a catalog. Startup should
	// leave it eligible for backfill when it is eventually provisioned.
	if e = runtime.BackfillSearch(ctx, nil); e != nil {
		t.Fatal(e)
	}
	var n int
	if e = s.pool.QueryRow(ctx, "SELECT count(*) FROM sc_search.backfill WHERE tenant_id=$1", tenant).Scan(&n); e != nil || n != 0 {
		t.Fatal(n, e)
	}
	p.Tenant = tenant
	if e = s.Provision(ctx, "token-"+tenant, p); e != nil {
		t.Fatal(e)
	}
	if _, e = s.pool.Exec(ctx, "INSERT INTO accounts(tenant_id,id,name) VALUES($1,'001000000009999AAA','Deferredmarker')", tenant); e != nil {
		t.Fatal(e)
	}
	if e = runtime.BackfillSearch(ctx, nil); e != nil {
		t.Fatal(e)
	}
	if !searchMatch(t, s, p, "001000000009999AAA", "Name", "Deferredmarker") {
		t.Fatal("later provisioning was not backfilled")
	}
}

func TestSearchIndexRuntimeRollback(t *testing.T) {
	s := testStore(t)
	p, other := principals(t, s)
	ctx := context.Background()
	urls := limitedURLs(t)
	runtime, e := OpenRuntime(ctx, StoreConfig{urls[0], urls[1]})
	if e != nil {
		t.Fatal(e)
	}
	defer runtime.Close()
	id, e := runtime.Create(ctx, p, "Account", map[string]any{"Name": "Originalmarker"})
	if e != nil {
		t.Fatal(e)
	}
	sentinel := errors.New("rollback")
	e = runtime.within(ctx, p, func(st *Store, p Principal) error {
		if e := st.Update(ctx, p, "Account", id, map[string]any{"Name": "Rolledmarker"}); e != nil {
			return e
		}
		if searchCount(t, st.tx, p.Tenant, id) == 0 {
			t.Fatal("runtime index absent")
		}
		return sentinel
	})
	if !errors.Is(e, sentinel) {
		t.Fatal(e)
	}
	if !searchMatch(t, s, p, id, "Name", "Originalmarker") || searchMatch(t, s, p, id, "Name", "Rolledmarker") {
		t.Fatal("update rollback changed index")
	}
	e = runtime.within(ctx, p, func(st *Store, p Principal) error {
		if e := st.Delete(ctx, p, "Account", id); e != nil {
			return e
		}
		if searchCount(t, st.tx, p.Tenant, id) != 0 {
			t.Fatal("runtime deletion left terms")
		}
		return sentinel
	})
	if !errors.Is(e, sentinel) {
		t.Fatal(e)
	}
	if !searchMatch(t, s, p, id, "Name", "Originalmarker") {
		t.Fatal("delete rollback lost terms")
	}
	e = runtime.within(ctx, other, func(st *Store, p Principal) error {
		if searchCount(t, st.tx, p.Tenant, id) != 0 {
			t.Fatal("cross tenant term read")
		}
		return search.Remove(ctx, st.tx, p.Tenant, []string{id})
	})
	if e != nil {
		t.Fatal(e)
	}
	if !searchMatch(t, s, p, id, "Name", "Originalmarker") {
		t.Fatal("cross tenant remove lost terms")
	}
}
