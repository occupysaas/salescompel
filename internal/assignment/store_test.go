package assignment

import (
	"context"
	"errors"
	"fmt"
	"os"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/metadata"
	"salescompel/internal/migration"
)

var tenantSeq atomic.Int64

func testPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("TEST_DATABASE_URL not set")
	}
	pool, err := pgxpool.New(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err = migration.Up(t.Context(), pool); err != nil {
		t.Fatal(err)
	}
	return pool
}

func tenantName() string {
	return fmt.Sprintf("assignment-%d-%d", time.Now().UnixNano(), tenantSeq.Add(1))
}

// addTenant inserts a tenant and its setup revision row (1) in tx, before
// the transaction takes a role.
func addTenant(t *testing.T, tx pgx.Tx, id string) {
	t.Helper()
	for _, q := range []string{"INSERT INTO tenants(id) VALUES($1)", "SELECT set_config('salescompel.tenant_id',$1,true)",
		"INSERT INTO sc_setup.revisions(tenant_id,revision) VALUES($1,1)"} {
		if _, err := tx.Exec(t.Context(), q, id); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
}

// ownerTx opens a transaction with n new tenants, as the owner role and
// scoped to the first tenant, as metadata.OwnerTx does. It is rolled back
// when the test ends.
func ownerTx(t *testing.T, n int) (pgx.Tx, []string) {
	t.Helper()
	pool := testPool(t)
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
	tenants := make([]string, n)
	for i := range tenants {
		tenants[i] = tenantName()
		addTenant(t, tx, tenants[i])
	}
	scope(t, tx, "salescompel_owner", tenants[0])
	return tx, tenants
}

func scope(t *testing.T, tx pgx.Tx, role, tenant string) {
	t.Helper()
	if _, err := tx.Exec(t.Context(), "SET LOCAL ROLE "+role); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(t.Context(), "SELECT set_config('salescompel.tenant_id',$1,true)", tenant); err != nil {
		t.Fatal(err)
	}
}

func setupRevision(t *testing.T, q pgx.Tx) int64 {
	t.Helper()
	var n int64
	if err := q.QueryRow(t.Context(), "SELECT revision FROM sc_setup.revisions WHERE tenant_id=current_setting('salescompel.tenant_id')").Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

func mustReplace(t *testing.T, tx pgx.Tx, object string, rules []Rule) []Rule {
	t.Helper()
	before := setupRevision(t, tx)
	stored, err := Replace(t.Context(), tx, object, rules, "deployer")
	if err != nil {
		t.Fatal(err)
	}
	if after := setupRevision(t, tx); after != before+1 {
		t.Fatalf("Replace moved the revision from %d to %d", before, after)
	}
	return stored
}

func fixtureRules(t *testing.T) []Rule {
	t.Helper()
	rules, err := Parse("Lead", leadFile(t))
	if err != nil {
		t.Fatal(err)
	}
	return rules
}

func caseRule() []Rule {
	return []Rule{{Object: "Case", Name: "Inbound Routing", Entries: []Entry{{Order: 1, AssignedTo: "rep9@example.com", AssignedToType: "User"}}}}
}

func withoutIDs(rules []Rule) []Rule {
	out := make([]Rule, len(rules))
	for i, r := range rules {
		r.ID = ""
		out[i] = r
	}
	return out
}

func states(t *testing.T, tx pgx.Tx, object string) map[string]bool {
	t.Helper()
	rules, err := List(t.Context(), tx, object)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]bool{}
	for _, r := range rules {
		out[r.ID] = r.Active
	}
	return out
}

func TestAssignmentReplaceKeepsIDs(t *testing.T) {
	tx, _ := ownerTx(t, 1)
	ctx := t.Context()
	cases := mustReplace(t, tx, "Case", caseRule())
	stored := mustReplace(t, tx, "Lead", fixtureRules(t))
	if len(stored) != 2 || !reflect.DeepEqual(withoutIDs(stored), expectedLeadRules()) {
		t.Fatalf("stored %+v", stored)
	}
	for _, r := range stored {
		if len(r.ID) != 18 || !strings.HasPrefix(r.ID, "01Q") {
			t.Fatalf("rule ID %q", r.ID)
		}
	}
	inbound, fallback := stored[0].ID, stored[1].ID
	if err := SetActive(ctx, tx, inbound, true); err != nil {
		t.Fatal(err)
	}
	// Redeploy: the first rule in another case, the second one dropped.
	// The kept rule was active: Replace writes it inactive.
	again := mustReplace(t, tx, "Lead", []Rule{{Object: "Lead", Name: "INBOUND ROUTING", DeclaredActive: true,
		Entries: []Entry{{Order: 1, AssignedTo: "rep2@example.com", AssignedToType: "User"}}}})
	want := []Rule{{ID: inbound, Object: "Lead", Name: "INBOUND ROUTING", DeclaredActive: true,
		Entries: []Entry{{Order: 1, AssignedTo: "rep2@example.com", AssignedToType: "User"}}}}
	if !reflect.DeepEqual(again, want) {
		t.Fatalf("redeploy: %+v", again)
	}
	if _, found, err := Get(ctx, tx, fallback); found || err != nil {
		t.Fatal("the dropped rule is still there:", found, err)
	}
	var orphans int
	if err := tx.QueryRow(ctx, "SELECT count(*) FROM sc_setup.assignment_rule_entries WHERE rule_id=$1", fallback).Scan(&orphans); err != nil || orphans != 0 {
		t.Fatal("entries of the dropped rule:", orphans, err)
	}
	if got, err := List(ctx, tx, "Case"); err != nil || !reflect.DeepEqual(got, cases) {
		t.Fatal("the Case rules changed:", got, err)
	}
	got, found, err := Get(ctx, tx, inbound)
	if err != nil || !found || !reflect.DeepEqual(got, want[0]) {
		t.Fatal("Get:", got, found, err)
	}
	// An empty file removes every Lead rule and nothing else.
	if empty := mustReplace(t, tx, "Lead", nil); len(empty) != 0 {
		t.Fatal(empty)
	}
	if all, err := List(ctx, tx, ""); err != nil || !reflect.DeepEqual(all, cases) {
		t.Fatal("after the empty file:", all, err)
	}
}

func TestAssignmentSetActiveSwitches(t *testing.T) {
	tx, _ := ownerTx(t, 1)
	ctx := t.Context()
	stored := mustReplace(t, tx, "Lead", fixtureRules(t))
	cases := mustReplace(t, tx, "Case", caseRule())
	inbound, fallback, other := stored[0].ID, stored[1].ID, cases[0].ID
	set := func(id string, on bool) {
		t.Helper()
		before := setupRevision(t, tx)
		if err := SetActive(ctx, tx, id, on); err != nil {
			t.Fatal(err)
		}
		if after := setupRevision(t, tx); after != before+1 {
			t.Fatalf("SetActive moved the revision from %d to %d", before, after)
		}
	}
	check := func(object string, want map[string]bool) {
		t.Helper()
		if got := states(t, tx, object); !reflect.DeepEqual(got, want) {
			t.Fatalf("%s states %v, want %v", object, got, want)
		}
	}
	check("Lead", map[string]bool{inbound: false, fallback: false})
	set(inbound, true)
	check("Lead", map[string]bool{inbound: true, fallback: false})
	set(fallback, true)
	check("Lead", map[string]bool{inbound: false, fallback: true})
	set(other, true)
	check("Lead", map[string]bool{inbound: false, fallback: true})
	check("Case", map[string]bool{other: true})
	set(fallback, true)
	check("Lead", map[string]bool{inbound: false, fallback: true})
	set(fallback, false)
	check("Lead", map[string]bool{inbound: false, fallback: false})
	check("Case", map[string]bool{other: true})
	if err := SetActive(ctx, tx, "01Q000000000000AAA", true); !errors.Is(err, ErrNoSuchRule) {
		t.Fatal(err)
	}
	if err := DeleteObject(ctx, tx, "case"); err != nil {
		t.Fatal(err)
	}
	if got, err := List(ctx, tx, "Case"); err != nil || len(got) != 0 {
		t.Fatal(got, err)
	}
}

func TestAssignmentActiveFollowsRevision(t *testing.T) {
	pool := testPool(t)
	ctx := t.Context()
	tenant := tenantName()
	run := func(role string, fn func(tx pgx.Tx)) {
		t.Helper()
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(context.Background()) }()
		if role == "" {
			addTenant(t, tx, tenant)
		} else {
			scope(t, tx, role, tenant)
			fn(tx)
		}
		if err = tx.Commit(ctx); err != nil {
			t.Fatal(err)
		}
	}
	run("", nil)
	t.Cleanup(func() {
		if _, err := pool.Exec(context.Background(), "DELETE FROM tenants WHERE id=$1", tenant); err != nil {
			t.Logf("removing tenant %s: %v", tenant, err)
		}
	})
	var stored []Rule
	run("salescompel_owner", func(tx pgx.Tx) { stored = mustReplace(t, tx, "Lead", fixtureRules(t)) })
	snap := &metadata.Snapshot{Tenant: tenant, Revision: 7, Objects: []metadata.Object{{Name: "Lead"}}}
	active := func() *Rule {
		t.Helper()
		var r *Rule
		run("salescompel_records", func(tx pgx.Tx) {
			var err error
			if r, err = Active(ctx, tx, snap, "lead"); err != nil {
				t.Fatal(err)
			}
		})
		return r
	}
	setActive := func(id string, on bool) {
		t.Helper()
		run("salescompel_owner", func(tx pgx.Tx) {
			if err := SetActive(ctx, tx, id, on); err != nil {
				t.Fatal(err)
			}
		})
	}
	if r := active(); r != nil {
		t.Fatal("active before activation:", r)
	}
	setActive(stored[0].ID, true)
	// The same snapshot revision: the rows are read again, never the cache's.
	r := active()
	if r == nil || r.ID != stored[0].ID || r.Name != "Inbound Routing" || len(r.Entries) != 2 {
		t.Fatal("after activation:", r)
	}
	f, err := r.Entries[0].Filter()
	if err != nil || !f.Eval([]bool{true, true}) || f.Eval([]bool{true, false}) {
		t.Fatal("the first entry's filter:", err)
	}
	if f, err = r.Entries[1].Filter(); err != nil || !f.Eval(nil) {
		t.Fatal("the catch-all entry's filter:", err)
	}
	if again := active(); again == nil || !reflect.DeepEqual(*again, *r) {
		t.Fatal("a second read at the same revision:", again)
	}
	setActive(stored[1].ID, true)
	if r = active(); r == nil || r.ID != stored[1].ID {
		t.Fatal("after switching, same revision:", r)
	}
	snap.Revision++
	if r = active(); r == nil || r.ID != stored[1].ID || r.Entries[1].AssignedToType != "Queue" {
		t.Fatal("after switching, next revision:", r)
	}
	setActive(stored[0].ID, true)
	if r = active(); r == nil || r.ID != stored[0].ID || r.Entries[0].Criteria[0].Value != "Web,Phone" {
		t.Fatal("after switching back:", r)
	}
	setActive(stored[0].ID, false)
	if r = active(); r != nil {
		t.Fatal("after deactivation:", r)
	}
}

