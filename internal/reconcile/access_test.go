package reconcile

import (
	"os"
	"path/filepath"
	"testing"
)

// What the load reports as left out, or moves as metadata, is explained.
func TestReconcileAccessAndAbsentObjects(t *testing.T) {
	tt := newTestTenant(t)
	dir := t.TempDir()
	set, group, user := sourceKey("0PS000000000001"), sourceKey("00G000000000001"), sourceKey("005000000000001")
	for name, body := range map[string]string{
		"User":                    "Id,Username,LastName,Email\n" + user + "," + tt.tenant + ".rc@example.invalid,Source," + tt.tenant + ".rc@example.invalid\n",
		"PermissionSet":           "Id,Name,Label,IsOwnedByProfile,NamespacePrefix,Type\n" + set + ",sfdc_slack,Slack,false,sfdcInternalInt,Session\n",
		"PermissionSetAssignment": "Id,AssigneeId,PermissionSetId\n" + sourceKey("0Pa000000000001") + "," + user + "," + set + "\n",
		"ObjectPermissions":       "Id,ParentId,SobjectType,PermissionsRead\n" + sourceKey("110000000000001") + "," + set + ",Account,true\n",
		"FieldPermissions":        "Id,ParentId,SobjectType,Field,PermissionsRead\n" + sourceKey("01k000000000001") + "," + set + ",Account,Account.Industry,true\n",
		"Group":                   "Id,Name,DeveloperName,Type\n" + group + ",Site,Site,ManagedContentSpaceRole\n",
		"WebLink":                 "Id,Name\n" + sourceKey("00b000000000001") + ",One\n" + sourceKey("00b000000000002") + ",Two\n",
	} {
		if err := os.WriteFile(filepath.Join(dir, name+".csv"), []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	tt.loadFixture(dir)
	r := tt.check(Options{Tenant: tt.tenant, Inputs: []string{dir}, Out: t.TempDir()}, 0)
	for object, code := range map[string]string{"PermissionSet": "permission-set-managed", "PermissionSetAssignment": "permission-set-managed", "Group": "group-type-unsupported"} {
		if r.result(object).Codes[code] != 1 {
			t.Errorf("%s: %+v", object, r.result(object))
		}
	}
	if o := r.result("WebLink"); o.Codes[CodeObjectAbsent] != 2 || o.ExplainedCodes[CodeObjectAbsent] != 2 {
		t.Errorf("WebLink: %+v", o)
	}
	for _, object := range []string{"ObjectPermissions", "FieldPermissions"} {
		if o := r.result(object); o.NotCompared != 1 || len(o.Codes) != 0 {
			t.Errorf("%s: %+v", object, o)
		}
	}
}
