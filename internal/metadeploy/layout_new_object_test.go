package metadeploy

import (
	"reflect"
	"salescompel/internal/layout"
	"salescompel/internal/mdapi"
	"strings"
	"testing"
)

// A layout deployed together with its new custom object keeps the object's
// standard fields (Name here); the retrieve gives the Name item back.
func TestLayoutOnNewObjectKeepsStandardFields(t *testing.T) {
	f := setup(t)
	const obj = "Fresh_Obj__c"
	r := f.files(map[string]string{
		"objects/" + obj + ".object":      "<CustomObject><label>Fresh</label><pluralLabel>Freshes</pluralLabel><nameField><label>Fresh Name</label><type>Text</type></nameField><sharingModel>ReadWrite</sharingModel>" + fieldXML("Txt__c", "Text", "<length>80</length>") + "</CustomObject>",
		"package.xml":                     string((&mdapi.Package{Version: "65.0", Types: []mdapi.PackageType{member("CustomObject", obj), member("Layout", obj+"-Main")}}).Marshal()),
		"layouts/" + obj + "-Main.layout": "<Layout><layoutSections><label>Main</label><layoutColumns><layoutItems><behavior>Required</behavior><field>Name</field></layoutItems><layoutItems><behavior>Edit</behavior><field>Txt__c</field></layoutItems><layoutItems><behavior>Edit</behavior><field>OwnerId</field></layoutItems></layoutColumns></layoutSections></Layout>",
	})
	if !r.Success {
		t.Fatal(r.ErrorMessage, r.Details)
	}
	for _, m := range r.Details.ComponentSuccesses {
		if m.ComponentType == "Layout" && m.Problem != "" {
			t.Fatal("standard fields of the new object were treated as unknown:", m.Problem)
		}
	}
	var b layout.Body
	if err := f.Pool.QueryRow(f.ctx, "select body from sc_setup.layouts where tenant_id=$1 and name='Main'", f.tenant).Scan(&b); err != nil {
		t.Fatal(err)
	}
	if len(b.Detail) != 1 || !reflect.DeepEqual(b.Detail[0].Rows, [][]string{{"Name"}, {"Txt__c"}, {"OwnerId"}}) {
		t.Fatal(b)
	}
	a, _ := f.retrieve(member("Layout", obj+"-Main"))
	v := string(a.Files["layouts/"+obj+"-Main.layout"])
	if !strings.Contains(v, ">Name<") || !strings.Contains(v, ">Required<") || !strings.Contains(v, ">OwnerId<") {
		t.Fatal(v)
	}
}
