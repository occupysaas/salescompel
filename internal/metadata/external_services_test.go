package metadata_test

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/extsvc"
	"salescompel/internal/metadata"
	"salescompel/internal/openapi"
)

// serviceDoc is a small OpenAPI 3.0 document whose one operation, named op,
// answers a Thing.
func serviceDoc(op string) string {
	return `{"openapi":"3.0.3","info":{"title":"Things","version":"1"},"paths":{"/things":{"get":{"operationId":"` + op + `",` +
		`"responses":{"200":{"description":"ok","content":{"application/json":{"schema":{"$ref":"#/components/schemas/Thing"}}}}}}}},` +
		`"components":{"schemas":{"Thing":{"type":"object","properties":{"name":{"type":"string"}}}}}}`
}

// inTenant runs fn in a transaction scoped to tenant and commits it.
func inTenant(t *testing.T, p *pgxpool.Pool, tenant string, fn func(pgx.Tx)) {
	t.Helper()
	ctx := context.Background()
	tx, err := p.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", tenant); err != nil {
		t.Fatal(err)
	}
	fn(tx)
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
}

// storeService converts src, models it with the operations active named
// active, and stores it as the registration name of tenant, as a deploy
// does (without the deploy's revision bumps, which the catalog load doesn't
// read for registrations).
func storeService(t *testing.T, p *pgxpool.Pool, tenant, name, status, src string, active ...string) extsvc.Saved {
	t.Helper()
	res, err := openapi.Convert([]byte(src), openapi.Options{})
	if err != nil {
		t.Fatalf("Convert: %v", err)
	}
	if len(res.Blockers) > 0 {
		t.Fatalf("Convert: blockers %+v", res.Blockers)
	}
	on := map[string]bool{}
	for _, a := range active {
		on[a] = true
	}
	m, blockers, err := extsvc.Build(extsvc.Registration{Name: name, SourceVersion: res.SourceVersion, Active: on}, res.Document)
	if err != nil || m == nil || len(blockers) > 0 {
		t.Fatalf("Build: %v %+v", err, blockers)
	}
	ops := make([]extsvc.OperationSetting, 0, len(m.Operations))
	for _, o := range m.Operations {
		ops = append(ops, extsvc.OperationSetting{Name: o.Name, Active: o.Active})
	}
	w := extsvc.Write{Tenant: tenant, Name: name, Label: name, NamedCredential: "Api", Status: status,
		ProviderType: extsvc.ProviderCustom, SystemVersion: 9, Source: []byte(src), Document: res.Document,
		SourceVersion: res.SourceVersion, SourceFormat: res.SourceFormat, Properties: m.Properties, Operations: ops}
	var saved extsvc.Saved
	inTenant(t, p, tenant, func(tx pgx.Tx) {
		if saved, err = extsvc.Store(context.Background(), tx, w); err != nil {
			t.Fatal(err)
		}
	})
	return saved
}

// loadCatalog loads tenant's catalog snapshot.
func loadCatalog(t *testing.T, p *pgxpool.Pool, tenant string) metadata.Snapshot {
	t.Helper()
	var snap metadata.Snapshot
	inTenant(t, p, tenant, func(tx pgx.Tx) {
		var err error
		if snap, err = metadata.Load(context.Background(), tx, tenant); err != nil {
			t.Fatal(err)
		}
	})
	return snap
}

// operationOf returns the operation of m named name.
func operationOf(m *extsvc.Model, name string) (extsvc.Operation, bool) {
	for _, o := range m.Operations {
		if o.Name == name {
			return o, true
		}
	}
	return extsvc.Operation{}, false
}

// seamCalls counts, by registration id, the document reads and the build
// failures logged for one tenant.
type seamCalls struct {
	mu              sync.Mutex
	fetched, failed map[string]int
}

// watchSeams counts the seam calls for tenant until the test ends; calls
// for other tenants are not counted. The test must not run in parallel.
func watchSeams(t *testing.T, tenant string) *seamCalls {
	c := &seamCalls{fetched: map[string]int{}, failed: map[string]int{}}
	t.Cleanup(metadata.WatchExternalServiceSeams(func(ten, id string) {
		if ten == tenant {
			c.mu.Lock()
			c.fetched[id]++
			c.mu.Unlock()
		}
	}, func(ten, id string, _ int64) {
		if ten == tenant {
			c.mu.Lock()
			c.failed[id]++
			c.mu.Unlock()
		}
	}))
	return c
}

