package platform

import "testing"

func TestOpportunityLayoutHistoryDirection(t *testing.T) {
	f := newWriteFixture(t)
	code, body := f.do("GET", "sobjects/Opportunity/describe/layouts", "", false)
	if code != 200 {
		t.Fatal(code, body)
	}
	lists := body.(map[string]any)["layouts"].([]any)[0].(map[string]any)["relatedLists"].([]any)
	for _, entry := range lists {
		related := entry.(map[string]any)
		if related["name"] != "OpportunityHistories" {
			continue
		}
		sort := related["sort"].([]any)[0].(map[string]any)
		if sort["column"] != "CreatedDate" || sort["ascending"] != false || related["label"] != "Opportunity Histories" {
			t.Fatal(related)
		}
		return
	}
	t.Fatal("history related list missing")
}
