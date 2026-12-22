package platform

import (
	"fmt"
	"testing"
	"time"
)

func TestTerritoryRunWaitsForAccountSave(t *testing.T) {
	f := newWriteFixture(t)
	m := newTerritoryModel(t, f)
	rule := f.created("ObjectTerritory2AssignmentRule", fmt.Sprintf(`{"MasterLabel":"CA","DeveloperName":"CA","Territory2ModelId":%q}`, m.model))
	f.created("ObjectTerritory2AssignmentRuleItem", fmt.Sprintf(`{"RuleId":%q,"SortOrder":1,"Field":"BillingState","Operation":"equals","Value":"CA"}`, rule))
	f.created("RuleTerritory2Association", fmt.Sprintf(`{"RuleId":%q,"Territory2Id":%q}`, rule, m.california))
	if code, body := f.do("PATCH", "sobjects/ObjectTerritory2AssignmentRule/"+rule, `{"IsActive":true}`, false); code != 204 {
		t.Fatal(code, body)
	}
	account := f.created("Account", `{"Name":"T82 Pending","BillingState":"CA"}`)
	m.activate(t, f)
	ctx := t.Context()
	tx, err := f.s.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	var pid int
	// Hold the new account value uncommitted while the run reaches this row.
	if err = tx.QueryRow(ctx, "UPDATE public.accounts SET billing_state='NV' WHERE tenant_id=$1 AND id=$2 RETURNING pg_backend_pid()", f.tenant, account).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	done := make(chan int, 1)
	go func() { code, _ := f.do("POST", "candidate/territories/runRules", "", false); done <- code }()
	deadline := time.After(time.Minute)
	for {
		var blocked bool
		if err = f.s.pool.QueryRow(ctx, "SELECT EXISTS(SELECT FROM pg_stat_activity WHERE $1=ANY(pg_blocking_pids(pid)))", pid).Scan(&blocked); err != nil {
			t.Fatal(err)
		}
		if blocked {
			break
		}
		select {
		case code := <-done:
			t.Fatalf("run finished before the account save: %d", code)
		case <-deadline:
			t.Fatal("run did not reach the locked account")
		case <-time.After(25 * time.Millisecond):
		}
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if code := <-done; code != 200 {
		t.Fatal(code)
	}
	if n := f.setupCount("SELECT count(*) FROM sc_setup.object_territory2_associations WHERE tenant_id=$1 AND object_id=$2", account); n != 0 {
		t.Fatal("rule used the old account value")
	}
}

func TestTerritoryClosureRebuilds(t *testing.T) {
	f := newWriteFixture(t)
	// Rebuilding replaces every principal row. Compare transaction IDs, not elapsed time.
	version := func() int {
		return f.setupCount("SELECT xmin::text::bigint FROM sc_sharing.user_principals WHERE tenant_id=$1 AND user_id=$2 AND principal_id=$2", f.user)
	}
	before := version()
	m := newTerritoryModel(t, f)
	f.created("UserTerritory2Association", fmt.Sprintf(`{"UserId":%q,"Territory2Id":%q}`, f.user, m.west))
	if version() != before {
		t.Fatal("planning rebuilt sharing")
	}
	m.activate(t, f)
	active := version()
	if active == before {
		t.Fatal("activation did not rebuild sharing")
	}
	patch := func(body string) {
		t.Helper()
		if code, result := f.do("PATCH", "sobjects/Territory2/"+m.california, body, false); code != 204 {
			t.Fatal(code, result)
		}
	}
	patch(fmt.Sprintf(`{"Name":"South","AccountAccessLevel":"Read","ParentTerritory2Id":%q}`, m.west))
	if version() != active {
		t.Fatal("unchanged hierarchy rebuilt sharing")
	}
	patch(`{"ParentTerritory2Id":null}`)
	if version() == active {
		t.Fatal("parent change did not rebuild sharing")
	}
}
