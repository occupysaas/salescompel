package metadeploy

import (
	"os"
	"strings"
	"testing"
)

// A deleted custom object leaves no entries behind in a retrieved profile, so
// the retrieved file deploys back (Plan 47: an extracted bundle failed the dry
// run on an Admin profile that still named a deleted object).
func TestRetrieveProfileDropsDeletedCustomReferences(t *testing.T) {
	f := setup(t)
	b, err := os.ReadFile("testdata/Compat_P35_Obj__c.object")
	if err != nil {
		t.Fatal(err)
	}
	if r := f.files(map[string]string{"objects/Compat_P35_Obj__c.object": string(b)}); !r.Success {
		t.Fatal(r.ErrorMessage, r.Details)
	}
	profile := "<Profile>" +
		"<objectPermissions><object>Compat_P35_Obj__c</object><allowRead>true</allowRead></objectPermissions>" +
		"<fieldPermissions><field>Compat_P35_Obj__c.Notes__c</field><readable>true</readable><editable>true</editable></fieldPermissions>" +
		"<recordTypeVisibilities><recordType>Compat_P35_Obj__c.Normal</recordType><visible>true</visible><default>true</default></recordTypeVisibilities>" +
		"<fieldPermissions><field>Account.Phone</field><readable>true</readable><editable>false</editable></fieldPermissions>" +
		"<customSetting><name>Kept</name></customSetting>" +
		"</Profile>"
	if r := f.component("Profile", "profiles/Admin.profile", profile); !r.Success {
		t.Fatal(r.ErrorMessage, r.Details)
	}
	if r := f.destroy("CustomObject", "Compat_P35_Obj__c"); !r.Success {
		t.Fatal(r.ErrorMessage, r.Details)
	}
	a, _ := f.retrieve(member("Profile", "Admin"), member("CustomObject", "Account"))
	got := string(a.Files["profiles/Admin.profile"])
	if strings.Contains(got, "Compat_P35") {
		t.Fatal("stale custom references kept")
	}
	if !strings.Contains(got, ">Account.Phone<") || !strings.Contains(got, "<customSetting>") {
		t.Fatal("standard or unmodelled entries lost")
	}
	if r := f.component("Profile", "profiles/Admin.profile", got); !r.Success {
		t.Fatal("retrieved profile does not deploy back:", r.ErrorMessage, r.Details)
	}
}