func TestAssignmentStoreIsolation(t *testing.T) {
	tx, tenants := ownerTx(t, 2)
	ctx := t.Context()
	a, b := tenants[0], tenants[1]
	stored := mustReplace(t, tx, "Lead", fixtureRules(t))
	if err := SetActive(ctx, tx, stored[0].ID, true); err != nil {
		t.Fatal(err)
	}
	revisionA := setupRevision(t, tx)

	scope(t, tx, "salescompel_owner", b)
	if got, err := List(ctx, tx, ""); err != nil || len(got) != 0 {
		t.Fatal("B lists A's rules:", got, err)
	}
	if _, found, err := Get(ctx, tx, stored[0].ID); found || err != nil {
		t.Fatal("B gets A's rule:", found, err)
	}
	if err := SetActive(ctx, tx, stored[1].ID, true); !errors.Is(err, ErrNoSuchRule) {
		t.Fatal("B activates A's rule:", err)
	}
	snap := &metadata.Snapshot{Tenant: b, Revision: 1, Objects: []metadata.Object{{Name: "Lead"}}}
	if r, err := Active(ctx, tx, snap, "Lead"); r != nil || err != nil {
		t.Fatal("B sees A's active rule:", r, err)
	}
	own := mustReplace(t, tx, "Lead", []Rule{{Object: "Lead", Name: "Inbound Routing"}})
	if len(own) != 1 || own[0].ID == stored[0].ID {
		t.Fatal("B's rule:", own)
	}
	if err := DeleteObject(ctx, tx, "Lead"); err != nil {
		t.Fatal(err)
	}
	own = mustReplace(t, tx, "Lead", []Rule{{Object: "Lead", Name: "Other",
		Entries: []Entry{{Order: 1, AssignedTo: "rep1@example.com", AssignedToType: "User"}}}})

	scope(t, tx, "salescompel_owner", a)
	if got := states(t, tx, "Lead"); !reflect.DeepEqual(got, map[string]bool{stored[0].ID: true, stored[1].ID: false}) {
		t.Fatal("B's writes changed A's rules:", got)
	}
	if n := setupRevision(t, tx); n != revisionA {
		t.Fatalf("B's writes moved A's revision from %d to %d", revisionA, n)
	}
	// As the runtime role (Plan 76 Task 2 grants it SELECT only): B's rows
	// only, and no write.
	scope(t, tx, "salescompel_records", b)
	var seen string
	if err := tx.QueryRow(ctx, `SELECT coalesce(string_agg(DISTINCT tenant_id,','),'')||'/'||
 (SELECT coalesce(string_agg(DISTINCT tenant_id,','),'') FROM sc_setup.assignment_rule_entries)
 FROM sc_setup.assignment_rules`).Scan(&seen); err != nil || seen != b+"/"+b {
		t.Fatal("the runtime role sees", seen, err)
	}
	if got, err := List(ctx, tx, "Lead"); err != nil || len(got) != 1 || got[0].ID != own[0].ID {
		t.Fatal("the runtime role lists", got, err)
	}
	var pgErr *pgconn.PgError
	if err := SetActive(ctx, tx, own[0].ID, true); !errors.As(err, &pgErr) || pgErr.Code != "42501" {
		t.Fatal("the runtime role wrote a rule:", err)
	}
}
