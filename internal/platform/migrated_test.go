package platform

import (
	"bytes"
	"context"
	"log"
	"strings"
	"testing"
)

func TestGetRemappedIDNamesNewID(t *testing.T) {
	const old = "001000000000001AAA"
	const kept = "001000000000002AAA"
	f := newLoadFixture(t, map[string]string{"Account.csv": loadAccounts})
	// A live account occupies the source ID, forcing the loader to remap it.
	f.exec("INSERT INTO public.accounts(tenant_id,id,name) VALUES($1,$2,'Original')", f.p.Tenant, old)
	if res, err := f.s.Load(f.ctx, f.opts()); err != nil || res.Exit != 0 {
		t.Fatalf("load: exit %d, error %v", res.Exit, err)
	}
	var target string
	if err := f.s.pool.QueryRow(f.ctx, "SELECT id FROM public.accounts WHERE tenant_id=$1 AND name='Acme'", f.p.Tenant).Scan(&target); err != nil || target == old {
		t.Fatalf("remapped account: %q, error %v", target, err)
	}

	urls := limitedURLs(t)
	s, err := OpenRuntime(f.ctx, StoreConfig{urls[0], urls[1]})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	h := NewHandler(s, "")
	base := apiBase + "sobjects/Account/"
	token := "token-" + f.p.Tenant
	if code, body, _ := apiCall(t, h, "GET", base+old, "", token); code != 200 || asMap(t, body)["Name"] != "Original" {
		t.Fatalf("live record must win: %d %v", code, body)
	}
	for _, id := range []string{old, kept} {
		if err := f.s.Delete(f.ctx, f.p, "Account", id); err != nil {
			t.Fatal(err)
		}
	}

	const plain = "The requested resource does not exist"
	want := plain + ". This record was migrated as " + target
	check := func(tenant, object, id, message string) {
		t.Helper()
		path := apiBase + "sobjects/" + object + "/" + id
		code, body, _ := apiCall(t, h, "GET", path, "", "token-"+tenant)
		if code != 404 || errorCode(body) != "NOT_FOUND" || asMap(t, body.([]any)[0])["message"] != message {
			t.Errorf("GET %s: got %d %v, want 404 NOT_FOUND %q", path, code, body, message)
		}
	}
	check(f.p.Tenant, "Account", old, want)
	check(f.p.Tenant, "Contact", old, plain)
	check(f.p.Tenant, "Account", old[:15], want)
	check(f.p.Tenant, "Account", "001000000000003AAA", plain)
	check(f.p.Tenant, "Account", kept[:15], plain)
	check(dryTenant(t, f.s).Tenant, "Account", old, plain)
	for _, method := range []string{"PATCH", "DELETE"} {
		code, body, _ := apiCall(t, h, method, base+old, `{"Name":"Edit"}`, token)
		wantFailure(t, method, code, body, 404, "ENTITY_IS_DELETED")
	}
	check(f.p.Tenant, "FlowVersionView", old, "Object not found")

	// A second source org mapped the same ID earlier.
	f.exec(`INSERT INTO sc_load.id_map(tenant_id,source_org,source_id,object,target_id,run_id,loaded_at)
		SELECT tenant_id,'other',source_id,object,'001000000000004AAA',run_id,loaded_at-interval '1 day'
		FROM sc_load.id_map WHERE tenant_id=$1 AND source_id=$2`, f.p.Tenant, old)
	check(f.p.Tenant, "Account", old, want)
	f.exec(`UPDATE sc_load.id_map SET loaded_at=loaded_at+interval '2 days'
		WHERE tenant_id=$1 AND source_org='other'`, f.p.Tenant)
	check(f.p.Tenant, "Account", old, plain+". This record was migrated as 001000000000004AAA")

	// At the same loaded_at, the smaller target ID wins.
	f.exec(`INSERT INTO sc_load.id_map(tenant_id,source_org,source_id,object,target_id,run_id,loaded_at)
		SELECT tenant_id,'third',source_id,object,'001000000000003AAA',run_id,loaded_at
		FROM sc_load.id_map WHERE tenant_id=$1 AND source_org='other' AND source_id=$2`, f.p.Tenant, old)
	check(f.p.Tenant, "Account", old, plain+". This record was migrated as 001000000000003AAA")

	t.Run("lookup failure", func(t *testing.T) {
		var out bytes.Buffer
		previous := log.Writer()
		log.SetOutput(&out)
		defer log.SetOutput(previous)

		// Cancel only the lookup, after the read has returned a 404.
		ctx, cancel := context.WithCancel(f.ctx)
		cancel()
		missing := problem(404, "NOT_FOUND", plain)
		if got := s.withMigrationHint(ctx, f.p, "Account", old, missing); got != missing {
			t.Errorf("lookup failure changed the 404: %v", got)
		}
		if !strings.Contains(out.String(), "migration lookup") {
			t.Errorf("missing lookup failure in log: %q", out.String())
		}
	})
}
