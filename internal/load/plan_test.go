package load

import (
	"errors"
	"math/rand"
	"reflect"
	"strings"
	"testing"

	"salescompel/internal/metadata"
)

func ref(name string, nillable bool, to ...string) metadata.Field {
	return metadata.Field{Name: name, Type: "reference", Nillable: nillable, ReferenceTo: to}
}

func obj(name string, fields ...metadata.Field) metadata.Object {
	return metadata.Object{Name: name, Fields: fields}
}

func snap(objs ...metadata.Object) metadata.Snapshot { return metadata.Snapshot{Objects: objs} }

func names(p Plan) []string {
	var out []string
	for _, s := range p.Records {
		out = append(out, s.Object)
	}
	return out
}

func idx(t *testing.T, p Plan, name string) int {
	t.Helper()
	for i, s := range p.Records {
		if s.Object == name {
			return i
		}
	}
	t.Fatalf("%s not in plan %v", name, names(p))
	return -1
}

func TestPlanParentsFirst(t *testing.T) {
	cat := snap(
		obj("Account"),
		obj("Contact", ref("AccountId", true, "Account"), ref("OwnerId", false, "User", "Group")),
		obj("Opportunity", ref("AccountId", true, "Account")),
		obj("Product2"),
		obj("PricebookEntry", ref("Product2Id", false, "Product2")),
		obj("OpportunityLineItem", ref("OpportunityId", false, "Opportunity"), ref("PricebookEntryId", true, "PricebookEntry")),
	)
	p, err := BuildPlan(cat, []string{"OpportunityLineItem", "Contact", "PricebookEntry", "Opportunity", "Account", "Product2", "User"})
	if err != nil {
		t.Fatal(err)
	}
	if idx(t, p, "Contact") < idx(t, p, "Account") ||
		idx(t, p, "OpportunityLineItem") < idx(t, p, "Opportunity") ||
		idx(t, p, "OpportunityLineItem") < idx(t, p, "PricebookEntry") {
		t.Fatalf("bad order %v", names(p))
	}
	for _, s := range p.Records {
		if s.Object == "User" || len(s.Deferred) > 0 {
			t.Fatalf("unexpected step %+v", s)
		}
	}
}

func TestPlanSelfReferenceDeferred(t *testing.T) {
	p, err := BuildPlan(snap(obj("Account", ref("ParentId", true, "Account"))), []string{"Account"})
	if err != nil {
		t.Fatal(err)
	}
	want := []Step{{Object: "Account", Deferred: []string{"ParentId"}}}
	if !reflect.DeepEqual(p.Records, want) {
		t.Fatalf("got %+v", p.Records)
	}
}

func TestPlanTwoObjectCycle(t *testing.T) {
	cat := snap(obj("A__c", ref("B__c", true, "B__c")), obj("B__c", ref("A__c", false, "A__c")))
	p, err := BuildPlan(cat, []string{"B__c", "A__c"})
	if err != nil {
		t.Fatal(err)
	}
	want := []Step{{Object: "A__c", Deferred: []string{"B__c"}}, {Object: "B__c"}}
	if !reflect.DeepEqual(p.Records, want) {
		t.Fatalf("got %+v", p.Records)
	}
}

func TestPlanUnbreakable(t *testing.T) {
	cat := snap(obj("A__c", ref("B__c", false, "B__c")), obj("B__c", ref("A__c", false, "A__c")))
	_, err := BuildPlan(cat, []string{"A__c", "B__c"})
	if !errors.Is(err, ErrCycleUnbreakable) || !strings.Contains(err.Error(), "A__c") || !strings.Contains(err.Error(), "B__c") {
		t.Fatalf("got %v", err)
	}
}

func TestPlanPolymorphicEdges(t *testing.T) {
	cat := snap(obj("Account"), obj("Lead"), obj("Zed__c", ref("WhatId", false, "Account", "Lead", "Missing__c")))
	p, err := BuildPlan(cat, []string{"Zed__c", "Lead", "Account"})
	if err != nil {
		t.Fatal(err)
	}
	if idx(t, p, "Zed__c") != 2 {
		t.Fatalf("got %v", names(p))
	}
}

func TestPlanOwnerAndUserNeverEdge(t *testing.T) {
	cat := snap(obj("Account", ref("OwnerId", false, "User"), ref("CreatedById", false, "User"), ref("LastModifiedById", false, "User")),
		obj("User", ref("ManagerId", true, "User")))
	p, err := BuildPlan(cat, []string{"Account", "User"})
	if err != nil || len(p.Records) != 1 || len(p.Records[0].Deferred) != 0 {
		t.Fatalf("got %+v %v", p, err)
	}
}

func TestPlanCampaignMemberStatusFirst(t *testing.T) {
	cat := snap(obj("Campaign"), obj("CampaignMember", ref("CampaignId", false, "Campaign")), obj("CampaignMemberStatus", ref("CampaignId", false, "Campaign")))
	p, err := BuildPlan(cat, []string{"CampaignMember", "CampaignMemberStatus", "Campaign"})
	if err != nil {
		t.Fatal(err)
	}
	if idx(t, p, "CampaignMemberStatus") > idx(t, p, "CampaignMember") {
		t.Fatalf("got %v", names(p))
	}
}

