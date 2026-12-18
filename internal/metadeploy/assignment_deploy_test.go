package metadeploy

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/assignment"
	"salescompel/internal/contract"
	"salescompel/internal/mdapi"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"salescompel/internal/recordid"
	"salescompel/internal/records"
)

const leadRulesFile = "assignmentRules/Lead.assignmentRules"

var rollbackOnError = mdapi.DeployOptions{RollbackOnError: true}

func rulesFile(rules ...string) string {
	return `<?xml version="1.0" encoding="UTF-8"?>` + "\n" + `<AssignmentRules xmlns="http://soap.sforce.com/2006/04/metadata">` + "\n" +
		strings.Join(rules, "\n") + "\n</AssignmentRules>\n"
}

// ruleXML is one <assignmentRule>; each entry is the body of a <ruleEntry>.
func ruleXML(name string, active bool, entries ...string) string {
	out := fmt.Sprintf("    <assignmentRule>\n        <fullName>%s</fullName>\n        <active>%t</active>\n", name, active)
	for _, e := range entries {
		out += "        <ruleEntry>" + e + "</ruleEntry>\n"
	}
	return out + "    </assignmentRule>"
}

func userTo(to string) string {
	return "<assignedTo>" + to + "</assignedTo><assignedToType>User</assignedToType>"
}

const queueEntry = "<assignedTo>Synthetic_Queue</assignedTo><assignedToType>Queue</assignedToType>"

func criterionXML(field, op, value string) string {
	return "<criteriaItems><field>" + field + "</field><operation>" + op + "</operation><value>" + value + "</value></criteriaItems>"
}

func (f fixture) deployRules(object, content string, opts mdapi.DeployOptions) mdapi.DeployResult {
	f.t.Helper()
	files := map[string]string{"package.xml": manifestOf("AssignmentRules"), "assignmentRules/" + object + ".assignmentRules": content}
	return f.deploy(archive(f.t, files), opts)
}

// profileUser adds a user holding profile, with the assignment of the
// profile's own permission set that provisioning writes: policy.LoadPermissions
// reads a user's sets only through their assignments.
func (f fixture) profileUser(profile string) string {
	f.t.Helper()
	id := f.addUser(profile)
	link, err := recordid.New("0Pa")
	if err != nil {
		f.t.Fatal(err)
	}
	if _, err = f.Pool.Exec(f.ctx, `insert into sc_setup.permission_set_assignments(id,tenant_id,assignee_id,permission_set_id)
 select $1,tenant_id,$3,permission_set_id from sc_setup.profiles where tenant_id=$2 and name=$4`, link, f.tenant, id, profile); err != nil {
		f.t.Fatal(err)
	}
	return id
}

// leadUser adds a user holding profile and returns its id and username.
func (f fixture) leadUser(profile string) (string, string) {
	f.t.Helper()
	id := f.profileUser(profile)
	var name string
	if err := f.Pool.QueryRow(f.ctx, "select username from sc_setup.users where tenant_id=$1 and id=$2", f.tenant, id).Scan(&name); err != nil {
		f.t.Fatal(err)
	}
	return id, name
}

func (f fixture) deactivate(user string) {
	f.t.Helper()
	if _, err := f.Pool.Exec(f.ctx, "update sc_setup.users set is_active=false where tenant_id=$1 and id=$2", f.tenant, user); err != nil {
		f.t.Fatal(err)
	}
}

// ruleStates lists the tenant's rules as name:active:declared, by position.
func (f fixture) ruleStates() string {
	f.t.Helper()
	var out string
	if err := f.Pool.QueryRow(f.ctx, `select coalesce(string_agg(name||':'||active||':'||declared_active,' ' order by lower(sobject_type),position,name),'')
 from sc_setup.assignment_rules where tenant_id=$1`, f.tenant).Scan(&out); err != nil {
		f.t.Fatal(err)
	}
	return out
}

func (f fixture) ruleID(name string) string {
	f.t.Helper()
	var id string
	if err := f.Pool.QueryRow(f.ctx, "select id from sc_setup.assignment_rules where tenant_id=$1 and name=$2", f.tenant, name).Scan(&id); err != nil {
		f.t.Fatal(err)
	}
	return id
}

