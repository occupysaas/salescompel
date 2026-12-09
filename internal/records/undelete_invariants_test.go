package records

import (
	"strings"
	"testing"
)

// A Primary Campaign Source deleted while its Opportunity is in the bin is
// cleared on undelete, not a refusal (SetNull lookups).
func TestUndeleteClearsDeletedSetNullTarget(t *testing.T) {
	b := newBinDB(t)
	campaign := b.create("Campaign", map[string]any{"Name": "Source"})
	opportunity := b.create("Opportunity", map[string]any{"Name": "Deal", "StageName": "Qualify", "CloseDate": "2030-12-31", "CampaignId": campaign})
	b.mustRemove("Opportunity", opportunity)
	b.mustRemove("Campaign", campaign)
	succeeded(b, b.undelete(opportunity)[0], opportunity)
	if got := b.text("SELECT coalesce(campaign_id,'null') FROM public.opportunities WHERE tenant_id=$1 AND id=$2", opportunity); got != "null" {
		t.Fatal("CampaignId", got)
	}
}

// campaignChain walks up from id: its ancestors, and false on a cycle.
func campaignChain(b *binDB, id string) ([]string, bool) {
	b.t.Helper()
	var chain []string
	seen := map[string]bool{id: true}
	for {
		parent := b.text("SELECT coalesce(parent_id,'') FROM public.campaigns WHERE tenant_id=$1 AND id=$2", id)
		if parent == "" {
			return chain, true
		}
		if seen[parent] {
			return chain, false
		}
		seen[parent] = true
		chain, id = append(chain, parent), parent
	}
}

func validHierarchy(b *binDB, ids ...string) {
	b.t.Helper()
	for _, id := range ids {
		chain, ok := campaignChain(b, id)
		if !ok || len(chain) > 4 {
			b.t.Fatalf("campaign %s: ancestors %v, acyclic %v", id, chain, ok)
		}
	}
}

// P (under G) is deleted, which detaches its child C; G is moved under C
// while P is in the bin. Restoring P and C's link would close a cycle.
func TestUndeleteCampaignCycle(t *testing.T) {
	b := newBinDB(t)
	g := b.create("Campaign", map[string]any{"Name": "G"})
	parent := b.create("Campaign", map[string]any{"Name": "P", "ParentId": g})
	child := b.create("Campaign", map[string]any{"Name": "C", "ParentId": parent})
	b.mustRemove("Campaign", parent)
	b.update("Campaign", g, map[string]any{"ParentId": child})
	succeeded(b, b.undelete(parent)[0], parent)
	validHierarchy(b, g, parent, child)
	// The root keeps its own parent; the link that closes the cycle is skipped.
	if got := b.text("SELECT concat_ws('|',coalesce((SELECT parent_id FROM public.campaigns WHERE tenant_id=$1 AND id=$2),'null'),coalesce((SELECT parent_id FROM public.campaigns WHERE tenant_id=$1 AND id=$3),'null'))", parent, child); got != g+"|null" {
		t.Fatal("parents of P and C", got)
	}
}

// Restoring P under X and its child chain under P would make six levels.
func TestUndeleteCampaignDepth(t *testing.T) {
	b := newBinDB(t)
	x := b.create("Campaign", map[string]any{"Name": "X"})
	parent := b.create("Campaign", map[string]any{"Name": "P", "ParentId": x})
	chain := []string{b.create("Campaign", map[string]any{"Name": "C1", "ParentId": parent})}
	for _, name := range []string{"C2", "C3"} {
		chain = append(chain, b.create("Campaign", map[string]any{"Name": name, "ParentId": chain[len(chain)-1]}))
	}
	b.mustRemove("Campaign", parent)
	chain = append(chain, b.create("Campaign", map[string]any{"Name": "C4", "ParentId": chain[len(chain)-1]}))
	succeeded(b, b.undelete(parent)[0], parent)
	validHierarchy(b, append([]string{x, parent}, chain...)...)
}

// A Contact's primary role is deleted with it; another role becomes primary
// meanwhile. The restored role comes back not primary.
func TestUndeleteKeepsOnePrimaryRole(t *testing.T) {
	b := newBinDB(t)
	opportunity := b.create("Opportunity", map[string]any{"Name": "Deal", "StageName": "Qualify", "CloseDate": "2030-12-31"})
	first := b.create("Contact", map[string]any{"LastName": "First"})
	second := b.create("Contact", map[string]any{"LastName": "Second"})
	role := b.create("OpportunityContactRole", map[string]any{"OpportunityId": opportunity, "ContactId": first, "IsPrimary": true})
	other := b.create("OpportunityContactRole", map[string]any{"OpportunityId": opportunity, "ContactId": second})
	b.mustRemove("Contact", first)
	b.update("OpportunityContactRole", other, map[string]any{"IsPrimary": true})
	succeeded(b, b.undelete(first)[0], first)
	if !b.live("OpportunityContactRole", role) {
		t.Fatal("role not restored")
	}
	got := b.text("SELECT string_agg(id||':'||is_primary::text,',' ORDER BY id) FROM public.opportunity_contact_roles WHERE tenant_id=$1 AND opportunity_id=$2", opportunity)
	if strings.Count(got, ":true") != 1 || !strings.Contains(got, other+":true") {
		t.Fatal("roles", got)
	}
}