func TestPlanCategories(t *testing.T) {
	all := []string{"Organization", "RecordType", "Profile", "UserRole", "Group", "Pricebook2", "LeadStatus", "OpportunityStage",
		"Attachment", "ContentVersion", "ContentDocument", "ContentDocumentLink", "User", "Account"}
	var objs []metadata.Object
	for _, n := range all {
		objs = append(objs, obj(n))
	}
	p, err := BuildPlan(snap(objs...), all)
	if err != nil {
		t.Fatal(err)
	}
	if got := names(p); !reflect.DeepEqual(got, []string{"Account", "Pricebook2"}) {
		t.Fatalf("records %v", got)
	}
	if !reflect.DeepEqual(p.Files, []string{"Attachment", "ContentVersion", "ContentDocumentLink"}) {
		t.Fatalf("files %v", p.Files)
	}
	if !reflect.DeepEqual(p.NaturalKey, []string{"RecordType", "Profile", "UserRole", "Group", "Pricebook2", "LeadStatus", "OpportunityStage"}) {
		t.Fatalf("natural %v", p.NaturalKey)
	}
}

func TestPlanDeterministic(t *testing.T) {
	cat := snap(obj("Account", ref("ParentId", true, "Account")), obj("Contact", ref("AccountId", true, "Account")),
		obj("Lead"), obj("Campaign"), obj("Zeta__c"), obj("Alpha__c"), obj("Opportunity", ref("AccountId", true, "Account")))
	in := []string{"Account", "Contact", "Lead", "Campaign", "Zeta__c", "Alpha__c", "Opportunity"}
	base, err := BuildPlan(cat, in)
	if err != nil {
		t.Fatal(err)
	}
	if got := names(base); !reflect.DeepEqual(got, []string{"Account", "Contact", "Lead", "Campaign", "Opportunity", "Alpha__c", "Zeta__c"}) {
		t.Fatalf("got %v", got)
	}
	r := rand.New(rand.NewSource(1))
	for i := 0; i < 100; i++ {
		s := append([]string(nil), in...)
		r.Shuffle(len(s), func(a, b int) { s[a], s[b] = s[b], s[a] })
		p, err := BuildPlan(cat, s)
		if err != nil || !reflect.DeepEqual(p, base) {
			t.Fatalf("shuffle %v: %+v %v", s, p, err)
		}
	}
}

func TestPlanSkipsAbsentObjects(t *testing.T) {
	p, err := BuildPlan(snap(obj("Account")), []string{"Account", "Nope__c"})
	if err != nil || !reflect.DeepEqual(names(p), []string{"Account"}) {
		t.Fatalf("got %+v %v", p, err)
	}
}

func TestPlanNillableEdgeToEarlierTargetNotDeferred(t *testing.T) {
	cat := snap(
		obj("A__c", ref("B__c", true, "B__c")),
		obj("B__c", ref("C__c", false, "C__c"), ref("Back__c", true, "A__c")),
		obj("C__c", ref("A__c", false, "A__c")))
	p, err := BuildPlan(cat, []string{"A__c", "B__c", "C__c"})
	if err != nil {
		t.Fatal(err)
	}
	want := []Step{{Object: "A__c", Deferred: []string{"B__c"}}, {Object: "C__c"}, {Object: "B__c"}}
	if !reflect.DeepEqual(p.Records, want) {
		t.Fatalf("got %+v", p.Records)
	}
}

func TestPlanPolymorphicDeferredOnce(t *testing.T) {
	cat := snap(obj("A__c", ref("P__c", true, "B__c", "C__c")),
		obj("B__c", ref("A__c", false, "A__c")), obj("C__c", ref("A__c", false, "A__c")))
	p, err := BuildPlan(cat, []string{"A__c", "B__c", "C__c"})
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(p.Records[0], Step{Object: "A__c", Deferred: []string{"P__c"}}) {
		t.Fatalf("got %+v", p.Records)
	}
}

func TestPlanThreeObjectCycleDefersOne(t *testing.T) {
	cat := snap(obj("A__c", ref("X__c", true, "B__c")), obj("B__c", ref("X__c", true, "C__c")), obj("C__c", ref("X__c", true, "A__c")))
	in := []string{"A__c", "B__c", "C__c"}
	base, err := BuildPlan(cat, in)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, s := range base.Records {
		n += len(s.Deferred)
	}
	if n != 1 {
		t.Fatalf("got %+v", base.Records)
	}
	for _, perm := range [][]string{{"C__c", "B__c", "A__c"}, {"B__c", "A__c", "C__c"}} {
		p, _ := BuildPlan(cat, perm)
		if !reflect.DeepEqual(p, base) {
			t.Fatalf("not deterministic %+v", p)
		}
	}
}

// RecentlyViewed is the running user's list, not data: a plan never loads it
// (review of #82).
func TestPlanSkipsRecentlyViewed(t *testing.T) {
	p, err := BuildPlan(snap(obj("Account"), obj("RecentlyViewed")), []string{"Account", "RecentlyViewed"})
	if err != nil {
		t.Fatal(err)
	}
	if got := names(p); len(got) != 1 || got[0] != "Account" {
		t.Fatalf("plan %v", got)
	}
}