// counts returns the document reads and the logged failures of id.
func (c *seamCalls) counts(id string) (fetched, failed int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.fetched[id], c.failed[id]
}

// TestExternalServiceSnapshot: the registrations in a tenant's catalog
// snapshot, on one tenant: none, a warm load that reads no document, a
// revision bump that reads it once, an Incomplete registration without
// active operations, and registrations that don't build, left out and
// logged once.
func TestExternalServiceSnapshot(t *testing.T) {
	p := catalogPool(t)
	ctx := context.Background()
	tenant := fmt.Sprintf("extsvc%d", time.Now().UnixNano())
	seed(t, p, tenant)
	calls := watchSeams(t, tenant)

	t.Run("none", func(t *testing.T) {
		snap := loadCatalog(t, p, tenant)
		if snap.ExternalServices != nil {
			t.Fatalf("%+v", snap.ExternalServices)
		}
		if _, ok := snap.ExternalService("x"); ok {
			t.Fatal("a registration that doesn't exist was found")
		}
	})

	var things extsvc.Saved
	t.Run("warm", func(t *testing.T) {
		things = storeService(t, p, tenant, "Things", extsvc.StatusComplete, serviceDoc("listThings"), "listThings")
		first := loadCatalog(t, p, tenant)
		if len(first.ExternalServices) != 1 {
			t.Fatalf("%+v", first.ExternalServices)
		}
		if _, ok := first.ExternalServices["things"]; !ok {
			t.Fatal("not keyed by the folded name")
		}
		svc, ok := first.ExternalService("tHiNgS")
		if !ok || svc.ID != things.ID || svc.Name != "Things" || svc.Revision != things.Revision || svc.NamedCredential != "Api" ||
			svc.Status != extsvc.StatusComplete || svc.ProviderType != extsvc.ProviderCustom || svc.Model == nil {
			t.Fatalf("%+v", svc)
		}
		if op, ok := operationOf(svc.Model, "listThings"); !ok || !op.Active {
			t.Fatalf("%+v", svc.Model.Operations)
		}
		if fetched, _ := calls.counts(things.ID); fetched != 1 {
			t.Fatalf("the first load read the document %d times", fetched)
		}
		second := loadCatalog(t, p, tenant)
		again, ok := second.ExternalService("THINGS")
		if !ok || again.Model != svc.Model {
			t.Fatal("the warm load did not use the cached model")
		}
		if fetched, _ := calls.counts(things.ID); fetched != 1 {
			t.Fatalf("a warm load read the document (%d reads)", fetched)
		}
	})

	t.Run("revision", func(t *testing.T) {
		bumped := storeService(t, p, tenant, "Things", extsvc.StatusComplete, serviceDoc("listItems"), "listItems")
		if bumped.ID != things.ID || bumped.Revision <= things.Revision {
			t.Fatalf("%+v after %+v", bumped, things)
		}
		for i := 0; i < 2; i++ {
			svc, ok := loadCatalog(t, p, tenant).ExternalService("Things")
			if !ok || svc.Revision != bumped.Revision {
				t.Fatalf("%+v", svc)
			}
			if _, ok := operationOf(svc.Model, "listItems"); !ok {
				t.Fatalf("the new revision's model is missing: %+v", svc.Model.Operations)
			}
			if _, ok := operationOf(svc.Model, "listThings"); ok {
				t.Fatal("the old revision's model was served")
			}
			if fetched, _ := calls.counts(things.ID); fetched != 2 {
				t.Fatalf("load %d: %d reads of the document, want 2 in all", i, fetched)
			}
		}
	})

	t.Run("incomplete", func(t *testing.T) {
		pending := storeService(t, p, tenant, "Pending", extsvc.StatusIncomplete, serviceDoc("getPending"), "getPending")
		inTenant(t, p, tenant, func(tx pgx.Tx) {
			var active bool
			if err := tx.QueryRow(ctx, "SELECT active FROM sc_setup.external_service_operations WHERE tenant_id=$1 AND registration_id=$2",
				tenant, pending.ID).Scan(&active); err != nil || !active {
				t.Fatalf("the operation is not stored active: %v %v", active, err)
			}
		})
		svc, ok := loadCatalog(t, p, tenant).ExternalService("pending")
		if !ok || svc.Status != extsvc.StatusIncomplete {
			t.Fatalf("%+v", svc)
		}
		op, ok := operationOf(svc.Model, "getPending")
		if !ok || op.Active {
			t.Fatalf("an Incomplete registration has an active operation: %+v", svc.Model.Operations)
		}
	})

	t.Run("build failure", func(t *testing.T) {
		broken := storeService(t, p, tenant, "Broken", extsvc.StatusComplete, serviceDoc("getBroken"), "getBroken")
		bound := storeService(t, p, tenant, "Bound", extsvc.StatusComplete, serviceDoc("getBound"), "getBound")
		inTenant(t, p, tenant, func(tx pgx.Tx) {
			if _, err := tx.Exec(ctx, `UPDATE sc_setup.external_service_registrations SET document='"x"' WHERE tenant_id=$1 AND id=$2`, tenant, broken.ID); err != nil {
				t.Fatal(err)
			}
			if _, err := tx.Exec(ctx, `UPDATE sc_setup.external_service_registrations SET service_binding='{"x":1}' WHERE tenant_id=$1 AND id=$2`, tenant, bound.ID); err != nil {
				t.Fatal(err)
			}
		})
		for i := 0; i < 2; i++ {
			snap := loadCatalog(t, p, tenant)
			if _, ok := snap.ExternalService("Broken"); ok {
				t.Fatal("a document that doesn't build is in the snapshot")
			}
			if _, ok := snap.ExternalService("Bound"); ok {
				t.Fatal("a service binding that doesn't parse is in the snapshot")
			}
			if _, ok := snap.ExternalService("Things"); !ok {
				t.Fatal("a failure hid another registration")
			}
			if fetched, failed := calls.counts(broken.ID); fetched != 1 || failed != 1 {
				t.Fatalf("load %d, document: %d reads, %d logged", i, fetched, failed)
			}
			if fetched, failed := calls.counts(bound.ID); fetched != 0 || failed != 1 {
				t.Fatalf("load %d, binding: %d reads, %d logged", i, fetched, failed)
			}
		}
	})
}

