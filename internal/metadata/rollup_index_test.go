package metadata_test

import (
	"reflect"
	"testing"

	"salescompel/internal/fieldtype"
	. "salescompel/internal/metadata"
)

// indexedLinkSnapshot is a snapshot with one count roll-up on Project__c
// over Cost__c, indexed as LoadSnapshot indexes it.
func indexedLinkSnapshot(t *testing.T) Snapshot {
	t.Helper()
	md := fieldtype.MasterDetail
	cost := rollupObject("Cost__c", false, rollupRef("Project__c", md, "Project__c", "Cascade"))
	project := rollupObject("Project__c", false)
	s := Snapshot{Tenant: "t", Objects: []Object{project, cost}}
	f, _, err := BuildField(FieldInput{Name: "Costs__c", Label: "Costs", Type: "RollupSummary", Summary: &Summary{Detail: "Cost__c", ForeignKey: "Project__c", Operation: "count"}}, project, s, false)
	if err != nil {
		t.Fatal(err)
	}
	project.Fields = append(project.Fields, f)
	s.Objects = []Object{project, cost}
	IndexRollups(&s)
	if !RollupsIndexed(s) {
		t.Fatal("not indexed")
	}
	return s
}

func TestRollupIndexCopies(t *testing.T) {
	s := indexedLinkSnapshot(t)
	first := s.RollupsOver("Cost__c")
	if len(first) != 1 || first[0].Field.Name != "Costs__c" {
		t.Fatalf("roll-ups over Cost__c %#v", first)
	}
	first[0].Field.Name = "Changed__c"
	_ = append(first[:0], Rollup{Master: "Other__c"})
	if again := s.RollupsOver("Cost__c"); len(again) != 1 || again[0].Master != "Project__c" || again[0].Field.Name != "Costs__c" {
		t.Fatalf("a caller's change reached the index: %#v", again)
	}
	if none := s.RollupsOver("Project__c"); none != nil {
		t.Fatalf("roll-ups over Project__c %#v", none)
	}
}

func TestRollupIndexFoldsLikeObject(t *testing.T) {
	s := indexedLinkSnapshot(t)
	// U+017F (long s) folds to s: Object finds Cost__c under this spelling,
	// so the index must too, as the scan does.
	const spelling = "Coſt__c"
	if _, err := s.Object(spelling); err != nil {
		t.Fatalf("Object(%q): %v", spelling, err)
	}
	indexed := s.RollupsOver(spelling)
	scanned := Snapshot{Tenant: s.Tenant, Objects: s.Objects}.RollupsOver(spelling)
	if len(indexed) != 1 || !reflect.DeepEqual(indexed, scanned) {
		t.Fatalf("indexed %#v, scanned %#v", indexed, scanned)
	}
}

// TestRollupFieldInputMembers makes a new FieldInput member a decision:
// buildRollup must refuse it by name or accept it on purpose.
func TestRollupFieldInputMembers(t *testing.T) {
	const known = 23 // Object, Name, Label, Type, Summary and the 18 refused members
	if n := reflect.TypeOf(FieldInput{}).NumField(); n != known {
		t.Fatalf("FieldInput has %d members, not %d: classify the new member in buildRollup's refused list, then update this count", n, known)
	}
}
