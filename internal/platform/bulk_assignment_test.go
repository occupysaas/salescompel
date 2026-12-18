package platform

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/assignment"
	"salescompel/internal/bulk"
	"salescompel/internal/metadata"
	"salescompel/internal/recordid"
)

// Bulk API 2.0 assignmentRuleId (Plan 76, D76-10, O1). Users, records and
// rules are synthetic.

// runAssignJob creates, uploads, closes and runs an ingest job, and fails
// unless every one of its n rows succeeded.
func (f assignHTTP) runAssignJob(body, csv string, n int) string {
	f.t.Helper()
	id := f.closedIngest(body, csv)
	f.runBulkJob(id)
	m := f.bulkMap(f.bulkJSON("GET", "jobs/ingest/"+id, ""), 200)
	if m["state"] != "JobComplete" || m["numberRecordsProcessed"] != float64(n) || m["numberRecordsFailed"] != float64(0) {
		failed := f.bulkJSON("GET", "jobs/ingest/"+id+"/failedResults", "")
		f.t.Fatalf("job %s: %v\nfailed: %s", body, m, failed.Body.String())
	}
	return id
}

// bulkLeadOwners returns the OwnerId of every Lead whose Company starts with
// prefix, read as the administrator through one SOQL query.
func (f assignHTTP) bulkLeadOwners(prefix string) []string {
	f.t.Helper()
	code, body := f.query("SELECT OwnerId FROM Lead WHERE Company LIKE '" + prefix + "%'")
	m, _ := body.(map[string]any)
	list, ok := m["records"].([]any)
	if code != 200 || !ok || m["done"] != true {
		f.t.Fatalf("Leads of %s: %d %v", prefix, code, body)
	}
	owners := []string{}
	for _, r := range list {
		owner, _ := r.(map[string]any)["OwnerId"].(string)
		owners = append(owners, owner)
	}
	return owners
}

// wantBulkOwners fails unless exactly n Leads start with prefix, each owned
// by want.
func (f assignHTTP) wantBulkOwners(what, prefix string, n int, want string) {
	f.t.Helper()
	owners := f.bulkLeadOwners(prefix)
	if len(owners) != n {
		f.t.Fatalf("%s: %d Leads of %s, want %d", what, len(owners), prefix, n)
	}
	for i, o := range owners {
		if o != want {
			f.t.Fatalf("%s: Lead %d of %s is owned by %s, want %s", what, i, prefix, o, want)
		}
	}
}

// bulkRuleOption is the assignmentRuleId kept in the stored job's options.
func (f assignHTTP) bulkRuleOption(id string) string {
	f.t.Helper()
	j, e := f.s.Bulk().Get(context.Background(), Principal{Tenant: f.tenant, User: f.user}, bulk.KindIngest, id)
	if e != nil {
		f.t.Fatal(e)
	}
	var o struct {
		AssignmentRuleID *string `json:"assignmentRuleId"`
	}
	if e = json.Unmarshal(j.Options, &o); e != nil {
		f.t.Fatalf("options %q: %v", j.Options, e)
	}
	if o.AssignmentRuleID == nil {
		return ""
	}
	return *o.AssignmentRuleID
}

func (f readFixture) bulkJobCount() int {
	return f.setupCount("SELECT count(*)::int FROM sc_bulk.jobs WHERE tenant_id=$1")
}

