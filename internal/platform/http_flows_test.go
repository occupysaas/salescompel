package platform

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/flow"
	"salescompel/internal/metadata"
	"salescompel/internal/metadeploy"
)

// No test here runs in parallel: the flow support registry is global.

const flowsPath = "candidate/flows"

func flowRequest(t *testing.T, f readFixture, method, path string, status int) any {
	t.Helper()
	code, out := f.do(method, flowsPath+path, "", false)
	if code != status {
		t.Fatalf("%s %s: got %d %v, want %d", method, path, code, out, status)
	}
	return out
}

func flowDetailOf(t *testing.T, f readFixture, name string) map[string]any {
	t.Helper()
	return flowRequest(t, f, "GET", "/"+name, 200).(map[string]any)
}

// Simulate a runtime that lacks the fixture's type and element. Restore the
// installed runtime before the next test, including after a failed assertion.
func withoutFlowViewSupport(t *testing.T) func() {
	t.Helper()
	flow.Unregister("recordUpdates")
	flow.UnregisterType("AutoLaunchedFlow", "")
	restore := func() {
		flow.Register("recordUpdates")
		flow.RegisterType("AutoLaunchedFlow", "")
	}
	t.Cleanup(restore)
	return restore
}

func TestCandidateFlowsList(t *testing.T) {
	f := newWriteFixture(t)
	deployFlowVersions(t, f.readFixture, "X", "one", "two")
	y, _ := deployFlowVersions(t, f.readFixture, "Y", "only")
	setActiveFlowVersion(f.readFixture, y, 1)
	list := flowRequest(t, f.readFixture, "GET", "", 200).([]any)
	if len(list) != 2 {
		t.Fatal(list)
	}
	x, yv := list[0].(map[string]any), list[1].(map[string]any)
	if x["apiName"] != "X" || x["activeVersion"] != nil || x["latestVersion"] != float64(2) {
		t.Fatalf("X: %v", x)
	}
	if yv["apiName"] != "Y" || yv["activeVersion"] != float64(1) || yv["latestVersion"] != float64(1) {
		t.Fatalf("Y: %v", yv)
	}
	for _, key := range []string{"label", "description"} {
		if _, ok := x[key].(string); !ok {
			t.Fatalf("X %s: %v", key, x)
		}
	}
	// The type is the latest version's (flowViewXML declares no trigger).
	if x["processType"] != "AutoLaunchedFlow" || x["triggerType"] != "" {
		t.Fatalf("X type: %v", x)
	}
}

func TestCandidateFlowDetail(t *testing.T) {
	withoutFlowViewSupport(t)
	f := newWriteFixture(t)
	deployFlowVersions(t, f.readFixture, "X", "one", "two")
	out := flowDetailOf(t, f.readFixture, "X")
	if out["apiName"] != "X" || out["activeVersion"] != nil || out["latestVersion"] != float64(2) ||
		out["processType"] != "AutoLaunchedFlow" || out["triggerType"] != "" {
		t.Fatal(out)
	}
	versions := out["versions"].([]any)
	if len(versions) != 2 {
		t.Fatal(versions)
	}
	for i, label := range []string{"one", "two"} {
		v := versions[i].(map[string]any)
		if v["number"] != float64(i+1) || v["status"] != "Inactive" || v["declaredStatus"] != "" || v["label"] != label ||
			v["processType"] != "AutoLaunchedFlow" || v["triggerType"] != "" || v["deployedBy"] != f.user || v["deployedAt"] == "" {
			t.Fatalf("version %d: %v", i+1, v)
		}
		if _, ok := v["content"]; ok {
			t.Fatalf("version %d carries its file", i+1)
		}
		report := v["report"].(map[string]any)
		reasons := report["reasons"].([]any)
		if report["supported"] != false || len(reasons) != 2 {
			t.Fatalf("version %d report: %v", i+1, report)
		}
		for j, want := range [][2]string{{"processType", "AutoLaunchedFlow"}, {"recordUpdates", "U"}} {
			r := reasons[j].(map[string]any)
			if r["element"] != want[0] || r["name"] != want[1] || r["code"] != "runtime-missing" || r["message"] != "Flows don't run in SalesCompel yet" {
				t.Fatalf("version %d reason %d: %v", i+1, j, r)
			}
		}
	}
	// A version that declares itself active is still inactive.
	ctx := context.Background()
	declared := []byte(strings.Replace(string(flowViewXML("three")), "<processType>", "<status>Active</status><processType>", 1))
	if e := metadata.OwnerTx(ctx, f.s.pool, f.tenant, func(tx pgx.Tx) error {
		_, _, e := flow.AddVersion(ctx, tx, "X", declared, f.user)
		return e
	}); e != nil {
		t.Fatal(e)
	}
	out = flowDetailOf(t, f.readFixture, "x")
	versions = out["versions"].([]any)
	if out["apiName"] != "X" || out["latestVersion"] != float64(3) || len(versions) != 3 {
		t.Fatal(out)
	}
	if v := versions[2].(map[string]any); v["number"] != float64(3) || v["declaredStatus"] != "Active" || v["status"] != "Inactive" {
		t.Fatalf("declared active: %v", v)
	}
}

