package load

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// loadRefs runs the users, records and references phases.
func (tt *testTenant) loadRefs(l *Loader) {
	tt.t.Helper()
	tt.loadThrough(l)
	if err := l.loadReferences(tt.ctx); err != nil {
		tt.t.Fatal(err)
	}
}

// Account.ParentId loads as Campaign's does (Plan 57, closing G45-18): a
// deferred self-reference, set once every account is in.
func TestAccountHierarchyLoads(t *testing.T) {
	tt := newTestTenant(t)
	root, mid, leaf := sfID("001000000000Hr1"), sfID("001000000000Hr2"), sfID("001000000000Hr3")
	in, _ := writeCSVs(t, map[string]string{
		"Account.csv": "Id,Name,ParentId\n" + leaf + ",Leaf," + mid + "\n" + mid + ",Mid," + root + "\n" + root + ",Root,\n",
	})
	l := tt.loader(in, "h", Options{})
	tt.loadRefs(l)
	rows := tt.query("SELECT Name,Parent.Name FROM Account WHERE Name IN ('Leaf','Mid','Root') ORDER BY Name")
	want := map[string]any{"Leaf": "Mid", "Mid": "Root", "Root": nil}
	if len(rows) != 3 {
		t.Fatal(rows)
	}
	for _, r := range rows {
		var parent any
		if p, ok := r["Parent"].(map[string]any); ok {
			parent = p["Name"]
		}
		if parent != want[r["Name"].(string)] {
			t.Fatalf("row %v, want parent %v", r, want[r["Name"].(string)])
		}
	}
}

func TestSelfReferenceResolved(t *testing.T) {
	tt := newTestTenant(t)
	root, mid, leaf := sfID("701000000000Hr1"), sfID("701000000000Hr2"), sfID("701000000000Hr3")
	// The leaf comes first, so its parent loads after it.
	in, _ := writeCSVs(t, map[string]string{
		"Campaign.csv": "Id,Name,ParentId,LastModifiedDate\n" +
			leaf + ",Leaf," + mid + ",2024-03-01T00:00:00.000Z\n" +
			mid + ",Mid," + root + ",2024-02-01T00:00:00.000Z\n" +
			root + ",Root,,2024-01-01T00:00:00.000Z\n",
	})
	var progress strings.Builder
	l := tt.loader(in, "h", Options{Progress: &progress})
	tt.loadRefs(l)
	rows := tt.query("SELECT Name,ParentId,LastModifiedDate FROM Campaign ORDER BY Name")
	want := map[string][2]any{"Leaf": {mid, "2024-03-01"}, "Mid": {root, "2024-02-01"}, "Root": {nil, "2024-01-01"}}
	for _, r := range rows {
		w := want[r["Name"].(string)]
		if r["ParentId"] != w[0] || !strings.HasPrefix(fmt.Sprint(r["LastModifiedDate"]), w[1].(string)) {
			t.Fatalf("row %v, want parent %v modified %v", r, w[0], w[1])
		}
	}
	if !strings.Contains(progress.String(), "references Campaign pass 2: 3 rows committed\n") {
		t.Fatalf("progress %q", progress.String())
	}
	if l.run.Phase != "references" {
		t.Fatalf("phase %q", l.run.Phase)
	}
}

