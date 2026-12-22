package metadata

import (
	"testing"
	"time"
	_ "time/tzdata"
)

func TestSetupObjectsMatchSpec(t *testing.T) {
	want := map[string]struct {
		prefix                    string
		create, update, deletable bool
	}{
		"Organization": {"00D", false, false, false}, "User": {"005", true, true, false},
		"Profile": {"00e", false, false, false}, "PermissionSet": {"0PS", true, true, true},
		"ObjectPermissions": {"110", true, true, true}, "FieldPermissions": {"01k", true, true, true},
		"PermissionSetAssignment": {"0Pa", true, false, true},
		// Plan 34 sharing objects.
		"UserRole": {"00E", true, true, true}, "Group": {"00G", true, true, true},
		"GroupMember": {"011", true, false, true}, "AccountShare": {"00r", true, true, true},
		"ContactShare": {"03s", true, true, true},
		// Plan 81: periods and forecast items are calculated; the one
		// forecast type can be renamed and switched off.
		"Period": {"026", false, false, false}, "ForecastingItem": {"0Dc", false, false, false},
		"ForecastingType":       {"0Db", false, true, false},
		"ForecastingQuota":      {"0J9", true, true, true},
		"ForecastingAdjustment": {"0Ja", true, true, true},
		"OpportunityShare":      {"00t", true, true, true},
		"OpportunityStage":      {"01J", false, false, false},
		"LeadStatus":            {"01g", false, false, false},
		// Plan 75: approval processes.
		"ProcessDefinition": {"04a", false, false, false}, "ProcessInstance": {"04g", false, false, false},
		"ProcessInstanceStep": {"04h", false, false, false}, "ProcessInstanceWorkitem": {"04i", false, true, false},
		"ProcessInstanceHistory": {"", false, false, false},
		// Plan 76: assignment rules are read-only through the API.
		"AssignmentRule": {"01Q", false, false, false},
		// Plan 35: record types are read-only through the API.
		"RecordType": {"012", false, false, false},
		// Plan 82: territory objects. An account assignment is created and
		// deleted, never updated.
		"Territory2Model": {"0MA", true, true, true}, "Territory2Type": {"0M5", true, true, true}, "Territory2": {"0MI", true, true, true},
		"UserTerritory2Association": {"0R0", true, true, true}, "ObjectTerritory2Association": {"0R1", true, false, true},
		"ObjectTerritory2AssignmentRule": {"0OH", true, true, true}, "ObjectTerritory2AssignmentRuleItem": {"0OL", true, true, true},
		"RuleTerritory2Association": {"0OK", true, true, true},
		// Plan 79: templates arrive through the Metadata API only.
		"EmailTemplate": {"00X", false, false, false},
	}
	objects := SetupObjects()
	if len(objects) != len(want) {
		t.Fatalf("%d setup objects", len(objects))
	}
	snap := Snapshot{Objects: StandardObjects()}
	for _, o := range objects {
		w, ok := want[o.Name]
		if !ok || o.Prefix != w.prefix || o.Createable != w.create || o.Updateable != w.update || o.Deletable != w.deletable || o.Schema != SetupSchema || !o.Standard || !IsSetupObject(o.Name) {
			t.Fatalf("%s: %+v", o.Name, o)
		}
		for _, f := range o.Fields {
			if _, e := EncodeDefinition(f); e != nil {
				t.Fatalf("%s.%s: %v", o.Name, f.Name, e)
			}
		}
	}
	children := map[string][]string{"User": {"PermissionSetAssignments", "UserTerritory2Associations"}, "PermissionSet": {"Assignments", "ObjectPerms", "FieldPerms"},
		"Account": {"ObjectTerritory2Associations"}, "Territory2": {"ChildTerritories", "RuleTerritory2Associations"}, "Territory2Model": {"Territory2s"}}
	for parent, names := range children {
		for _, n := range names {
			if _, _, e := snap.ChildRelationship(parent, n); e != nil {
				t.Fatalf("%s.%s: %v", parent, n, e)
			}
		}
	}
	if IsSetupObject("Account") {
		t.Fatal("Account is not a setup object")
	}
}

func TestTimeZoneSidKeysLoad(t *testing.T) {
	if len(TimeZoneSidKeys) != 94 {
		t.Fatalf("%d time zones", len(TimeZoneSidKeys))
	}
	for _, z := range TimeZoneSidKeys {
		if _, e := time.LoadLocation(z); e != nil {
			t.Fatalf("%s: %v", z, e)
		}
	}
}
