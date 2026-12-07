package metadeploy

import (
	"salescompel/internal/mdapi"
	"testing"
)

func TestProfileNames(t *testing.T) {
	for name, full := range map[string]string{"System Administrator": "Admin", "Read Only": "ReadOnly", "Standard User": "Standard", "Minimum Access": "Minimum Access - Salesforce", "Compat P35: Sales": "Compat P35%3A Sales"} {
		if profileFullName(name) != full || profileName(full) != name {
			t.Fatal(name, full)
		}
	}
}
func (f fixture) component(kind, path, body string) mdapi.DeployResult {
	p := mdapi.Package{Types: []mdapi.PackageType{{Name: kind, Members: []string{"*"}}}, Version: "65.0"}
	return f.deploy(archive(f.t, map[string]string{"package.xml": string(p.Marshal()), path: body}), mdapi.DeployOptions{RollbackOnError: true})
}
func TestDeployNewProfileAndPermissionSet(t *testing.T) {
	f := setup(t)
	r := f.component("Profile", "profiles/Compat P35%3A Sales.profile", "<Profile><userLicense>Salesforce</userLicense></Profile>")
	if !r.Success {
		t.Fatal(r.ErrorMessage, r.Details)
	}
	var enabled bool
	if err := f.Pool.QueryRow(f.ctx, "select permissions_api_enabled from sc_setup.permission_sets p join sc_setup.profiles f on f.tenant_id=p.tenant_id and f.permission_set_id=p.id where f.tenant_id=$1 and f.name='Compat P35: Sales'", f.tenant).Scan(&enabled); err != nil || enabled {
		t.Fatal(enabled, err)
	}
	r = f.component("PermissionSet", "permissionsets/Example.permissionset", "<PermissionSet/>")
	if r.Success {
		t.Fatal("missing label accepted")
	}
	r = f.component("PermissionSet", "permissionsets/Example.permissionset", "<PermissionSet><label>Example</label></PermissionSet>")
	if !r.Success || !r.Details.ComponentSuccesses[0].Created {
		t.Fatal(r.ErrorMessage, r.Details)
	}
}
func TestDeployProfileErrors(t *testing.T) {
	f := setup(t)
	r := f.component("Profile", "profiles/Admin.profile", "<Profile><fieldPermissions><field>Account.Missing__c</field></fieldPermissions></Profile>")
	if len(r.Details.ComponentFailures) != 1 || r.Details.ComponentFailures[0].Problem != "In field: field - no CustomField named Account.Missing__c found" {
		t.Fatal(r.Details)
	}
}
func TestDeleteSetupComponents(t *testing.T) {
	f := setup(t)
	for _, tc := range []struct{ kind, path, name, body string }{{"PermissionSet", "permissionsets/Example.permissionset", "Example", "<PermissionSet><label>Example</label></PermissionSet>"}, {"Profile", "profiles/Example.profile", "Example", "<Profile><userLicense>Salesforce</userLicense></Profile>"}, {"Layout", "layouts/Account-Example.layout", "Account-Example", "<Layout/>"}} {
		r := f.component(tc.kind, tc.path, tc.body)
		if !r.Success {
			t.Fatal(r.Details)
		}
		p := mdapi.Package{Types: []mdapi.PackageType{member(tc.kind, tc.name)}}
		r = f.files(map[string]string{"destructiveChanges.xml": string(p.Marshal())})
		if !r.Success || !r.Details.ComponentSuccesses[0].Deleted {
			t.Fatal(r.ErrorMessage, r.Details)
		}
	}
	p := mdapi.Package{Types: []mdapi.PackageType{member("Profile", "Admin")}}
	r := f.files(map[string]string{"destructiveChanges.xml": string(p.Marshal())})
	if r.Success {
		t.Fatal("seeded profile deletion accepted")
	}
}