func TestCandidateFlowActivateRefused(t *testing.T) {
	withoutFlowViewSupport(t)
	f := newWriteFixture(t)
	startRuleWorker(t, f.s, f.tenant)
	deployFlowVersions(t, f.readFixture, "X", "one", "two")
	out := flowRequest(t, f.readFixture, "POST", "/X/versions/1/activate", 409).(map[string]any)
	report, _ := out["report"].(map[string]any)
	reasons, _ := report["reasons"].([]any)
	if out["errorCode"] != "FLOW_NOT_SUPPORTED" || out["message"] != "This flow version can't be activated" || report["supported"] != false || len(reasons) != 2 {
		t.Fatal(out)
	}
	if d := flowDetailOf(t, f.readFixture, "X"); d["activeVersion"] != nil {
		t.Fatalf("refused activation changed the flow: %v", d)
	}
}

func TestCandidateFlowActivateSupported(t *testing.T) {
	f := newWriteFixture(t)
	startRuleWorker(t, f.s, f.tenant)
	deployFlowVersions(t, f.readFixture, "X", "one", "two")
	out := flowRequest(t, f.readFixture, "POST", "/X/versions/2/activate", 200).(map[string]any)
	if out["activeVersion"] != float64(2) || out["processType"] != "AutoLaunchedFlow" || out["triggerType"] != "" {
		t.Fatal(out)
	}
	versions := out["versions"].([]any)
	v2 := versions[1].(map[string]any)
	report := v2["report"].(map[string]any)
	if v2["status"] != "Active" || versions[0].(map[string]any)["status"] != "Inactive" || report["supported"] != true {
		t.Fatal(out)
	}
	if reasons, ok := report["reasons"].([]any); !ok || len(reasons) != 0 {
		t.Fatalf("reasons: %v", report)
	}
	// Once the runtime no longer supports it, the check refuses again.
	withoutFlowViewSupport(t)
	flowRequest(t, f.readFixture, "POST", "/X/versions/1/activate", 409)
	if d := flowDetailOf(t, f.readFixture, "X"); d["activeVersion"] != float64(2) {
		t.Fatalf("refused activation changed the flow: %v", d)
	}
}

// Without a metadata worker an activation gives up with a 503 and changes
// nothing.
func TestCandidateFlowActivateTimeout(t *testing.T) {
	f := newWriteFixture(t)
	deployFlowVersions(t, f.readFixture, "X", "one", "two")
	previous := ruleDeployWait
	ruleDeployWait = 300 * time.Millisecond
	t.Cleanup(func() { ruleDeployWait = previous })
	code, out := f.do("POST", flowsPath+"/X/versions/1/activate", "", false)
	wantFailure(t, "POST activate", code, out, 503, "SERVER_UNAVAILABLE")
	if d := flowDetailOf(t, f.readFixture, "X"); d["activeVersion"] != nil {
		t.Fatalf("a queued activation changed the flow: %v", d)
	}
}