// TestBulkAssignmentRuleID: a Lead insert or upsert job runs the named rule
// on every row, across chunks; an update job and a job without the ID assign
// nothing (Review Focus 5).
func TestBulkAssignmentRuleID(t *testing.T) {
	f := newAssignHTTP(t)
	r1 := f.rules["R1"]

	// 401 rows: chunks of 200, 200 and 1. R1, the active rule, gives B for
	// LeadSource Other.
	var csv strings.Builder
	csv.WriteString("LastName,Company,LeadSource\n")
	for i := 1; i <= 401; i++ {
		fmt.Fprintf(&csv, "Bulk %03d,Bulk Assign %03d,Other\n", i, i)
	}
	id := f.runAssignJob(`{"object":"Lead","operation":"insert","assignmentRuleId":"`+r1+`"}`, csv.String(), 401)
	if got := f.bulkRuleOption(id); got != r1 {
		t.Fatalf("options of the 18-character job: %q, want %q", got, r1)
	}
	f.wantBulkOwners("insert with R1", "Bulk Assign ", 401, f.ub.user)

	// The 15-character form is accepted and stored in its 18-character form.
	short := f.newIngest(`{"object":"Lead","operation":"insert","assignmentRuleId":"` + r1[:15] + `"}`)
	if got := f.bulkRuleOption(short); got != r1 {
		t.Fatalf("options of the 15-character job: %q, want %q", got, r1)
	}

	// Upsert by an external ID assigns the rows it creates and the row that
	// matches an existing Lead (owned by the administrator before the job).
	in := metadata.FieldInput{Object: "Lead", Name: "Assign_Key__c", Label: "Assign Key", Type: "Text", Length: 40, ExternalID: true}
	if _, e := metadata.CreateField(context.Background(), f.s.pool, f.tenant, in); e != nil {
		t.Fatal(e)
	}
	if code, out := f.assignDo("POST", "sobjects/Lead", `{"LastName":"Up 3","Company":"Bulk Upsert 3","LeadSource":"Other","Assign_Key__c":"bulk-up-3"}`, hdr("FALSE")); code != 201 {
		t.Fatalf("existing Lead: %d %v", code, out)
	}
	f.wantLeadOwner("existing Lead before the upsert", "Bulk Upsert 3", f.user)
	f.runAssignJob(`{"object":"Lead","operation":"upsert","externalIdFieldName":"Assign_Key__c","assignmentRuleId":"`+r1+`"}`,
		"LastName,Company,LeadSource,Assign_Key__c\nUp 1,Bulk Upsert 1,Other,bulk-up-1\nUp 2,Bulk Upsert 2,Other,bulk-up-2\nUp 3,Bulk Upsert 3,Other,bulk-up-3\n", 3)
	f.wantBulkOwners("upsert with R1", "Bulk Upsert ", 3, f.ub.user)

	// An update job with the ID is accepted but assigns nothing, although
	// R1 would give A for Web.
	a := f.postLead("Bulk Update 1", "Other", hdr("FALSE"))
	b := f.postLead("Bulk Update 2", "Other", hdr("FALSE"))
	f.runAssignJob(`{"object":"Lead","operation":"update","assignmentRuleId":"`+r1+`"}`, "Id,LeadSource\n"+a+",Web\n"+b+",Web\n", 2)
	f.wantBulkOwners("update with R1", "Bulk Update ", 2, f.user)

	// Without the ID nothing assigns, although R1 is active.
	plain := f.runAssignJob(`{"object":"Lead","operation":"insert"}`, "LastName,Company,LeadSource\nP 1,Bulk Plain 1,Web\nP 2,Bulk Plain 2,Web\n", 2)
	if got := f.bulkRuleOption(plain); got != "" {
		t.Fatalf("options of a job without the ID: %q", got)
	}
	f.wantBulkOwners("insert without the ID", "Bulk Plain ", 2, f.user)
}

// TestBulkAssignmentRuleDeactivated: a job whose rule is deactivated after
// creation fails each row with the header's error and stores no Lead
// (D76-09).
func TestBulkAssignmentRuleDeactivated(t *testing.T) {
	f := newAssignHTTP(t)
	id := f.closedIngest(`{"object":"Lead","operation":"insert","assignmentRuleId":"`+f.rules["R1"]+`"}`,
		"LastName,Company,LeadSource\nOff 1,Bulk Off 1,Other\nOff 2,Bulk Off 2,Other\n")
	err := metadata.OwnerTx(context.Background(), f.s.pool, f.tenant, func(tx pgx.Tx) error {
		return assignment.SetActive(context.Background(), tx, f.rules["R1"], false)
	})
	if err != nil {
		t.Fatal(err)
	}
	f.runBulkJob(id)
	m := f.bulkMap(f.bulkJSON("GET", "jobs/ingest/"+id, ""), 200)
	failed := f.bulkJSON("GET", "jobs/ingest/"+id+"/failedResults", "").Body.String()
	if m["state"] != "JobComplete" || m["numberRecordsProcessed"] != float64(2) || m["numberRecordsFailed"] != float64(2) ||
		strings.Count(failed, "INVALID_CROSS_REFERENCE_KEY:Invalid assignment rule ID") != 2 {
		t.Fatalf("job %s: %v\nfailed: %s", id, m, failed)
	}
	f.wantBulkOwners("rows of the deactivated rule", "Bulk Off ", 0, "")
}

