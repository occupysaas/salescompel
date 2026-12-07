package mdapi

import (
	"os"
	"testing"
)

func TestSplitObject(t *testing.T) {
	b, e := os.ReadFile("testdata/objects/Compat_P35_Obj__c.object")
	if e != nil {
		t.Fatal(e)
	}
	file := "objects/Account.object"
	cs, ms := Split(&Archive{Files: map[string][]byte{file: b}})
	if len(cs) != 3 || len(ms) != 0 {
		t.Fatal(cs, ms)
	}
	for i, name := range []string{"Account", "Account.Compat_P35_Txt__c", "Account.Compat_P35_RT"} {
		if cs[i].FullName != name || cs[i].FileName != file {
			t.Fatal(cs[i])
		}
	}
}

func TestSplitDirectoryTable(t *testing.T) {
	want := map[string]string{
		"layouts/Compat_P35_Obj__c-Compat_P35_Layout.layout":           "Layout",
		"profiles/Compat_P35_Profile.profile":                          "Profile",
		"permissionsets/Compat_P35_PS.permissionset":                   "PermissionSet",
		"objectTranslations/Compat_P35_Obj__c-en_US.objectTranslation": "CustomObjectTranslation",
		"translations/Compat_P35_Language.translation":                 "Translations",
		"extra/Compat_P35_Extra.extra":                                 "Compat_P35_ExtraType",
	}
	a := &Archive{Manifest: Package{Types: []PackageType{{Name: "Compat_P35_ExtraType", Members: []string{"Compat_P35_Extra"}}}}, Files: map[string][]byte{}}
	for file, kind := range want {
		a.Files[file] = []byte("<" + kind + "/>")
		if kind != "Translations" && kind != "Compat_P35_ExtraType" {
			b, err := os.ReadFile("testdata/" + file)
			if err != nil {
				t.Fatal(err)
			}
			a.Files[file] = b
		}
	}
	cs, ms := Split(a)
	if len(cs) != len(want) || len(ms) != 0 {
		t.Fatal(cs, ms)
	}
	for _, c := range cs {
		if c.Type != want[c.FileName] || c.Parent != "" {
			t.Fatal(c)
		}
	}
}
