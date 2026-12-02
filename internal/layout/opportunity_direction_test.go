package layout_test

import (
	"encoding/json"
	"salescompel/internal/layout"
	"salescompel/internal/metadata"
	"salescompel/internal/records"
	"testing"
)

func TestOpportunityHistoryLayoutBodyDirection(t *testing.T) {
	raw, err := json.Marshal(layout.DefaultBody("Opportunity"))
	if err != nil {
		t.Fatal(err)
	}
	var body struct {
		Related []map[string]any `json:"relatedLists"`
	}
	if err = json.Unmarshal(raw, &body); err != nil {
		t.Fatal(err)
	}
	if body.Related[1]["sortDescending"] != true {
		t.Fatalf("history must be newest first: %s", raw)
	}
	if _, exists := body.Related[0]["sortDescending"]; exists {
		t.Fatal("ascending defaults must retain the old JSON shape")
	}
}

func TestOpportunityLayoutSortDirectionDescribe(t *testing.T) {
	s := metadata.Snapshot{Objects: metadata.StandardObjects()}
	describe := func(name string) (records.Object, bool) { o, e := s.Object(name); return o, e == nil }
	for _, direction := range []string{"", `,"sortDescending":true`} {
		var b layout.Body
		err := json.Unmarshal([]byte(`{"version":1,"relatedLists":[{"relationship":"OpportunityHistories","columns":["StageName","CreatedDate"],"sort":"CreatedDate","limit":5`+direction+`}]}`), &b)
		if err != nil {
			t.Fatal(err)
		}
		result := layout.ForCaller(layout.Layout{Object: "Opportunity", Body: b}, s, describe).Layouts[0].RelatedLists[0]
		if len(result.Sort) != 1 || result.Sort[0].Column != "CreatedDate" || result.Sort[0].Ascending != (direction == "") {
			t.Fatalf("direction %q: %+v", direction, result.Sort)
		}
		if result.Label != "Opportunity Histories" {
			t.Fatal(result.Label)
		}
	}
}