// A job the worker records as failed is a 500, never a 200, and changes
// nothing.
func TestCandidateFlowActivateJobFailed(t *testing.T) {
	f := newWriteFixture(t)
	deployFlowVersions(t, f.readFixture, "X", "one", "two")
	ctx := context.Background()
	answer := make(chan int, 1)
	go func() {
		w := bodyValidationRequest(t, f.h, "POST", apiBase+flowsPath+"/X/versions/1/activate", "", f.token)
		answer <- w.Code
	}()
	deadline := time.Now().Add(10 * time.Second)
	for {
		var pending bool
		if e := f.s.pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1 FROM sc_setup.metadata_jobs WHERE tenant_id=$1 AND kind='flow-activation' AND status='Pending')", f.tenant).Scan(&pending); e != nil {
			t.Fatal(e)
		}
		if pending {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("no pending flow activation job")
		}
		time.Sleep(20 * time.Millisecond)
	}
	f.sqlAs(`UPDATE sc_setup.metadata_jobs SET options='"bad"' WHERE tenant_id=$1 AND kind='flow-activation' AND status='Pending'`, f.tenant)
	if ran, e := (&metadeploy.Engine{Pool: f.s.pool}).RunOnceTenant(ctx, f.tenant); !ran || e != nil {
		t.Fatal(ran, e)
	}
	select {
	case code := <-answer:
		if code != 500 {
			t.Fatalf("activate answered %d, want 500", code)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("activate never answered")
	}
	if d := flowDetailOf(t, f.readFixture, "X"); d["activeVersion"] != nil {
		t.Fatalf("a failed job changed the flow: %v", d)
	}
}

func TestCandidateFlowDeactivate(t *testing.T) {
	f := newWriteFixture(t)
	startRuleWorker(t, f.s, f.tenant)
	x, _ := deployFlowVersions(t, f.readFixture, "X", "one", "two")
	setActiveFlowVersion(f.readFixture, x, 1)
	if d := flowDetailOf(t, f.readFixture, "X"); d["activeVersion"] != float64(1) {
		t.Fatal(d)
	}
	out := flowRequest(t, f.readFixture, "POST", "/X/deactivate", 200).(map[string]any)
	if out["activeVersion"] != nil || out["versions"].([]any)[0].(map[string]any)["status"] != "Inactive" ||
		out["processType"] != "AutoLaunchedFlow" || out["triggerType"] != "" {
		t.Fatal(out)
	}
	// Deactivating an inactive flow changes nothing and succeeds.
	if out := flowRequest(t, f.readFixture, "POST", "/X/deactivate", 200).(map[string]any); out["activeVersion"] != nil {
		t.Fatal(out)
	}
}

func TestCandidateFlowsNeedModifyAll(t *testing.T) {
	f := newWriteFixture(t)
	def, _ := deployFlowVersions(t, f.readFixture, "X", "one", "two")
	setActiveFlowVersion(f.readFixture, def, 1)
	viewAll := flowViewUser(f, "flows-view-all", "Flows_View_All", "PermissionsViewAllData")
	// The gate comes before routing, the 404s and the 405.
	for _, x := range [][2]string{{"GET", ""}, {"GET", "/X"}, {"POST", "/X/versions/2/activate"}, {"POST", "/X/deactivate"},
		{"GET", "/Nope"}, {"GET", "/X/other"}, {"GET", "/X/deactivate"}, {"POST", "/X/versions/abc/activate"}} {
		code, out := viewAll.do(x[0], flowsPath+x[1], "", false)
		wantFailure(t, x[0]+" "+x[1], code, out, 403, "INSUFFICIENT_ACCESS")
	}
	// The refused writes changed nothing.
	if d := flowDetailOf(t, f.readFixture, "X"); d["activeVersion"] != float64(1) {
		t.Fatal(d)
	}
}

func TestCandidateFlowNotFound(t *testing.T) {
	f := newWriteFixture(t)
	deployFlowVersions(t, f.readFixture, "X", "one", "two")
	for _, x := range [][3]string{
		{"GET", "/Nope", "Flow not found"},
		{"POST", "/Nope/deactivate", "Flow not found"},
		{"POST", "/Nope/versions/1/activate", "Flow not found"},
		{"POST", "/X/versions/9/activate", "Flow version not found"},
		{"POST", "/X/versions/0/activate", "Flow version not found"},
		{"POST", "/X/versions/01/activate", "Flow version not found"},
		{"POST", "/X/versions/abc/activate", "Flow version not found"},
		{"GET", "/X/other", "The requested resource does not exist"},
	} {
		code, out := f.do(x[0], flowsPath+x[1], "", false)
		wantFailure(t, x[0]+" "+x[1], code, out, 404, "NOT_FOUND")
		if got := failureMessage(out); got != x[2] {
			t.Fatalf("%s %s: message %q, want %q", x[0], x[1], got, x[2])
		}
	}
	code, out := f.do("GET", flowsPath+"/X/deactivate", "", false)
	wantFailure(t, "GET /X/deactivate", code, out, 405, "METHOD_NOT_ALLOWED")
}