func TestReferencesResume(t *testing.T) {
	tt := newTestTenant(t)
	var b strings.Builder
	b.WriteString("Id,Name,ParentId\n")
	id := func(i int) string { return sfID(fmt.Sprintf("701AA%010d", i)) }
	for i := 1; i <= 1000; i++ {
		parent := ""
		if i > 1 {
			parent = id((i-2)/10 + 1) // a shallow tree: deep hierarchies are refused
		}
		fmt.Fprintf(&b, "%s,Campaign %d,%s\n", id(i), i, parent)
	}
	in, _ := writeCSVs(t, map[string]string{"Campaign.csv": b.String()})
	l := tt.loader(in, "h", Options{})
	tt.loadThrough(l)
	ctx, cancel := context.WithCancel(tt.ctx)
	defer cancel()
	l.opts.Progress = &cancelAfter{n: 2, cancel: cancel}
	if err := l.loadReferences(ctx); err == nil {
		t.Fatal("canceled phase returned nil")
	}
	if n := len(tt.query("SELECT Id FROM Campaign WHERE ParentId != null")); n != 399 {
		t.Fatalf("%d parents set after stop, want 399", n)
	}
	var progress strings.Builder
	l.opts.Progress = &progress
	if err := l.loadReferences(tt.ctx); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(progress.String(), "references Campaign pass 2: 600 rows committed\n") {
		t.Fatalf("resume progress %q", progress.String())
	}
	if n := len(tt.query("SELECT Id FROM Campaign WHERE ParentId != null")); n != 999 {
		t.Fatalf("%d parents set, want 999", n)
	}
	if n := len(tt.query("SELECT Id FROM Campaign WHERE ParentId = '" + id(100) + "' AND Name = 'Campaign 999'")); n != 1 {
		t.Fatal("wrong parent")
	}
}

func TestUnresolvedInPass2Nulled(t *testing.T) {
	tt := newTestTenant(t)
	ok, gone, missing := sfID("701000000000Un1"), sfID("701000000000Un2"), sfID("701000000000Un3")
	in, _ := writeCSVs(t, map[string]string{
		"Campaign.csv": "Id,Name,ParentId\n" + ok + ",Fine,\n" + gone + ",Orphan," + missing + "\n" + sfID("701000000000Un4") + ",Child," + ok + "\n",
	})
	l := tt.loader(in, "h", Options{})
	tt.loadRefs(l)
	if rows := tt.query("SELECT ParentId FROM Campaign WHERE Name='Orphan'"); len(rows) != 1 || rows[0]["ParentId"] != nil {
		t.Fatalf("orphan %v", rows)
	}
	if rows := tt.query("SELECT ParentId FROM Campaign WHERE Name='Child'"); len(rows) != 1 || rows[0]["ParentId"] != ok {
		t.Fatalf("child %v", rows)
	}
	c := tt.refCounts(l, "Campaign")
	if c.Unresolved["ParentId"] != 1 || c.InputRows != 3 || len(c.Failed) != 0 {
		t.Fatalf("counts %+v", c)
	}
}

// refCounts is the references step's counts for object.
func (tt *testTenant) refCounts(l *Loader, object string) StepCounts {
	tt.t.Helper()
	var c StepCounts
	raw := tt.text("SELECT counts::text FROM sc_load.steps WHERE tenant_id=$1 AND run_id=$2 AND phase='references' AND object=$3 AND pass=2", l.run.ID, object)
	if err := json.Unmarshal([]byte(raw), &c); err != nil {
		tt.t.Fatal(err)
	}
	return c
}

// A row that failed in pass 1 has nothing to update in pass 2, and is
// counted as skipped so the pass's counts add up.
func TestReferencesSkipUnloadedRows(t *testing.T) {
	tt := newTestTenant(t)
	root, bad := sfID("701000000000Sk1"), sfID("701000000000Sk2")
	in, _ := writeCSVs(t, map[string]string{
		"Campaign.csv": "Id,Name,ParentId,StartDate\n" + root + ",Root,,\n" + bad + ",Bad," + root + ",not-a-date\n" + sfID("701000000000Sk3") + ",Good," + root + ",\n",
	})
	l := tt.loader(in, "h", Options{})
	tt.loadRefs(l)
	c := tt.refCounts(l, "Campaign")
	// Root has nothing to set and Good is set (loaded); Bad didn't load in
	// pass 1, so pass 2 skips it and leaves its pass-1 outcome alone.
	if c.InputRows != 3 || c.Loaded != 2 || c.Skipped[codeNotLoaded] != 1 || len(c.Failed) != 0 {
		t.Fatalf("counts %+v", c)
	}
	if outcome, _, _ := tt.outcome(l, "Campaign", 2); outcome != "failed" {
		t.Fatalf("pass 1 outcome %q kept", outcome)
	}
}

