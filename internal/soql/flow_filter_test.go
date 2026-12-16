package soql

import (
	"strings"
	"testing"
	"time"

	"salescompel/internal/metadata"
	"salescompel/internal/policy"
)

// flowFilterFixture binds against the standard objects plus the two flow
// views, as an administrator.
func flowFilterFixture() (metadata.Snapshot, policy.Principal) {
	snap := metadata.Snapshot{Tenant: "t1", Objects: append(metadata.StandardObjects(), metadata.FlowViews("t1")...)}
	return snap, policy.Principal{Tenant: "t1", Role: "admin", Perms: adminPerms()}
}

func bindFlowQuery(text string) error {
	snap, p := flowFilterFixture()
	q, err := Parse(text)
	if err != nil {
		return err
	}
	_, err = Bind(q, snap, p, func() time.Time { return time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC) })
	return err
}

// A FlowVersionView query needs a top-level equality or IN filter on
// DurableId or FlowDefinitionViewId, at every query level (D4, O1).
// FlowDefinitionView needs none.
func TestFlowVersionViewNeedsFilter(t *testing.T) {
	const def = "300000000000001"
	refused := []string{
		// The first case fails as soon as the check is removed.
		"SELECT Id FROM FlowVersionView",
		"SELECT Id FROM FlowVersionView WHERE VersionNumber = 1",
		"SELECT Id FROM FlowVersionView WHERE DurableId = 'a' OR VersionNumber = 1",
		"SELECT COUNT() FROM FlowVersionView",
		"SELECT Id FROM FlowDefinitionView WHERE Id IN (SELECT FlowDefinitionViewId FROM FlowVersionView)",
		"SELECT Id FROM FlowVersionView WHERE DurableId != 'a'",
		"SELECT Id FROM FlowVersionView WHERE DurableId NOT IN ('a','b')",
		"SELECT Id FROM FlowVersionView WHERE DurableId = null",
		"SELECT Id FROM FlowVersionView WHERE DurableId IN (null)",
		"SELECT Id FROM FlowVersionView WHERE DurableId LIKE 'a%'",
	}
	for _, q := range refused {
		err := bindFlowQuery(q)
		if err == nil {
			t.Fatalf("%s: bound without a filter on a reified column", q)
		}
		ae := wantCode(t, err, "MALFORMED_QUERY")
		if ae.Message != "a filter on a reified column is required" {
			t.Fatalf("%s: message %q", q, ae.Message)
		}
	}
	allowed := []string{
		"SELECT Id FROM FlowVersionView WHERE FlowDefinitionViewId = '" + def + "'",
		"SELECT Id FROM FlowVersionView WHERE DurableId IN ('301000000000001AAA','301000000000002AAA')",
		"SELECT Id FROM FlowVersionView WHERE VersionNumber = 1 AND FlowDefinitionViewId = '" + def + "'",
		"SELECT Id FROM FlowVersionView WHERE DurableId = 'a' AND (VersionNumber = 1 OR VersionNumber = 2)",
		"SELECT COUNT() FROM FlowVersionView WHERE FlowDefinitionViewId = '" + def + "'",
		"SELECT Id FROM FlowDefinitionView WHERE Id IN (SELECT FlowDefinitionViewId FROM FlowVersionView WHERE FlowDefinitionViewId = '" + def + "')",
		"SELECT Id FROM FlowDefinitionView",
		"SELECT COUNT() FROM FlowDefinitionView",
	}
	for _, q := range allowed {
		if err := bindFlowQuery(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}
}

// The flow views compile to their own sources over the flow tables, under
// the tenant predicate every query has.
func TestFlowViewSources(t *testing.T) {
	snap, p := flowFilterFixture()
	for name, table := range map[string]string{"FlowDefinitionView": "sc_catalog.flow_definitions", "FlowVersionView": "sc_catalog.flow_versions"} {
		text := "SELECT Id, DurableId FROM " + name
		if name == "FlowVersionView" {
			text += " WHERE FlowDefinitionViewId = '300000000000001'"
		}
		q, err := Parse(text)
		if err != nil {
			t.Fatal(err)
		}
		b, err := Bind(q, snap, p, nil)
		if err != nil {
			t.Fatal(err)
		}
		plan, err := Compile(b)
		if err != nil {
			t.Fatal(err)
		}
		sql := plan.Stmt.SQL
		if !strings.Contains(sql, table) || !strings.Contains(sql, "r.tenant_id=$1") {
			t.Fatalf("%s: %s", name, sql)
		}
		if b.Object.Tenant != "t1" {
			t.Fatalf("%s tenant %q", name, b.Object.Tenant)
		}
	}
}