func (f fixture) storedRules(object string) string {
	f.t.Helper()
	var out string
	if err := f.Pool.QueryRow(f.ctx, "select convert_from(content,'UTF8') from sc_setup.metadata_components where tenant_id=$1 and type='AssignmentRules' and full_name=$2", f.tenant, object).Scan(&out); err != nil {
		f.t.Fatal(err)
	}
	return out
}

var reasonCode = regexp.MustCompile(`\(([a-z]+(?:-[a-z]+)+)\)`)

// codes lists the reason codes a deploy message names, in order.
func codes(text string) []string {
	var out []string
	for _, m := range reasonCode.FindAllStringSubmatch(text, -1) {
		out = append(out, m[1])
	}
	return out
}

func TestDeployAssignmentRulesActivates(t *testing.T) {
	f := setup(t)
	_, owner := f.leadUser("Standard User")
	criteria := "<booleanFilter>1 AND 2</booleanFilter>" + criterionXML("Lead.LeadSource", "equals", "Web") + criterionXML("Lead.Country", "equals", "US")
	file := rulesFile(ruleXML("R1", true, userTo(owner)+criteria, userTo(owner)), ruleXML("R2", false, userTo(owner)))
	r := f.deployRules("Lead", file, rollbackOnError)
	ms := messages(r, "AssignmentRules", "Lead")
	if !r.Success || len(ms) != 1 || ms[0].ProblemType != "" || !ms[0].Changed || !ms[0].Created {
		t.Fatalf("success %v, %+v %+v", r.Success, ms, r.Details.ComponentFailures)
	}
	if got := f.ruleStates(); got != "R1:true:true R2:false:false" {
		t.Fatalf("rules %q", got)
	}
	if n := f.count("select count(*) from sc_setup.assignment_rule_entries where tenant_id=$1"); n != 3 {
		t.Fatalf("%d entries", n)
	}
	if got := f.storedRules("Lead"); got != file {
		t.Fatalf("stored bytes %q", got)
	}
	if n := f.count("select count(*) from sc_setup.metadata_remainders where tenant_id=$1 and type='AssignmentRules'"); n != 0 {
		t.Fatalf("%d remainders", n)
	}
}

func TestDeployAssignmentQueueStaysInactive(t *testing.T) {
	f := setup(t)
	_, owner := f.leadUser("Standard User")
	file := rulesFile(ruleXML("R1", true, userTo(owner), queueEntry))
	for _, opts := range []mdapi.DeployOptions{{CheckOnly: true, RollbackOnError: true}, rollbackOnError} {
		r := f.deployRules("Lead", file, opts)
		ms := messages(r, "AssignmentRules", "Lead")
		w := problems(ms, "Warning")
		if !r.Success || len(ms) != 2 || ms[0].ProblemType != "Info" || len(w) != 1 ||
			!strings.HasPrefix(w[0], "Assignment rule R1 was stored inactive: entry 2 ") || !slices.Equal(codes(w[0]), []string{"queue-unsupported"}) {
			t.Fatalf("check only %v: success %v, %+v", opts.CheckOnly, r.Success, ms)
		}
		if opts.CheckOnly && f.ruleStates() != "" {
			t.Fatalf("a check-only deploy stored %q", f.ruleStates())
		}
	}
	if got := f.ruleStates(); got != "R1:false:true" {
		t.Fatalf("rules %q", got)
	}
	files := map[string]string{"package.xml": manifestOf("AssignmentRules"), leadRulesFile: file}
	if c := checked(t, f.check(archive(t, files)), "AssignmentRules", "Lead"); c.Outcome != OutcomeStored {
		t.Fatalf("Check outcome %s", c.Outcome)
	}
}

func TestDeployAssignmentUserReasons(t *testing.T) {
	f := setup(t)
	inactive, inactiveName := f.leadUser("Standard User")
	f.deactivate(inactive)
	_, noRead := f.leadUser("Minimum Access")
	for to, code := range map[string]string{"nobody@example.com": "user-not-found", inactiveName: "user-inactive", noRead: "user-cannot-read"} {
		r := f.deployRules("Lead", rulesFile(ruleXML("R1", true, userTo(to))), rollbackOnError)
		w := problems(messages(r, "AssignmentRules", "Lead"), "Warning")
		if !r.Success || len(w) != 1 || !strings.Contains(w[0], ": entry 1 ") || !slices.Equal(codes(w[0]), []string{code}) {
			t.Fatalf("%s: success %v, warnings %q", code, r.Success, w)
		}
		if got := f.ruleStates(); got != "R1:false:true" {
			t.Fatalf("%s: rules %q", code, got)
		}
	}
}

