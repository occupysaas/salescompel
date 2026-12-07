package metadeploy

import (
	"context"
	"errors"
	"os"
	"salescompel/internal/mdapi"
	"salescompel/internal/recordid"
	"salescompel/internal/records"
	"strings"
	"testing"
	"time"
)

// addUser inserts a user holding the named profile and returns its id.
func (f fixture) addUser(profile string) string {
	f.t.Helper()
	id, err := recordid.New("005")
	if err != nil {
		f.t.Fatal(err)
	}
	login := strings.ToLower(id) + "@example.invalid"
	if _, err = f.Pool.Exec(f.ctx, "insert into public.users(id,tenant_id,username,username_canonical,password_hash,role) values($1,$2,$3,$3,'','admin')", id, f.tenant, login); err != nil {
		f.t.Fatal(err)
	}
	_, err = f.Pool.Exec(f.ctx, `insert into sc_setup.users(id,tenant_id,username,username_canonical,last_name,alias,email,profile_id,time_zone_sid_key,locale_sid_key,language_locale_key,email_encoding_key) select $1,$2,$3,$3,'Example','example',$3,id,'UTC','en_US','en_US','UTF-8' from sc_setup.profiles where tenant_id=$2 and name=$4`, id, f.tenant, login, profile)
	if err != nil {
		f.t.Fatal(err)
	}
	return id
}
func (f fixture) count(query string, args ...any) int {
	f.t.Helper()
	var n int
	if err := f.Pool.QueryRow(f.ctx, query, append([]any{f.tenant}, args...)...).Scan(&n); err != nil {
		f.t.Fatal(err)
	}
	return n
}
func (f fixture) destroy(kind, name string) mdapi.DeployResult {
	p := mdapi.Package{Types: []mdapi.PackageType{member(kind, name)}}
	return f.files(map[string]string{"destructiveChanges.xml": string(p.Marshal())})
}
func (f fixture) twoRecordTypes() {
	b, err := os.ReadFile("testdata/Compat_P35_Obj__c.object")
	if err != nil {
		f.t.Fatal(err)
	}
	src := strings.Replace(string(b), "</CustomObject>", "<recordTypes><fullName>Other</fullName><active>true</active><label>Other</label></recordTypes></CustomObject>", 1)
	if r := f.deploy(archive(f.t, map[string]string{"objects/Compat_P35_Obj__c.object": src}), mdapi.DeployOptions{}); !r.Success {
		f.t.Fatal(r.Details)
	}
}

func TestRetrieveStoredWholeChildren(t *testing.T) {
	f := setup(t)
	const view = "<listViews><fullName>Example</fullName><columns>Name</columns></listViews>"
	r := f.files(map[string]string{"objects/Case.object": "<CustomObject>" + view + "</CustomObject>", "objects/Compat__mdt.object": "<CustomObject>" + view + "</CustomObject>"})
	if !r.Success {
		t.Fatal(r.Details)
	}
	for _, tc := range []struct{ file, name string }{{"objects/Case.object", "Case.Example"}, {"objects/Compat__mdt.object", "Compat__mdt.Example"}} {
		a, res := f.retrieve(member("ListView", tc.name))
		if len(res.Messages) != 0 || !strings.Contains(string(a.Files[tc.file]), "<listViews>") {
			t.Fatal(tc.name, res.Messages, a.Files)
		}
	}
	a, res := f.retrieve(member("ListView", "*"))
	if len(res.Messages) != 0 || !strings.Contains(string(a.Files["objects/Case.object"]), "<listViews>") || !strings.Contains(string(a.Files["objects/Compat__mdt.object"]), "<listViews>") {
		t.Fatal(res.Messages, a.Files)
	}
}

