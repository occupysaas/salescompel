package reports

import (
	"fmt"
	"salescompel/internal/policy"
	"strings"
	"testing"
)

// spec: fld-02
func TestReportFolderMatrix(t *testing.T) {
	for mask := 0; mask < 32; mask++ {
		perms := policy.SystemPerms{RunReports: mask&1 != 0, CreateCustomizeReports: mask&2 != 0, CreateCustomizeDashboards: mask&4 != 0, ManageReportsInPubFolders: mask&8 != 0, ManageDashbdsInPubFolders: mask&16 != 0, ModifyAllData: true}
		p := policy.Principal{User: "me", Perms: policy.Union(policy.PermissionSet{System: perms})}
		for _, owner := range []string{"me", "other"} {
			for _, folder := range []string{"Private", "Public"} {
				r := Report{OwnerID: owner, Folder: folder}
				t.Run(fmt.Sprintf("%d/%s/%s", mask, owner, folder), func(t *testing.T) {
					view := perms.RunReports && (owner == "me" || folder == "Public")
					edit := perms.CreateCustomizeReports && ((folder == "Private" && owner == "me") || (folder == "Public" && perms.ManageReportsInPubFolders))
					if canView(p, r) != view || canEdit(p, r) != edit {
						t.Fatal("folder permission mismatch")
					}
					for _, target := range []string{"Private", "Public"} {
						want := edit && (folder == target || perms.ManageReportsInPubFolders)
						if canMove(p, r, target) != want {
							t.Fatal("move permission mismatch")
						}
					}
					want := perms.CreateCustomizeReports && (folder == "Private" || perms.ManageReportsInPubFolders)
					if canCreate(p, folder) != want {
						t.Fatal("create permission mismatch")
					}
				})
			}
		}
	}
}

// spec: rpt-01
func TestReportDefinitionDecode(t *testing.T) {
	for _, tc := range []struct {
		raw  string
		want bool
	}{{`{"format":"Summary"}`, true}, {`{"format":"Summary","showDetails":false}`, false}, {`{"format":"Tabular"}`, false}} {
		d, e := DecodeDefinition([]byte(tc.raw))
		if e != nil || d.ShowDetails != tc.want {
			t.Fatalf("%+v %v", d, e)
		}
	}
}

// spec: rpt-01
func TestReportUnicodeLabelLimit(t *testing.T) {
	for _, n := range []int{80, 81} {
		r := Report{DeveloperName: "Hebrew", Label: strings.Repeat("א", n), Description: strings.Repeat("תיאור", 80), Folder: "Private", Definition: definition()}
		_, e := validateStored(catalog(), r)
		if (e == nil) != (n == 80) {
			t.Fatalf("%d-character label: %v", n, e)
		}
	}
}