// Opportunity.SyncedQuoteId can't be inserted; the quote loads after the
// opportunity, so the references phase sets the link.
func TestSyncedQuoteLinkSet(t *testing.T) {
	tt := newTestTenant(t)
	std, opp, quote := sfID("01s000000000Sq1"), sfID("006000000000Sq1"), sfID("0Q0000000000Sq1")
	in, _ := writeCSVs(t, map[string]string{
		"Pricebook2.csv":  "Id,Name,IsStandard\n" + std + ",Standard,true\n",
		"Opportunity.csv": "Id,Name,StageName,CloseDate,SyncedQuoteId\n" + opp + ",Deal,Qualify,2030-12-31," + quote + "\n",
		"Quote.csv":       "Id,Name,OpportunityId,Pricebook2Id\n" + quote + ",Q," + opp + "," + std + "\n",
	})
	l := tt.loader(in, "h", Options{})
	tt.loadThrough(l)
	if c := tt.stepCounts(l, "Opportunity"); len(c.IgnoredColumns) != 0 || c.Deferred["SyncedQuoteId"] != 1 {
		t.Fatalf("pass 1 counts %+v", c)
	}
	if err := l.loadReferences(tt.ctx); err != nil {
		t.Fatal(err)
	}
	target, _ := tt.mapped(l, quote)
	if got := tt.text("SELECT coalesce(synced_quote_id,'') FROM public.opportunities WHERE tenant_id=$1"); got != target {
		t.Fatalf("SyncedQuoteId %q, want %q", got, target)
	}
}

// A source a completed earlier run loaded is not updated by this run's
// pass 2, even when its deferred cell changed. (An abandoned run's rows are
// taken over: abandon_test.go.)
func TestReferencesLeaveEarlierRunsAlone(t *testing.T) {
	tt := newTestTenant(t)
	root, child, other := sfID("701000000000Er1"), sfID("701000000000Er2"), sfID("701000000000Er3")
	in1, _ := writeCSVs(t, map[string]string{"Campaign.csv": "Id,Name,ParentId\n" + root + ",Root,\n" + child + ",Child," + root + "\n"})
	l := tt.loader(in1, "h1", Options{})
	tt.loadRefs(l)
	tt.unlockAll()
	tt.exec("UPDATE sc_load.runs SET phase='complete',state='complete',finished_at=now() WHERE tenant_id=$1 AND id=$2", tt.tenant, l.run.ID)
	in2, _ := writeCSVs(t, map[string]string{"Campaign.csv": "Id,Name,ParentId\n" + root + ",Root,\n" + child + ",Child," + other + "\n" + other + ",Other,\n"})
	l2 := tt.loader(in2, "h2", Options{})
	tt.loadRefs(l2)
	if rows := tt.query("SELECT ParentId FROM Campaign WHERE Name='Child'"); len(rows) != 1 || rows[0]["ParentId"] != root {
		t.Fatalf("child %v, want parent %s untouched", rows, root)
	}
}

// An aliased source resolves to another record; pass 2 never updates it.
func TestReferencesLeaveAliasedTargetAlone(t *testing.T) {
	tt := newTestTenant(t)
	root, aliased := sfID("701000000000Ea1"), sfID("701000000000Ea2")
	existing := tt.create("Campaign", map[string]any{"Name": "Existing"}, false)
	in, _ := writeCSVs(t, map[string]string{"Campaign.csv": "Id,Name,ParentId\n" + root + ",Root,\n" + aliased + ",Aliased," + root + "\n"})
	l := tt.loader(in, "h", Options{})
	tt.exec(`INSERT INTO sc_load.id_alias(tenant_id,source_org,source_id,object,target_id,run_id) VALUES($1,$2,$3,'Campaign',$4,$5)`,
		tt.tenant, l.run.SourceOrg, aliased, existing, l.run.ID)
	tt.loadRefs(l)
	if rows := tt.query("SELECT ParentId FROM Campaign WHERE Name='Existing'"); len(rows) != 1 || rows[0]["ParentId"] != nil {
		t.Fatalf("aliased target %v, want untouched", rows)
	}
}
