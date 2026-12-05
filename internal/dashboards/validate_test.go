package dashboards

import (
	"fmt"
	"salescompel/internal/policy"
	"salescompel/internal/reports"
	"strings"
	"testing"
)

// spec: dsh-01, dsh-02
func TestDashboardValidate(t *testing.T) {
	source := reports.Report{Folder: "Public", Definition: reports.Definition{Format: "Summary", Measures: []reports.Measure{{Function: "SUM", Path: "Amount"}}}}
	for _, tc := range []struct {
		name, kind, format, folder, sourceFolder, sort string
		n, measure                                     int
		bad                                            bool
	}{
		{"metric", "Metric", "Tabular", "Private", "Public", "", 1, -1, false},
		{"twelve", "Table", "Summary", "Public", "Public", "ASC", 12, 0, false},
		{"zero", "Metric", "Summary", "Private", "Public", "", 0, 0, true},
		{"thirteen", "Metric", "Summary", "Private", "Public", "", 13, 0, true},
		{"table tabular", "Table", "Tabular", "Private", "Public", "", 1, 0, true},
		{"bar tabular", "BarChart", "Tabular", "Private", "Public", "", 1, 0, true},
		{"measure high", "Metric", "Summary", "Private", "Public", "", 1, 1, true},
		{"measure low", "Metric", "Summary", "Private", "Public", "", 1, -2, true},
		{"private source", "Metric", "Summary", "Public", "Private", "", 1, 0, true},
		{"bad type", "Pie", "Summary", "Private", "Public", "", 1, 0, true},
		{"bad sort", "Table", "Summary", "Private", "Public", "sideways", 1, 0, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := Dashboard{DeveloperName: "Pipeline", Label: strings.Repeat("א", 80), Folder: tc.folder}
			for i := 0; i < tc.n; i++ {
				d.Components = append(d.Components, Component{Type: tc.kind, ReportID: "report", Measure: tc.measure, SortDir: tc.sort})
			}
			source.Folder = tc.sourceFolder
			source.Definition.Format = reports.Format(tc.format)
			e := Validate(d, map[string]reports.Report{"report": source})
			if (e != nil) != tc.bad {
				t.Fatalf("error %v", e)
			}
		})
	}
	for _, label := range []string{"", strings.Repeat("א", 81), "x\x00"} {
		d := Dashboard{DeveloperName: "Pipeline", Label: label, Folder: "Private", Components: []Component{{Type: "Metric", ReportID: "report", Measure: -1}}}
		if Validate(d, map[string]reports.Report{"report": source}) == nil {
			t.Fatalf("accepted label %q", label)
		}
	}
}

// spec: fld-02
func TestDashboardFolderMatrix(t *testing.T) {
	for mask := 0; mask < 32; mask++ {
		s := policy.SystemPerms{RunReports: mask&1 != 0, CreateCustomizeReports: mask&2 != 0, CreateCustomizeDashboards: mask&4 != 0, ManageReportsInPubFolders: mask&8 != 0, ManageDashbdsInPubFolders: mask&16 != 0, ModifyAllData: true}
		p := policy.Principal{User: "me", Perms: policy.Union(policy.PermissionSet{System: s})}
		for _, owner := range []string{"me", "other"} {
			for _, folder := range []string{"Private", "Public"} {
				t.Run(fmt.Sprintf("%d/%s/%s", mask, owner, folder), func(t *testing.T) {
					d := Dashboard{OwnerID: owner, Folder: folder}
					view := s.RunReports && (owner == "me" || folder == "Public")
					edit := s.CreateCustomizeDashboards && ((folder == "Private" && owner == "me") || (folder == "Public" && s.ManageDashbdsInPubFolders))
					if canView(p, d) != view || canEdit(p, d) != edit {
						t.Fatal("folder permissions")
					}
					for _, target := range []string{"Private", "Public"} {
						if canMove(p, d, target) != (edit && (target == folder || s.ManageDashbdsInPubFolders)) {
							t.Fatal("move")
						}
					}
					if canCreate(p, folder) != (s.CreateCustomizeDashboards && (folder == "Private" || s.ManageDashbdsInPubFolders)) {
						t.Fatal("create")
					}
				})
			}
		}
	}
}
