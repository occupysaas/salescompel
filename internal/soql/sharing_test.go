package soql

import (
	"strings"
	"testing"

	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"salescompel/internal/policy/policytest"
)

func sharingPrincipal(perms policy.Permissions, owd map[string]string) *policy.Principal {
	snap := metadata.Snapshot{Objects: metadata.StandardObjects()}
	for i := range snap.Objects {
		snap.Objects[i].ID = "obj-" + snap.Objects[i].Name
	}
	return &policy.Principal{Tenant: "t", User: "005u", Perms: perms, Catalog: &snap, Sharing: policy.NewSharing(owd)}
}

func crudPerms() policy.Permissions {
	crud := policy.ObjectAccess{Read: true, Create: true, Edit: true, Delete: true}
	return policy.Union(policy.PermissionSet{Objects: map[string]policy.ObjectAccess{"Account": crud, "Contact": crud}})
}

func clauseFor(p *policy.Principal, object string, level Level) (string, []any) {
	var args []any
	o, _ := p.Catalog.Object(object)
	c := SharingClause(p, "r", o, level, func(v any) int { args = append(args, v); return len(args) + 1 })
	return c, args
}

// Each term of the spec's predicate, per level (Task 6).
func TestSharingClauseTerms(t *testing.T) {
	std := crudPerms()
	cases := []struct {
		name   string
		perms  policy.Permissions
		owd    map[string]string
		object string
		level  Level
		want   []string // substrings; nil means no clause
		absent []string
	}{
		{"public read/write read", std, nil, "Account", LevelRead, nil, nil},
		{"public read/write edit", std, nil, "Account", LevelEdit, nil, nil},
		{"public read/write delete needs owner", std, nil, "Account", LevelDelete, []string{"r.owner_id IN"}, []string{"sc_sharing.shares", "owner_rules"}},
		{"read only read", std, map[string]string{"Account": "Read"}, "Account", LevelRead, nil, nil},
		{"read only edit", std, map[string]string{"Account": "Read"}, "Account", LevelEdit, []string{"r.owner_id IN", "sh.access_level IN ('Edit')", "owner_rules"}, nil},
		{"private read", std, map[string]string{"Account": "None"}, "Account", LevelRead, []string{"r.owner_id IN", "sh.access_level IN ('Read','Edit')", "owner_rules"}, []string{"ic."}},
		{"private read with private contacts implies parent", std, map[string]string{"Account": "None", "Contact": "None"}, "Account", LevelRead, []string{"FROM \"public\".\"contacts\" ic"}, nil},
		{"view all data bypass", policytest.Admin(), map[string]string{"Account": "None"}, "Account", LevelDelete, nil, nil},
		{"unknown OWD fails closed", std, map[string]string{"Account": "Transfer"}, "Account", LevelRead, []string{"FALSE"}, nil},
		{"contact follows a private account", std, map[string]string{"Account": "None"}, "Contact", LevelEdit, []string{"EXISTS(SELECT 1 FROM \"public\".\"accounts\" sp1", "r.\"account_id\" IS NULL AND r.owner_id="}, nil},
		{"contact under public account", std, nil, "Contact", LevelRead, []string{"r.\"account_id\" IS NOT NULL OR"}, nil},
		{"private contact own OWD", std, map[string]string{"Account": "None", "Contact": "None"}, "Contact", LevelEdit, []string{"contact_access_for_account_owner='Edit'", "cs.contact_access_level IN ('Edit')"}, nil},
		{"private contact read honours None", std, map[string]string{"Account": "None", "Contact": "None"}, "Contact", LevelRead, []string{"coalesce(ro.contact_access_for_account_owner,'Read')<>'None'"}, nil},
		{"share rows follow the parent", std, map[string]string{"Account": "None"}, "AccountShare", LevelRead, []string{"EXISTS(SELECT 1 FROM \"public\".\"accounts\" sp1"}, nil},
		{"setup objects unaffected", std, map[string]string{"Account": "None"}, "User", LevelRead, nil, nil},
		{"Opportunity private Read", std, map[string]string{"Opportunity": "None"}, "Opportunity", LevelRead, []string{".owner_id IN", "sh.access_level IN ('Read','Edit')", "cs.opportunity_access_level IN ('Read','Edit')", "cr.opportunity_access_level IN ('Read','Edit')", "coalesce(ro.opportunity_access_for_account_owner,'Read')<>'None'"}, []string{"contact_access_for_account_owner", "contact_access_level"}},
		{"Opportunity private Edit", std, map[string]string{"Opportunity": "None"}, "Opportunity", LevelEdit, []string{".owner_id IN", "sh.access_level IN ('Edit')", "cs.opportunity_access_level IN ('Edit')", "cr.opportunity_access_level IN ('Edit')", "ro.opportunity_access_for_account_owner='Edit'"}, []string{"contact_access_for_account_owner", "contact_access_level", "('Read','Edit')", "coalesce(ro."}},
		{"Opportunity private Delete", std, map[string]string{"Opportunity": "None"}, "Opportunity", LevelDelete, []string{".owner_id IN"}, []string{"contact_access_for_account_owner", "contact_access_level", "sc_sharing.shares", "owner_rules", "opportunity_access_for_account_owner", "opportunity_access_level", "\"accounts\""}},
		{"OpportunityContactRole private Read", std, map[string]string{"Opportunity": "None"}, "OpportunityContactRole", LevelRead, []string{".owner_id IN", "FROM \"public\".\"opportunities\" sp1", "r.\"opportunity_id\"", "sh.access_level IN ('Read','Edit')", "cs.opportunity_access_level IN ('Read','Edit')", "cr.opportunity_access_level IN ('Read','Edit')", "coalesce(ro.opportunity_access_for_account_owner,'Read')<>'None'"}, []string{"contact_access_for_account_owner", "contact_access_level"}},
		{"OpportunityContactRole private Edit", std, map[string]string{"Opportunity": "None"}, "OpportunityContactRole", LevelEdit, []string{".owner_id IN", "FROM \"public\".\"opportunities\" sp1", "r.\"opportunity_id\"", "sh.access_level IN ('Edit')", "cs.opportunity_access_level IN ('Edit')", "cr.opportunity_access_level IN ('Edit')", "ro.opportunity_access_for_account_owner='Edit'"}, []string{"contact_access_for_account_owner", "contact_access_level", "('Read','Edit')", "coalesce(ro."}},
		{"OpportunityContactRole private Delete", std, map[string]string{"Opportunity": "None"}, "OpportunityContactRole", LevelDelete, []string{".owner_id IN", "FROM \"public\".\"opportunities\" sp1", "r.\"opportunity_id\""}, []string{"contact_access_for_account_owner", "contact_access_level", "sc_sharing.shares", "owner_rules", "opportunity_access_for_account_owner", "opportunity_access_level", "\"accounts\""}},
		{"OpportunityLineItem private Read", std, map[string]string{"Opportunity": "None"}, "OpportunityLineItem", LevelRead, []string{".owner_id IN", "FROM \"public\".\"opportunities\" sp1", "r.\"opportunity_id\"", "sh.access_level IN ('Read','Edit')", "cs.opportunity_access_level IN ('Read','Edit')", "cr.opportunity_access_level IN ('Read','Edit')", "coalesce(ro.opportunity_access_for_account_owner,'Read')<>'None'"}, []string{"contact_access_for_account_owner", "contact_access_level"}},
		{"OpportunityLineItem private Edit", std, map[string]string{"Opportunity": "None"}, "OpportunityLineItem", LevelEdit, []string{".owner_id IN", "FROM \"public\".\"opportunities\" sp1", "r.\"opportunity_id\"", "sh.access_level IN ('Edit')", "cs.opportunity_access_level IN ('Edit')", "cr.opportunity_access_level IN ('Edit')", "ro.opportunity_access_for_account_owner='Edit'"}, []string{"contact_access_for_account_owner", "contact_access_level", "('Read','Edit')", "coalesce(ro."}},
		{"OpportunityLineItem private Delete", std, map[string]string{"Opportunity": "None"}, "OpportunityLineItem", LevelDelete, []string{".owner_id IN", "FROM \"public\".\"opportunities\" sp1", "r.\"opportunity_id\""}, []string{"contact_access_for_account_owner", "contact_access_level", "sc_sharing.shares", "owner_rules", "opportunity_access_for_account_owner", "opportunity_access_level", "\"accounts\""}},
		{"OpportunityHistory private Read", std, map[string]string{"Opportunity": "None"}, "OpportunityHistory", LevelRead, []string{".owner_id IN", "FROM \"public\".\"opportunities\" sp1", "r.\"opportunity_id\"", "sh.access_level IN ('Read','Edit')", "cs.opportunity_access_level IN ('Read','Edit')", "cr.opportunity_access_level IN ('Read','Edit')", "coalesce(ro.opportunity_access_for_account_owner,'Read')<>'None'"}, []string{"contact_access_for_account_owner", "contact_access_level"}},
		{"OpportunityHistory private Edit", std, map[string]string{"Opportunity": "None"}, "OpportunityHistory", LevelEdit, []string{".owner_id IN", "FROM \"public\".\"opportunities\" sp1", "r.\"opportunity_id\"", "sh.access_level IN ('Edit')", "cs.opportunity_access_level IN ('Edit')", "cr.opportunity_access_level IN ('Edit')", "ro.opportunity_access_for_account_owner='Edit'"}, []string{"contact_access_for_account_owner", "contact_access_level", "('Read','Edit')", "coalesce(ro."}},
		{"OpportunityHistory private Delete", std, map[string]string{"Opportunity": "None"}, "OpportunityHistory", LevelDelete, []string{".owner_id IN", "FROM \"public\".\"opportunities\" sp1", "r.\"opportunity_id\""}, []string{"contact_access_for_account_owner", "contact_access_level", "sc_sharing.shares", "owner_rules", "opportunity_access_for_account_owner", "opportunity_access_level", "\"accounts\""}},
	}
	for _, c := range cases {
		got, _ := clauseFor(sharingPrincipal(c.perms, c.owd), c.object, c.level)
		if c.want == nil && got != "" {
			t.Errorf("%s: want no clause, got %s", c.name, got)
		}
		for _, w := range c.want {
			if !strings.Contains(got, w) {
				t.Errorf("%s: missing %q in %s", c.name, w, got)
			}
		}
		for _, w := range c.absent {
			if strings.Contains(got, w) {
				t.Errorf("%s: unexpected %q in %s", c.name, w, got)
			}
		}
	}
}