// TestBulkAssignmentRuleIDInvalid: an ID that names no active Lead rule of
// the tenant, or any ID on a job of another object, refuses the job with O1's
// error, and no job is stored.
func TestBulkAssignmentRuleIDInvalid(t *testing.T) {
	f := newAssignHTTP(t)
	other := newWriteFixture(t)
	if other.tenant == f.tenant {
		t.Fatal("one tenant")
	}
	theirs := installLeadRules(other.readFixture, "T2", leadRule("T2", leadEntry(other.user)))["T2"]
	unknown, err := recordid.New("01Q")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ name, object, value string }{
		{"unknown ID", "Lead", unknown},
		{"another tenant's rule", "Lead", theirs},
		{"another tenant's rule, 15 characters", "Lead", theirs[:15]},
		{"not an ID", "Lead", "notAnId"},
		{"an inactive rule (D76-09)", "Lead", f.rules["R2"]},
		{"an inactive rule, 15 characters", "Lead", f.rules["R2"][:15]},
		{"a Lead rule on an Account job", "Account", f.rules["R1"]},
	} {
		before := f.bulkJobCount()
		w := f.bulkJSON("POST", "jobs/ingest", `{"object":"`+c.object+`","operation":"insert","assignmentRuleId":"`+c.value+`"}`)
		var got []map[string]any
		want := "InvalidJob : Invalid assignment rule id: " + c.value
		if e := json.Unmarshal(w.Body.Bytes(), &got); e != nil || w.Code != 400 || len(got) != 1 ||
			got[0]["errorCode"] != "INVALIDJOB" || got[0]["message"] != want {
			t.Fatalf("%s: %d %s, want 400 INVALIDJOB %q", c.name, w.Code, w.Body.String(), want)
		}
		if after := f.bulkJobCount(); after != before {
			t.Fatalf("%s: %d jobs, then %d", c.name, before, after)
		}
	}
	// An existing error keeps its precedence over a bad ID.
	w := f.bulkJSON("POST", "jobs/ingest", `{"object":"Lead","operation":"upsert","assignmentRuleId":"notAnId"}`)
	if want := "InvalidJob : External ID was blank for Lead. An External ID must be specified for upsert."; w.Code != 400 || !strings.Contains(w.Body.String(), want) {
		t.Fatalf("upsert without external ID and a bad rule ID: %d %s, want %q", w.Code, w.Body.String(), want)
	}
}

// TestBulkRefusesAssignmentRuleWrites: AssignmentRule is read-only through
// Bulk as on every other path; jobs that would write it are refused at
// creation, also for the administrator (Modify All Data).
func TestBulkRefusesAssignmentRuleWrites(t *testing.T) {
	f := newAssignHTTP(t)
	before := f.bulkJobCount()
	for _, c := range []struct{ operation, message string }{
		{"insert", "InvalidJob : No create access for object:AssignmentRule"},
		{"update", "InvalidJob : No update access for object:AssignmentRule"},
		{"delete", "InvalidJob : No delete access for object:AssignmentRule"},
	} {
		w := f.bulkJSON("POST", "jobs/ingest", `{"object":"AssignmentRule","operation":"`+c.operation+`"}`)
		var got []map[string]any
		if e := json.Unmarshal(w.Body.Bytes(), &got); e != nil || w.Code != 400 || len(got) != 1 ||
			got[0]["errorCode"] != "INVALIDJOB" || got[0]["message"] != c.message {
			t.Fatalf("%s: %d %s, want 400 INVALIDJOB %q", c.operation, w.Code, w.Body.String(), c.message)
		}
	}
	if after := f.bulkJobCount(); after != before {
		t.Fatalf("%d jobs, then %d", before, after)
	}
}
