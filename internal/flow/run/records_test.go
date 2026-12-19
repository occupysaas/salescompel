package run

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/flow"
	"salescompel/internal/metadata"
	"salescompel/internal/migration"
	"salescompel/internal/policy"
	"salescompel/internal/policy/policytest"
	"salescompel/internal/records"
	"salescompel/internal/soql"
)

type recordFixture struct {
	t       *testing.T
	db      pgx.Tx
	tx      *records.Tx
	g       *flow.Graph
	catalog metadata.Snapshot
	p       policy.Principal
}

func check(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}
func recordProbe(t *testing.T) *recordFixture {
	t.Helper()
	ctx := t.Context()
	pool, e := pgxpool.New(ctx, os.Getenv("TEST_DATABASE_URL"))
	check(t, e)
	t.Cleanup(pool.Close)
	check(t, migration.Up(ctx, pool))
	db, e := pool.Begin(ctx)
	check(t, e)
	t.Cleanup(func() { db.Rollback(context.Background()) })
	tenant := fmt.Sprintf("flow-run-%d", time.Now().UnixNano())
	user := "005000000000051AAA"
	_, e = db.Exec(ctx, "INSERT INTO tenants(id) VALUES($1)", tenant)
	check(t, e)
	_, e = metadata.SeedTenant(ctx, db, tenant)
	check(t, e)
	_, e = db.Exec(ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", tenant)
	check(t, e)
	_, e = db.Exec(ctx, "INSERT INTO public.users(id,tenant_id,username,username_canonical,password_hash,role) VALUES($1,$2,$3,$3,'','restricted')", user, tenant, tenant+"@example.invalid")
	check(t, e)
	c, e := metadata.Load(ctx, db, tenant)
	check(t, e)
	p := policy.Principal{Tenant: tenant, User: user, Perms: policytest.Admin()}
	ex, e := policy.ForAPI(p, "65.0")
	check(t, e)
	b, e := os.ReadFile("../../../compat/fixtures/plan-67/force-app/main/default/flows/P67_Probe.flow-meta.xml")
	check(t, e)
	_, _, e = flow.AddVersion(ctx, db, "P67_Probe", b, user)
	check(t, e)
	rep, e := flow.Activate(ctx, db, "P67_Probe", 1)
	check(t, e)
	if !rep.Supported {
		t.Fatal(rep)
	}
	g, _ := flow.Compile(&c, b)
	return &recordFixture{t, db, records.Bind(db, ex, c), g, c, p}
}
func (f *recordFixture) run(inputs ...input) []Result {
	f.t.Helper()
	rs, e := Run(f.t.Context(), f.tx, f.g, Origin{}, inputs, time.Now())
	check(f.t, e)
	return rs
}
func request(mode string, args ...any) input {
	in := input{}
	args = append([]any{"mode", mode}, args...)
	for j := 0; j < len(args); j += 2 {
		in[args[j].(string)], _ = json.Marshal(args[j+1])
	}
	return in
}
func (f *recordFixture) names(want map[string]int) {
	f.t.Helper()
	res, e := f.tx.Query(f.t.Context(), "SELECT Name FROM Account", soql.Options{})
	check(f.t, e)
	got := map[string]int{}
	for _, row := range res.Records {
		got[row["Name"].(string)]++
	}
	if !reflect.DeepEqual(got, want) {
		f.t.Fatal(got, want)
	}
}
func TestQueryLoopBulkified(t *testing.T) {
	f := recordProbe(t)
	q := request("query", "loops", 60)
	for _, r := range f.run(q, q) {
		if !r.OK || fmt.Sprint(r.Outputs["counter"]) != "60" {
			t.Fatal(r)
		}
	}
	for _, ins := range [][]input{{request("query", "loops", 101)}, {q, request("query2", "loops", 60)}} {
		rs := f.run(ins...)
		if !reflect.DeepEqual(rs[0].Errors, []Error{{StatusCode: "LIMIT_EXCEEDED", Message: limitMessage, Element: "GetAnchor", ElementKind: "recordLookups"}}) {
			t.Fatal(rs)
		}
		if len(rs) > 1 && !reflect.DeepEqual(rs[1].Errors, []Error{{StatusCode: "UNKNOWN_EXCEPTION", Element: "GetAnchor2", ElementKind: "recordLookups", Message: "This interview has been terminated as another interview in the same bulk execution request failed with the following error: " + limitMessage}}) {
			t.Fatal(rs)
		}
	}
}
func TestCaughtLimitContinues(t *testing.T) {
	f := recordProbe(t)
	r := f.run(request("query2", "loops", 101))[0]
	if !r.OK || r.Outputs["outFault"] != "Too many SOQL queries: 101" || fmt.Sprint(r.Outputs["counter"]) != "100" {
		t.Fatal(r)
	}
	f.names(map[string]int{"P67 After": 1})
}
func TestFilteredUpdateCountsQuery(t *testing.T) {
	f := recordProbe(t)
	id, e := f.tx.Create(t.Context(), "Account", map[string]any{"Name": "P67 Anchor"})
	check(t, e)
	for _, n := range []int{100, 101} {
		r := f.run(request("dml", "loops", n, "acctId", id))[0]
		if r.OK != (n == 100) || !r.OK && r.Errors[0].StatusCode != "LIMIT_EXCEEDED" {
			t.Fatal(r)
		}
	}
}
func TestUnhandledFailureRollsBackOnlyItsInterview(t *testing.T) {
	f := recordProbe(t)
	rs := f.run(request("createfail", "name", "P67 CF1"), request("createfail", "name", "P67 CF2", "failMe", true), request("createfail", "name", "P67 CF3"))
	want := Error{Element: "CreateBad", ElementKind: "recordCreates", StatusCode: "REQUIRED_FIELD_MISSING", Message: "This error occurred when the flow tried to create records: REQUIRED_FIELD_MISSING: Required fields are missing: [Name]. You can look up ExceptionCode values in the SOAP API Developer Guide."}
	if !rs[0].OK || !rs[2].OK || !reflect.DeepEqual(rs[1].Errors, []Error{want}) {
		t.Fatal(rs)
	}
	f.names(map[string]int{"P67 CF1": 1, "P67 CF3": 1})
}
func TestGroupedWriteFaultOneInterview(t *testing.T) {
	f := recordProbe(t)
	name := "P67 L" + strings.Repeat("x", 300)
	rs := f.run(request("fault", "name", "P67 F1"), request("fault", "name", name), request("fault", "name", "P67 F3"))
	for _, r := range rs {
		if !r.OK {
			t.Fatal(r)
		}
	}
	// The org's label is "Account Name"; the message takes whatever label the catalog has.
	field, e := f.catalog.Field("Account", "Name")
	check(t, e)
	want := "This error occurred when the flow tried to create records: STRING_TOO_LONG: " + field.Label + ": data value too large: " + name + " (max length=255). You can look up ExceptionCode values in the <a href='https://developer.salesforce.com/docs/atlas.en-us.api.meta/api/sforce_api_calls_concepts_core_data_objects.htm#'>SOAP API Developer Guide</a>."
	if rs[1].Outputs["outFault"] != want {
		t.Fatal(rs[1])
	}
	f.names(map[string]int{"P67 F1": 1, "P67 F3": 1, "P67 First": 3, "P67 After": 3})
}
func TestTwoThousandInterviewsOneQuery(t *testing.T) {
	f := recordProbe(t)
	// A shared-limits unit keeps its counters after the call's chunk ends, so the test can read them.
	ctx, a := f.tx.Automation(records.BeginCompositeUnit(t.Context()))
	ins := make([]input, 2000)
	for j := range ins {
		ins[j] = request("query", "loops", 1)
	}
	rs, e := Run(ctx, f.tx, f.g, Origin{}, ins, time.Now())
	check(t, e)
	for _, r := range rs {
		if !r.OK {
			t.Fatal(r)
		}
	}
	check(t, a.Reserve(99, 0, 0))
	if a.Reserve(100, 0, 0) == nil {
		t.Fatal("no query counted")
	}
}

func (f *recordFixture) lookupGraph(field string) *flow.Graph {
	f.t.Helper()
	xml := "<Flow><processType>AutoLaunchedFlow</processType><start><connector><targetReference>Find</targetReference></connector></start><recordLookups><name>Find</name><object>Account</object><queriedFields>" + field + "</queriedFields><outputReference>found</outputReference></recordLookups><variables><name>found</name><dataType>SObject</dataType><objectType>Account</objectType><isCollection>true</isCollection><isOutput>true</isOutput></variables></Flow>"
	g, report := flow.Compile(&f.catalog, []byte(xml))
	if !report.Supported {
		f.t.Fatal(report)
	}
	return g
}
func TestDeletedFieldFailsAtRun(t *testing.T) {
	f := recordProbe(t)
	ctx := t.Context()
	_, e := metadata.CreateFieldTx(ctx, f.db, f.p.Tenant, metadata.FieldInput{Object: "Account", Name: "Temporary__c", Label: "Temporary", Type: "Text", Length: 40})
	check(t, e)
	f.catalog, e = metadata.Load(ctx, f.db, f.p.Tenant)
	check(t, e)
	f.g = f.lookupGraph("Temporary__c")
	check(t, metadata.DeleteFieldTx(ctx, f.db, f.p.Tenant, "Account", "Temporary__c"))
	f.catalog, e = metadata.Load(ctx, f.db, f.p.Tenant)
	check(t, e)
	ex, e := policy.ForAPI(f.p, "65.0")
	check(t, e)
	f.tx = records.Bind(f.db, ex, f.catalog)
	for _, r := range f.run(nil, nil) {
		if r.OK || len(r.Errors) != 1 || r.Outputs["Flow__InterviewStatus"] != "Error" {
			t.Fatal(r)
		}
	}
}

// addUser creates a Standard User profile user and binds the fixture to it
// with private Account sharing and the given permissions.
func (f *recordFixture) addUser(id string, perms policy.Permissions) {
	f.t.Helper()
	ctx := f.t.Context()
	email := strings.ToLower(f.p.Tenant + "-" + id + "@example.invalid")
	_, e := f.db.Exec(ctx, "INSERT INTO public.users(id,tenant_id,username,username_canonical,password_hash,role) VALUES($1,$2,$3,$3,'','restricted')", id, f.p.Tenant, email)
	check(f.t, e)
	_, e = f.db.Exec(ctx, `INSERT INTO sc_setup.users(id,tenant_id,username,username_canonical,last_name,alias,email,profile_id,time_zone_sid_key,locale_sid_key,language_locale_key,email_encoding_key)
 SELECT $1,$2,$3,$3,'User','std',$3,id,'America/Los_Angeles','en_US','en_US','UTF-8' FROM sc_setup.profiles WHERE tenant_id=$2 AND name='Standard User'`, id, f.p.Tenant, email)
	check(f.t, e)
	check(f.t, records.RebuildSharing(ctx, f.db, f.p.Tenant))
	p := policy.Principal{Tenant: f.p.Tenant, User: id, Perms: perms, Sharing: policy.NewSharing(map[string]string{"Account": metadata.AccessNone})}
	ex, e := policy.ForAPI(p, "65.0")
	check(f.t, e)
	f.tx = records.Bind(f.db, ex, f.catalog)
}
func TestRunModes(t *testing.T) {
	f := recordProbe(t)
	_, e := f.tx.Create(t.Context(), "Account", map[string]any{"Name": "private"})
	check(t, e)
	f.g = f.lookupGraph("Name")
	// A user who can read Account but has no share on the record sees nothing in user context.
	f.addUser("005000000000053AAA", policytest.StandardUser(f.catalog.Objects))
	for _, mode := range []string{"", "DefaultMode"} {
		f.g.RunInMode = mode
		r := f.run(nil)[0]
		if rows, _ := r.Outputs["found"].([]any); !r.OK || len(rows) != 0 {
			t.Fatal(mode, r)
		}
	}
	// A user with no Account access: user context fails, system modes see by sharing or everything.
	f.addUser("005000000000052AAA", policy.Permissions{})
	ctx, a := f.tx.Automation(t.Context())
	id, e := a.Save(ctx, records.ModeSystemWithSharing, "Account", "", map[string]any{"Name": "owned"})
	check(t, e)
	for _, mode := range []string{"", "DefaultMode", "SystemModeWithSharing", "SystemModeWithoutSharing"} {
		f.g.RunInMode = mode
		r := f.run(nil)[0]
		if mode == "" || mode == "DefaultMode" {
			if r.OK || len(r.Errors) != 1 || r.Errors[0].StatusCode != "INVALID_TYPE" {
				t.Fatal(mode, r)
			}
			continue
		}
		if !r.OK {
			t.Fatal(mode, r)
		}
		rows := r.Outputs["found"].([]any)
		if mode == "SystemModeWithSharing" {
			if len(rows) != 1 || rows[0].(map[string]any)["Id"] != id {
				t.Fatal(mode, r)
			}
		} else if len(rows) != 2 {
			t.Fatal(mode, r)
		}
	}
}
