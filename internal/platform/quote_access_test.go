package platform

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestQuoteFollowsOpportunity(t *testing.T) {
	f := newWriteFixture(t)
	peer := f.newUser("quote-peer", "Standard User")
	s := newLineShop(t, f)
	quote := mustCreate(t, f, f.user, "Quote", map[string]any{"Name": "offermarker", "OpportunityId": s.opportunity, "Pricebook2Id": s.standard})
	line := mustCreate(t, f, f.user, "QuoteLineItem", map[string]any{"QuoteId": quote, "PricebookEntryId": s.entry, "UnitPrice": json.Number("5"), "Quantity": json.Number("1")})
	setOWD(t, f, "Opportunity", "None")
	for _, access := range []string{"None", "Read"} {
		want := 0
		if access == "Read" {
			manualShare(t, f, "Opportunity", s.opportunity, peer.user, "Read")
			want = 1
		}
		for _, q := range []string{"SELECT Id FROM Quote", "SELECT COUNT() FROM Quote", "SELECT Id FROM QuoteLineItem", "SELECT Id,(SELECT Id FROM Quotes) FROM Opportunity"} {
			if got := queryAs(t, f, peer.user, q).TotalSize; got != want {
				t.Errorf("%s: %s returned %d", access, q, got)
			}
		}
		for _, term := range []string{"offermarker", "00000001"} {
			if got := len(searchAs(t, f, peer.user, term, "", "SELECT Id FROM Quote")); got != want {
				t.Errorf("%s: search %q returned %d", access, term, got)
			}
		}
		if want == 1 {
			_, err := createAs(t, f, peer.user, "Quote", map[string]any{"Name": "Refused", "OpportunityId": s.opportunity})
			wantCode(t, "create quote", err, "INSUFFICIENT_ACCESS_OR_READONLY")
			_, err = createAs(t, f, peer.user, "QuoteLineItem", map[string]any{"QuoteId": quote, "PricebookEntryId": s.entry, "Quantity": json.Number("1"), "UnitPrice": json.Number("5")})
			wantCode(t, "create line", err, "INSUFFICIENT_ACCESS_OR_READONLY")
		}
		for obj, id := range map[string]string{"Quote": quote, "QuoteLineItem": line} {
			code, body := peer.do("GET", "sobjects/"+obj+"/"+id, "", false)
			raw, _ := json.Marshal(body)
			if want == 0 && (code != 404 || !strings.Contains(string(raw), "NOT_FOUND")) || want == 1 && code != 200 {
				t.Errorf("%s %s: %d %s", access, obj, code, raw)
			}
			if want == 1 {
				wantCode(t, obj, deleteAs(t, f, peer.user, obj, id), "INSUFFICIENT_ACCESS_OR_READONLY")
				wantCode(t, obj, updateAs(t, f, peer.user, obj, id, map[string]any{"Description": "Changed"}), "INSUFFICIENT_ACCESS_OR_READONLY")
			}
		}
	}
}
