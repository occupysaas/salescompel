package platform

import (
	"context"
	"testing"
)

func TestLiteralBodyWithLink(t *testing.T) {
	s, p, run := seamStore(t)
	ctx := context.Background()
	child := map[string]any{"LastName": "Child", "AccountId": "overridden", "Description": "@{x.id}"}
	req := compReq(compSub("POST", "Account", "", "r1", map[string]any{"Name": "Parent"}),
		compSub("POST", "Contact", "", "r2", child))
	plans, err := planSubrequests(req.CompositeRequest, planLimits{subrequests: 2})
	if err != nil {
		t.Fatal(err)
	}
	plans[1].links = map[string]*reference{"AccountId": {id: "r1", steps: []refStep{{name: "id"}}}}
	out, halted, err := run(ctx, req, plans)
	if err != nil || halted {
		t.Fatalf("create: halted=%v err=%v response=%+v", halted, err, out)
	}
	parentID := out.CompositeResponse[0].Body.(map[string]any)["id"].(string)
	childID := out.CompositeResponse[1].Body.(map[string]any)["id"].(string)
	row, err := s.Read(ctx, p, "Contact", childID)
	if err != nil || row["AccountId"] != parentID || row["Description"] != "@{x.id}" {
		t.Fatalf("stored Contact: %+v, err=%v", row, err)
	}
	if child["AccountId"] != "overridden" {
		t.Fatalf("input AccountId changed to %v", child["AccountId"])
	}
}

func TestLinkToMissingReferenceHalts(t *testing.T) {
	plan := subPlan{literal: true, links: map[string]*reference{"AccountId": {id: "r9", steps: []refStep{{name: "id"}}}}}
	sub := compSub("POST", "Contact", "", "r2", map[string]any{"LastName": "Child"})
	// The missing link halts execution before the store is used.
	status, _, api, err := runSubrequest(context.Background(), nil, Principal{}, sub, plan, nil, true)
	if err != nil || api == nil || api.Code != refHalted().Code || status != 400 {
		t.Fatalf("missing r9: status=%d api=%v err=%v", status, api, err)
	}
}

func TestCompositeUnchangedWithoutLinks(t *testing.T) {
	f := newReadFixture(t)
	req := compReq(compSub("POST", "Account", "", "ref", map[string]any{"Name": "Parent"}),
		compSub("POST", "Contact", "", "child", map[string]any{"LastName": "Child", "AccountId": "@{ref.id}"}),
		compSub("GET", "Contact", "@{child.id}", "read", nil))
	status, body := f.do("POST", "composite", stringJSON(req), false)
	if status != 200 {
		t.Fatalf("POST /composite: %d %v", status, body)
	}
	items := body.(map[string]any)["compositeResponse"].([]any)
	parent := items[0].(map[string]any)["body"].(map[string]any)
	child := items[2].(map[string]any)["body"].(map[string]any)
	if parent["id"] == nil || child["AccountId"] != parent["id"] {
		t.Fatalf("substituted AccountId: %v, want %v", child["AccountId"], parent["id"])
	}
}