// The user is one parameter, numbered after the caller's; the rule term
// adds the object ID.
func TestSharingClauseArgs(t *testing.T) {
	p := sharingPrincipal(crudPerms(), map[string]string{"Account": "None"})
	got, args := clauseFor(p, "Account", LevelRead)
	if len(args) != 3 || args[0] != "t" || args[1] != "005u" || args[2] != "obj-Account" || !strings.Contains(got, "up.tenant_id=$2 AND up.user_id=$3") || !strings.Contains(got, "ru.object_id=$4") {
		t.Fatalf("args %v in %s", args, got)
	}
}

func TestSharingImplicitParentUnknownChildOWD(t *testing.T) {
	for _, child := range []string{"Contact", "Opportunity"} {
		for _, owd := range []string{"Transfer", "", "None", "Read", "Edit", "ControlledByParent"} {
			t.Run(child+"/"+owd, func(t *testing.T) {
				p := sharingPrincipal(policytest.Admin(), map[string]string{"Contact": "ControlledByParent", "Opportunity": "ControlledByParent", child: owd})
				s := &sharer{p: p, addArg: func(any) int { return 1 }}
				got := s.implicitParent("a")
				valid := owd == "None" || owd == "Read" || owd == "Edit"
				if valid && !strings.Contains(got, "ic.") {
					t.Fatalf("valid %s OWD %q omitted: %s", child, owd, got)
				}
				if !valid && got != "FALSE" {
					t.Fatalf("invalid %s OWD %q implies parent: %s", child, owd, got)
				}
			})
		}
	}
}