func TestDestructiveRefusals(t *testing.T) {
	f := setup(t)
	check := func(r mdapi.DeployResult, problem string) {
		t.Helper()
		if r.Success || len(r.Details.ComponentFailures) != 1 || r.Details.ComponentFailures[0].Problem != problem {
			t.Fatal(r.ErrorMessage, r.Details)
		}
	}
	if r := f.component("Profile", "profiles/Used.profile", "<Profile><userLicense>Salesforce</userLicense></Profile>"); !r.Success {
		t.Fatal(r.Details)
	}
	f.addUser("Used")
	check(f.destroy("Profile", "Used"), "This profile is assigned to users and can't be deleted")
	if f.count("select count(*) from sc_setup.profiles where tenant_id=$1 and name='Used'") != 1 {
		t.Fatal("profile deleted")
	}
	if r := f.component("PermissionSet", "permissionsets/Assigned.permissionset", "<PermissionSet><label>Assigned</label></PermissionSet>"); !r.Success {
		t.Fatal(r.Details)
	}
	user := f.addUser("Standard User")
	_, err := f.Pool.Exec(f.ctx, "insert into sc_setup.permission_set_assignments(id,tenant_id,assignee_id,permission_set_id) select '0Pa000000000001',$1,$2,id from sc_setup.permission_sets where tenant_id=$1 and name='Assigned'", f.tenant, user)
	if err != nil {
		t.Fatal(err)
	}
	check(f.destroy("PermissionSet", "Assigned"), "This permission set is assigned to users and can't be deleted")
	if f.count("select count(*) from sc_setup.permission_sets where tenant_id=$1 and name='Assigned'") != 1 {
		t.Fatal("permission set deleted")
	}
	if r := f.component("Layout", "layouts/Account-Assigned.layout", "<Layout/>"); !r.Success {
		t.Fatal(r.Details)
	}
	if r := f.component("Profile", "profiles/Used.profile", "<Profile><layoutAssignments><layout>Account-Assigned</layout></layoutAssignments></Profile>"); !r.Success {
		t.Fatal(r.Details)
	}
	check(f.destroy("Layout", "Account-Assigned"), "This layout is assigned to profiles and can't be deleted")
	if f.count("select count(*) from sc_setup.layouts where tenant_id=$1 and name='Assigned'") != 1 {
		t.Fatal("layout deleted")
	}
}