func TestDeployAssignmentCriteriaReasons(t *testing.T) {
	f := setup(t)
	values := "<visibleLines>4</visibleLines><valueSet><valueSetDefinition><value><fullName>A</fullName><default>false</default><label>A</label></value>" +
		"<value><fullName>B</fullName><default>false</default><label>B</label></value></valueSetDefinition></valueSet>"
	if r := f.files(map[string]string{"objects/Lead.object": "<CustomObject>" + fieldXML("Interests__c", "MultiselectPicklist", values) + "</CustomObject>"}); !r.Success {
		t.Fatal(r.ErrorMessage, r.Details)
	}
	if _, err := f.catalog().Field("Lead", "Interests__c"); err != nil {
		t.Fatal("the multi-select field was not created: ", err)
	}
	_, owner := f.leadUser("Standard User")
	cases := []struct{ name, entry, code string }{
		{"multi-select", criterionXML("Lead.Interests__c", "includes", "A"), "criteria-unsupported"},
		{"value field", "<criteriaItems><field>Lead.City</field><operation>equals</operation><valueField>Lead.State</valueField></criteriaItems>", "criteria-unsupported"},
		{"other object", criterionXML("Owner.Name", "equals", "Example"), "criteria-unsupported"},
		{"formula", "<formula>ISBLANK(Nope__c)</formula>", "formula-invalid"},
		{"filter", "<booleanFilter>1 OR 5</booleanFilter>" + criterionXML("Lead.Company", "equals", "Example Co") + criterionXML("Lead.City", "equals", "Springfield"), "boolean-filter-invalid"},
	}
	for _, c := range cases {
		r := f.deployRules("Lead", rulesFile(ruleXML("R1", true, userTo(owner)+c.entry)), rollbackOnError)
		w := problems(messages(r, "AssignmentRules", "Lead"), "Warning")
		if !r.Success || len(w) != 1 || !strings.Contains(w[0], ": entry 1 ") || !slices.Equal(codes(w[0]), []string{c.code}) {
			t.Fatalf("%s: success %v, warnings %q", c.name, r.Success, w)
		}
		if got := f.ruleStates(); got != "R1:false:true" {
			t.Fatalf("%s: rules %q", c.name, got)
		}
	}
}

func TestDeployAssignmentTemplateWarns(t *testing.T) {
	f := setup(t)
	_, owner := f.leadUser("Standard User")
	for _, c := range []struct{ extra, code string }{
		{"<template>unfiled$public/Example_Template</template>", "email-not-sent"},
		{"<notifyCcRecipients>cc@example.com</notifyCcRecipients>", "cc-not-used"},
	} {
		extra, code := c.extra, c.code
		r := f.deployRules("Lead", rulesFile(ruleXML("R1", true, userTo(owner)+extra)), rollbackOnError)
		ms := messages(r, "AssignmentRules", "Lead")
		w := problems(ms, "Warning")
		if !r.Success || len(problems(ms, "Info")) != 0 || len(w) != 1 || !strings.HasPrefix(w[0], "Assignment rule R1: entry 1 ") || !slices.Equal(codes(w[0]), []string{code}) {
			t.Fatalf("%s: success %v, %+v", code, r.Success, ms)
		}
		if got := f.ruleStates(); got != "R1:true:true" {
			t.Fatalf("%s: rules %q", code, got)
		}
	}
}

func TestDeployAssignmentTwoActiveFails(t *testing.T) {
	f := setup(t)
	r := f.deployRules("Lead", rulesFile(ruleXML("R1", true, userTo("one@example.com")), ruleXML("R2", true, userTo("two@example.com"))), rollbackOnError)
	if fs := r.Details.ComponentFailures; r.Success || len(fs) != 1 || fs[0].Problem != "Only one assignment rule can be active for Lead." {
		t.Fatalf("%+v", r.Details.ComponentFailures)
	}
	if f.ruleStates() != "" || f.count("select count(*) from sc_setup.metadata_components where tenant_id=$1 and type='AssignmentRules'") != 0 {
		t.Fatalf("stored after a refused file: rules %q", f.ruleStates())
	}
}