// TestModelCacheByTenant (Review Focus 10): two tenants hold a registration
// of the same name, id and revision with different documents; each tenant's
// snapshot has its own model, also when the second load is served from the
// cache.
func TestModelCacheByTenant(t *testing.T) {
	p := catalogPool(t)
	ctx := context.Background()
	stamp := time.Now().UnixNano()
	a, b := fmt.Sprintf("extsvca%d", stamp), fmt.Sprintf("extsvcb%d", stamp)
	seed(t, p, a)
	seed(t, p, b)
	sa := storeService(t, p, a, "Orders", extsvc.StatusComplete, serviceDoc("listOrders"), "listOrders")
	sb := storeService(t, p, b, "Orders", extsvc.StatusComplete, serviceDoc("listInvoices"), "listInvoices")
	// Give B's registration A's id, so only the tenant tells the two apart.
	inTenant(t, p, b, func(tx pgx.Tx) {
		for _, step := range []struct {
			sql  string
			args []any
		}{
			{"DELETE FROM sc_setup.external_service_operations WHERE tenant_id=$1 AND registration_id=$2", []any{b, sb.ID}},
			{"UPDATE sc_setup.external_service_registrations SET id=$3 WHERE tenant_id=$1 AND id=$2", []any{b, sb.ID, sa.ID}},
			{"INSERT INTO sc_setup.external_service_operations(tenant_id,registration_id,name,active) VALUES($1,$2,'listInvoices',true)", []any{b, sa.ID}},
		} {
			if _, err := tx.Exec(ctx, step.sql, step.args...); err != nil {
				t.Fatal(err)
			}
		}
	})
	if sa.Revision != sb.Revision {
		t.Fatalf("revisions %d and %d", sa.Revision, sb.Revision)
	}
	for i := 0; i < 2; i++ {
		oa, okA := loadCatalog(t, p, a).ExternalService("Orders")
		ob, okB := loadCatalog(t, p, b).ExternalService("Orders")
		if !okA || !okB || oa.ID != sa.ID || ob.ID != sa.ID || oa.Model == ob.Model {
			t.Fatalf("load %d: %+v %+v", i, oa, ob)
		}
		if _, ok := operationOf(oa.Model, "listOrders"); !ok {
			t.Fatalf("load %d: tenant A's model is not its own: %+v", i, oa.Model.Operations)
		}
		if _, ok := operationOf(oa.Model, "listInvoices"); ok {
			t.Fatalf("load %d: tenant A sees tenant B's model", i)
		}
		if op, ok := operationOf(ob.Model, "listInvoices"); !ok || !op.Active {
			t.Fatalf("load %d: tenant B's model is not its own: %+v", i, ob.Model.Operations)
		}
		if _, ok := operationOf(ob.Model, "listOrders"); ok {
			t.Fatalf("load %d: tenant B sees tenant A's model", i)
		}
	}
}