func TestProfileOverlayModelled(t *testing.T) {
	f := setup(t)
	f.twoRecordTypes()
	user := f.addUser("System Administrator")
	perm := func(column string) bool {
		var v bool
		if err := f.Pool.QueryRow(f.ctx, "select "+column+" from sc_setup.permission_sets s join sc_setup.profiles p on (p.tenant_id,p.permission_set_id)=(s.tenant_id,s.id) where p.tenant_id=$1 and p.name='System Administrator'", f.tenant).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	if !perm("permissions_api_enabled") || !perm("permissions_view_all_data") {
		t.Fatal("seed lacks the permissions the test needs")
	}
	r := f.component("Profile", "profiles/Admin.profile", "<Profile><userPermissions><enabled>false</enabled><name>ApiEnabled</name></userPermissions></Profile>")
	if !r.Success || perm("permissions_api_enabled") || !perm("permissions_view_all_data") {
		t.Fatal(r.Details)
	}
	read := func() bool {
		var v bool
		err := f.Pool.QueryRow(f.ctx, "select permissions_read from sc_setup.object_permissions o join sc_setup.profiles p on (p.tenant_id,p.permission_set_id)=(o.tenant_id,o.parent_id) where p.tenant_id=$1 and p.name='System Administrator' and o.sobject_type='Account'", f.tenant).Scan(&v)
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	account := func(v string) {
		t.Helper()
		if r := f.component("Profile", "profiles/Admin.profile", "<Profile><objectPermissions><object>Account</object><allowRead>"+v+"</allowRead></objectPermissions></Profile>"); !r.Success {
			t.Fatal(r.Details)
		}
	}
	account("false")
	if read() {
		t.Fatal("allowRead not cleared")
	}
	account("true")
	if !read() {
		t.Fatal("allowRead not set")
	}
	_, def, err := records.AvailableRecordTypes(f.ctx, f.Pool, f.tenant, user, "Compat_P35_Obj__c")
	if err != nil {
		t.Fatal(err)
	}
	vis := func(name string) string {
		return "<recordTypeVisibilities><recordType>Compat_P35_Obj__c." + name + "</recordType><visible>true</visible><default>true</default></recordTypeVisibilities>"
	}
	typeID := func(name string) string {
		var id string
		if err := f.Pool.QueryRow(f.ctx, "select id from sc_setup.record_types where tenant_id=$1 and developer_name=$2", f.tenant, name).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	for _, name := range []string{"Normal", "Other"} {
		if r := f.component("Profile", "profiles/Admin.profile", "<Profile>"+vis(name)+"</Profile>"); !r.Success {
			t.Fatal(r.Details)
		}
		_, got, err := records.AvailableRecordTypes(f.ctx, f.Pool, f.tenant, user, "Compat_P35_Obj__c")
		if err != nil || got != typeID(name) || got == def {
			t.Fatal(name, got, def, err)
		}
		def = got
		if n := f.count("select count(*) from sc_setup.record_type_visibilities where tenant_id=$1 and sobject_type='Compat_P35_Obj__c' and is_default"); n != 1 {
			t.Fatal("defaults", n)
		}
	}
	for _, tc := range []struct{ body, problem string }{
		{"<objectPermissions><object>Missing__c</object><allowRead>true</allowRead></objectPermissions>", "In field: object - no CustomObject named Missing__c found"},
		{"<recordTypeVisibilities><recordType>Compat_P35_Obj__c.Missing</recordType><visible>true</visible></recordTypeVisibilities>", "In field: recordType - no RecordType named Compat_P35_Obj__c.Missing found"},
		{"<layoutAssignments><layout>Compat_P35_Obj__c-Missing</layout></layoutAssignments>", "In field: layout - no Layout named Compat_P35_Obj__c-Missing found"},
	} {
		r := f.component("Profile", "profiles/Admin.profile", "<Profile>"+tc.body+"</Profile>")
		if len(r.Details.ComponentFailures) != 1 || r.Details.ComponentFailures[0].Problem != tc.problem {
			t.Fatal(tc.problem, r.Details)
		}
	}
}

func TestPermissionSetWithoutDescription(t *testing.T) {
	f := setup(t)
	if r := f.component("PermissionSet", "permissionsets/Plain.permissionset", "<PermissionSet><label>Plain</label></PermissionSet>"); !r.Success {
		t.Fatal(r.Details)
	}
	a, _ := f.retrieve(member("PermissionSet", "Plain"))
	body := string(a.Files["permissionsets/Plain.permissionset"])
	if strings.Contains(body, "description") {
		t.Fatal(body)
	}
	r := f.component("PermissionSet", "permissionsets/Plain.permissionset", body)
	if !r.Success || len(r.Details.ComponentSuccesses) == 0 {
		t.Fatal(r.Details)
	}
	for _, c := range r.Details.ComponentSuccesses {
		if c.FullName == "Plain" && (c.Changed || c.Created) {
			t.Fatal("redeploy of a retrieved set changed it", c)
		}
	}
}

func TestInterruptedJobsSweep(t *testing.T) {
	f := setup(t)
	did, err := StartDeploy(f.ctx, f.Pool, f.tenant, "fixture", []byte("x"), mdapi.DeployOptions{})
	if err != nil {
		t.Fatal(err)
	}
	rid, err := StartRetrieve(f.ctx, f.Pool, f.tenant, "fixture", mdapi.RetrieveRequest{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.Pool.Exec(f.ctx, "update sc_setup.metadata_jobs set status='InProgress' where tenant_id=$1", f.tenant); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(f.ctx, 2*time.Second)
	defer cancel()
	if err := f.Run(ctx); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal(err)
	}
	d, err := DeployStatus(f.ctx, f.Pool, f.tenant, did, false)
	if err != nil || d.Status != "Failed" || d.ErrorMessage != "The deployment was interrupted" {
		t.Fatal(d, err)
	}
	r, err := RetrieveStatus(f.ctx, f.Pool, f.tenant, rid, false)
	if err != nil || r.Status != "Failed" || r.ErrorMessage != "The retrieval was interrupted" {
		t.Fatal(r, err)
	}
}

func TestLayoutNamesPercentDecoded(t *testing.T) {
	f := setup(t)
	const encoded = "Account-Account %28Marketing%29 Layout"
	if r := f.component("Layout", "layouts/"+encoded+".layout", "<Layout/>"); !r.Success {
		t.Fatal(r.Details)
	}
	if f.count("select count(*) from sc_setup.layouts where tenant_id=$1 and name='Account (Marketing) Layout'") != 1 {
		t.Fatal("name not decoded")
	}
	p, err := ListMetadata(f.ctx, f.Pool, f.tenant, []mdapi.ListQuery{{Type: "Layout"}})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, v := range p {
		found = found || v.FullName == encoded
	}
	if !found {
		t.Fatal(p)
	}
	a, _ := f.retrieve(member("Layout", encoded))
	if _, ok := a.Files["layouts/"+encoded+".layout"]; !ok {
		t.Fatal(a.Files)
	}
	if r := f.component("Profile", "profiles/Admin.profile", "<Profile><layoutAssignments><layout>"+encoded+"</layout></layoutAssignments></Profile>"); !r.Success {
		t.Fatal(r.Details)
	}
	if r := f.destroy("Layout", encoded); r.Success {
		t.Fatal("assigned layout deleted")
	}
}