func TestDeployAssignmentReplaces(t *testing.T) {
	f := setup(t)
	_, owner := f.leadUser("Standard User")
	if r := f.deployRules("Lead", rulesFile(ruleXML("R1", true, userTo(owner)), ruleXML("R2", false, userTo(owner), userTo(owner))), rollbackOnError); !r.Success {
		t.Fatal(r.Details)
	}
	id := f.ruleID("R1")
	second := rulesFile(ruleXML("R1", false, userTo(owner)))
	r := f.deployRules("Lead", second, rollbackOnError)
	if ms := messages(r, "AssignmentRules", "Lead"); !r.Success || len(ms) != 1 || !ms[0].Changed || ms[0].Created {
		t.Fatalf("second deploy: %+v", ms)
	}
	if got := f.ruleStates(); got != "R1:false:false" || f.ruleID("R1") != id {
		t.Fatalf("rules %q, R1 id %s was %s", got, f.ruleID("R1"), id)
	}
	if n := f.count("select count(*) from sc_setup.assignment_rule_entries where tenant_id=$1"); n != 1 {
		t.Fatalf("%d entries left", n)
	}
	r = f.deployRules("Lead", second, rollbackOnError)
	if ms := messages(r, "AssignmentRules", "Lead"); !r.Success || len(ms) != 1 || ms[0].Changed {
		t.Fatalf("same file again: %+v", ms)
	}
}

func TestDeployCaseAssignmentRulesStored(t *testing.T) {
	f := setup(t)
	file := rulesFile(ruleXML("Cases", true, queueEntry))
	r := f.deployRules("Case", file, rollbackOnError)
	ms := messages(r, "AssignmentRules", "Case")
	if !r.Success || len(ms) != 1 || ms[0].ProblemType != "Info" || ms[0].Problem != storedText {
		t.Fatalf("success %v, %+v", r.Success, ms)
	}
	if f.ruleStates() != "" || f.storedRules("Case") != file {
		t.Fatalf("rules %q", f.ruleStates())
	}
	if n := f.count("select count(*) from sc_setup.metadata_remainders where tenant_id=$1 and type='AssignmentRules'"); n != 0 {
		t.Fatalf("%d remainders", n)
	}
}

func TestDestructiveAssignmentRules(t *testing.T) {
	f := setup(t)
	_, owner := f.leadUser("Standard User")
	if r := f.deployRules("Lead", rulesFile(ruleXML("R1", true, userTo(owner))), rollbackOnError); !r.Success {
		t.Fatal(r.Details)
	}
	r := f.destroy("AssignmentRules", "Lead")
	if fs := r.Details.ComponentFailures; r.Success || len(fs) != 1 || fs[0].Problem != "Cannot delete the active assignment rule R1." || f.ruleStates() != "R1:true:true" {
		t.Fatalf("%+v, rules %q", r.Details.ComponentFailures, f.ruleStates())
	}
	if r = f.deployRules("Lead", rulesFile(ruleXML("R1", false, userTo(owner))), rollbackOnError); !r.Success {
		t.Fatal(r.Details)
	}
	if r = f.destroy("AssignmentRules", "Lead"); !r.Success {
		t.Fatal(r.Details)
	}
	if f.ruleStates() != "" || f.count("select count(*) from sc_setup.assignment_rule_entries where tenant_id=$1") != 0 ||
		f.count("select count(*) from sc_setup.metadata_components where tenant_id=$1 and type='AssignmentRules'") != 0 {
		t.Fatalf("left after the delete: rules %q", f.ruleStates())
	}
	if r = f.destroy("AssignmentRules", "Lead"); !r.Success || len(problems(messages(r, "AssignmentRules", "Lead"), "Warning")) != 1 {
		t.Fatalf("second delete: %+v", r.Details)
	}
}