// TestModelCacheRolledBackWrite: a catalog load inside a transaction that
// wrote a registration and then rolled back leaves nothing the next write of
// the same revision could be served from, and doesn't keep the committed
// version out of the cache (review of Task 15).
func TestModelCacheRolledBackWrite(t *testing.T) {
	p := catalogPool(t)
	ctx := context.Background()
	tenant := fmt.Sprintf("extsvcr%d", time.Now().UnixNano())
	seed(t, p, tenant)
	storeService(t, p, tenant, "Orders", extsvc.StatusComplete, serviceDoc("listOrders"), "listOrders")
	write := func(tx pgx.Tx, op string) extsvc.Saved {
		t.Helper()
		res, err := openapi.Convert([]byte(serviceDoc(op)), openapi.Options{})
		if err != nil {
			t.Fatal(err)
		}
		m, _, err := extsvc.Build(extsvc.Registration{Name: "Orders", SourceVersion: res.SourceVersion, Active: map[string]bool{op: true}}, res.Document)
		if err != nil {
			t.Fatal(err)
		}
		saved, err := extsvc.Store(ctx, tx, extsvc.Write{Tenant: tenant, Name: "Orders", Label: "Orders", NamedCredential: "Api",
			Status: extsvc.StatusComplete, ProviderType: extsvc.ProviderCustom, SystemVersion: 9, Source: []byte(serviceDoc(op)),
			Document: res.Document, SourceVersion: res.SourceVersion, SourceFormat: res.SourceFormat, Properties: m.Properties,
			Operations: []extsvc.OperationSetting{{Name: op, Active: true}}})
		if err != nil {
			t.Fatal(err)
		}
		return saved
	}
	tx, err := p.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", tenant); err != nil {
		t.Fatal(err)
	}
	lost := write(tx, "listLost")
	snap, err := metadata.Load(ctx, tx, tenant)
	if err != nil {
		t.Fatal(err)
	}
	if svc, ok := snap.ExternalService("Orders"); !ok {
		t.Fatal("the uncommitted registration is not in its own transaction's snapshot")
	} else if _, ok := operationOf(svc.Model, "listLost"); !ok {
		t.Fatalf("the load inside the transaction built %+v", svc.Model.Operations)
	}
	if err = tx.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	// The committed version replaces the rolled-back one in the cache: two
	// loads read its document once.
	calls := watchSeams(t, tenant)
	for i := 0; i < 2; i++ {
		svc, ok := loadCatalog(t, p, tenant).ExternalService("Orders")
		if !ok || svc.Revision != lost.Revision-1 {
			t.Fatalf("load %d after the rollback: %+v", i, svc)
		}
		if _, ok := operationOf(svc.Model, "listOrders"); !ok {
			t.Fatalf("load %d after the rollback served %+v", i, svc.Model.Operations)
		}
	}
	if fetched, failed := calls.counts(lost.ID); fetched != 1 || failed != 0 {
		t.Fatalf("after the rollback: %d document reads, %d failures logged", fetched, failed)
	}
	var kept extsvc.Saved
	inTenant(t, p, tenant, func(tx pgx.Tx) { kept = write(tx, "listKept") })
	if kept.Revision != lost.Revision {
		t.Fatalf("revisions %d and %d: the test no longer reuses a revision", lost.Revision, kept.Revision)
	}
	svc, ok := loadCatalog(t, p, tenant).ExternalService("Orders")
	if !ok || svc.Revision != kept.Revision {
		t.Fatalf("%+v", svc)
	}
	if _, ok := operationOf(svc.Model, "listKept"); !ok {
		t.Fatalf("the rolled-back write's model was served: %+v", svc.Model.Operations)
	}
}