// A later operation of the same deploy (here a post-destructive delete of the
// field the active rule's criteria read) fails the whole deploy (D76-05).
func TestDeployAssignmentFieldDeletedAfter(t *testing.T) {
	f := setup(t)
	if r := f.files(map[string]string{"objects/Lead.object": "<CustomObject>" + fieldXML("Interest__c", "Text", "<length>80</length>") + "</CustomObject>"}); !r.Success {
		t.Fatal(r.ErrorMessage, r.Details)
	}
	_, owner := f.leadUser("Standard User")
	post := mdapi.Package{Types: []mdapi.PackageType{member("CustomField", "Lead.Interest__c")}}
	files := map[string]string{"package.xml": manifestOf("AssignmentRules"), leadRulesFile: rulesFile(ruleXML("R1", true, userTo(owner)+criterionXML("Lead.Interest__c", "equals", "Web")))}
	files["destructiveChangesPost.xml"] = string(post.Marshal())
	r := f.deploy(archive(t, files), rollbackOnError)
	if r.Success || r.Status != "Failed" || !strings.Contains(r.ErrorMessage, "assignment rule R1 would no longer run") || !strings.Contains(r.ErrorMessage, "(criteria-unsupported)") {
		t.Fatalf("status %s, %q, %+v", r.Status, r.ErrorMessage, r.Details)
	}
	if got := f.ruleStates(); got != "" {
		t.Fatalf("rules %q after the failed deploy", got)
	}
	if _, err := f.catalog().Field("Lead", "Interest__c"); err != nil {
		t.Fatal("the field is gone: ", err)
	}
}

var errOwnerProbe = errors.New("owner probe: roll back")

// ownerAccepted creates a Lead owned by owner through the records pipeline,
// run by admin, and rolls it back. It reports whether the pipeline's owner
// check (records.checkOwner) let owner through; a refusal must be that
// check's INVALID_CROSS_REFERENCE_KEY on OwnerId.
func (f fixture) ownerAccepted(admin, owner string) bool {
	f.t.Helper()
	e := policy.ExecutionContext{Principal: policy.Principal{Tenant: f.tenant, User: admin}, APIVersion: "65.0", PrivilegeMode: "user", SharingMode: "tenant"}
	var created error
	err := records.WithTenantTx(f.ctx, f.Pool, e, func(tx pgx.Tx) error {
		catalog, err := metadata.Load(f.ctx, tx, f.tenant)
		if err != nil {
			return err
		}
		perms, _, err := policy.LoadPermissions(f.ctx, tx, f.tenant, admin)
		if err != nil {
			return err
		}
		e.Principal.Perms, e.Principal.Catalog = perms, &catalog
		_, created = records.Bind(tx, e, catalog).Create(f.ctx, "Lead", map[string]any{"LastName": "Owner check", "Company": "Example Co", "OwnerId": owner})
		return errOwnerProbe
	})
	if !errors.Is(err, errOwnerProbe) {
		f.t.Fatal(err)
	}
	if created == nil {
		return true
	}
	var api *contract.APIError
	if !errors.As(created, &api) || api.Code != "INVALID_CROSS_REFERENCE_KEY" || !slices.Equal(api.Fields, []string{"OwnerId"}) {
		f.t.Fatalf("Lead owned by %s: %v", owner, created)
	}
	return false
}

func reasonCodes(rs []AssignmentReason) []string {
	out := []string{}
	for _, r := range rs {
		out = append(out, fmt.Sprintf("%s %d %s", r.Rule, r.Entry, r.Code))
	}
	return out
}

func TestCheckAssignmentMatchesCheckOwner(t *testing.T) {
	f := setup(t)
	admin := f.profileUser("System Administrator")
	reader, readerName := f.leadUser("Standard User")
	inactive := f.profileUser("Standard User")
	f.deactivate(inactive)
	noRead := f.profileUser("Minimum Access")
	missing, err := recordid.New("005")
	if err != nil {
		t.Fatal(err)
	}
	stranger := setup(t).profileUser("Standard User") // a Lead reader of another tenant
	tx, err := f.Pool.Begin(f.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(f.ctx)
	snap, err := metadata.Load(f.ctx, tx, f.tenant)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ name, user, code string }{
		{"active reader", reader, ""}, {"inactive user", inactive, "user-inactive"}, {"no Lead read", noRead, "user-cannot-read"},
		{"no such user", missing, "user-not-found"}, {"user of another tenant", stranger, "user-not-found"},
	} {
		rule := assignment.Rule{Name: "R1", Object: "Lead", Entries: []assignment.Entry{{Order: 1, AssignedTo: c.user, AssignedToType: "User"}}}
		report := CheckAssignmentRule(f.ctx, tx, &snap, rule, true)
		accepted := f.ownerAccepted(admin, c.user)
		want := []string{}
		if c.code != "" {
			want = []string{"R1 1 " + c.code}
		}
		if report.Runs != accepted || accepted != (c.code == "") || !slices.Equal(reasonCodes(report.Reasons), want) {
			t.Fatalf("%s: check runs %v %v, records accepts %v", c.name, report.Runs, report.Reasons, accepted)
		}
	}
	// A username names the same user, in any case.
	byName := assignment.Rule{Name: "R1", Object: "Lead", Entries: []assignment.Entry{{Order: 1, AssignedTo: strings.ToUpper(readerName), AssignedToType: "User"}}}
	if report := CheckAssignmentRule(f.ctx, tx, &snap, byName, true); !report.Runs || !slices.Equal(reasonCodes(report.Reasons), []string{}) {
		t.Fatalf("username %s: %v", readerName, report.Reasons)
	}
}

func TestCheckAssignmentWithoutUsers(t *testing.T) {
	f := setup(t)
	snap := f.catalog()
	user := func(order int) assignment.Entry {
		return assignment.Entry{Order: order, AssignedTo: "nobody@example.com", AssignedToType: "User"}
	}
	queue, criteria, formulaEntry, filter, email := user(2), user(3), user(4), user(5), user(6)
	queue.AssignedTo, queue.AssignedToType = "Synthetic_Queue", "Queue"
	criteria.Criteria = []assignment.Criterion{{Field: "Owner.Name", Operation: "equals", Value: "Example"}}
	formulaEntry.Formula = "ISBLANK(Nope__c)"
	filter.BooleanFilter, filter.Criteria = "1 OR 5", []assignment.Criterion{{Field: "Lead.Company", Operation: "equals", Value: "Example Co"}}
	email.Template, email.NotifyCcRecipients = "unfiled$public/Example_Template", "cc@example.com"
	rule := assignment.Rule{Name: "R1", Object: "Lead", Entries: []assignment.Entry{user(1), queue, criteria, formulaEntry, filter, email}}
	report := CheckAssignmentRule(f.ctx, nil, &snap, rule, false)
	wantReasons := []string{"R1 2 queue-unsupported", "R1 3 criteria-unsupported", "R1 4 formula-invalid", "R1 5 boolean-filter-invalid"}
	wantWarnings := []string{"R1 6 email-not-sent", "R1 6 cc-not-used"}
	if report.Runs || !slices.Equal(reasonCodes(report.Reasons), wantReasons) || !slices.Equal(reasonCodes(report.Warnings), wantWarnings) {
		t.Fatalf("%+v", report)
	}
	for _, r := range append(report.Reasons, report.Warnings...) {
		if !strings.HasPrefix(r.Message, fmt.Sprintf("entry %d ", r.Entry)) {
			t.Fatalf("message %q", r.Message)
		}
	}
	clean := assignment.Rule{Name: "R2", Object: "Lead", Entries: []assignment.Entry{user(1)}}
	clean.Entries[0].Criteria = []assignment.Criterion{{Field: "Lead.LeadSource", Operation: "equals", Value: "Web"}}
	if report = CheckAssignmentRule(f.ctx, nil, &snap, clean, false); !report.Runs || report.Reasons == nil || report.Warnings == nil ||
		len(report.Reasons)+len(report.Warnings) != 0 {
		t.Fatalf("clean rule: %+v", report)
	}
	// A valid formula beside valid criteria (stored by migration 0034 without
	// Parse) can't run: evaluation would drop the criteria.
	mixed := clean
	mixed.Entries = []assignment.Entry{clean.Entries[0]}
	mixed.Entries[0].Formula = "ISNEW()"
	if report = CheckAssignmentRule(f.ctx, nil, &snap, mixed, false); report.Runs ||
		!slices.Equal(reasonCodes(report.Reasons), []string{"R2 1 criteria-unsupported"}) {
		t.Fatalf("formula and criteria: %+v", report)
	}
}
