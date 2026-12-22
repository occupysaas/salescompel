package migration

import (
	"context"
	"encoding/json"
	"github.com/jackc/pgx/v5"
	"reflect"
	"salescompel/internal/layout"
	"salescompel/internal/listviews"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"slices"
	"strings"
	"testing"
)

func TestLeadsUpgrade(t *testing.T) {
	ctx := context.Background()
	p := testPool(t)
	if e := up(ctx, p, manifest()[:1]); e != nil {
		t.Fatal(e)
	}
	if _, e := p.Exec(ctx, "INSERT INTO tenants VALUES('leads-old')"); e != nil {
		t.Fatal(e)
	}
	if e := up(ctx, p, manifest()[:14]); e != nil {
		t.Fatal(e)
	}
	if _, e := p.Exec(ctx, `INSERT INTO sc_setup.permission_sets(id,tenant_id,name,label) VALUES('0PS000000000001AAA','leads-old','Custom','System Administrator')`); e != nil {
		t.Fatal(e)
	}
	if _, e := p.Exec(ctx, `INSERT INTO sc_setup.profiles(id,tenant_id,name,permission_set_id) VALUES('00e000000000001AAA','leads-old','Custom Profile','0PS000000000001AAA'); UPDATE sc_setup.permission_sets SET profile_id='00e000000000001AAA',is_owned_by_profile=true WHERE tenant_id='leads-old' AND name='Custom'`); e != nil {
		t.Fatal(e)
	}
	before := profileGrants(t, p, "leads-old", "Standard User")
	if _, e := p.Exec(ctx, `INSERT INTO public.accounts(tenant_id,id,name) VALUES('leads-old','001000000000001AAA','Preserved')`); e != nil {
		t.Fatal(e)
	}
	// Migration 15 alone, twice, must leave every existing grant as it was;
	// later migrations may add grants of their own, so they run afterwards.
	if m := manifest()[14].entry; m.Version != 15 || m.Name != "leads" {
		t.Fatal("manifest entry 15 is not leads:", m.Version, m.Name)
	}
	if e := up(ctx, p, manifest()[:15]); e != nil {
		t.Fatal(e)
	}
	if e := up(ctx, p, manifest()[:15]); e != nil {
		t.Fatal(e)
	}
	after := profileGrants(t, p, "leads-old", "Standard User")
	var kept []string
	for _, line := range after {
		if !strings.HasPrefix(line, "object Lead ") && !strings.HasPrefix(line, "field Lead.") {
			kept = append(kept, line)
		}
	}
	if !reflect.DeepEqual(before, kept) {
		t.Fatal("existing grants changed")
	}
	if e := Up(ctx, p); e != nil {
		t.Fatal(e)
	}
	// The later migrations (16, products, to 24, account hierarchy) may only
	// add their own grants.
	var rest, added []string
	for _, line := range profileGrants(t, p, "leads-old", "Standard User") {
		addedGrant := strings.HasPrefix(line, "field Opportunity.Pricebook2Id ") || strings.HasPrefix(line, "field Opportunity.CampaignId ") || strings.HasPrefix(line, "field Opportunity.SyncedQuoteId ") || strings.HasPrefix(line, "field Account.ParentId ") ||
			strings.HasPrefix(line, "field Contact.EmailBounced") || strings.HasPrefix(line, "field Lead.EmailBounced")
		for _, o := range []string{"Product2", "Pricebook2", "PricebookEntry", "OpportunityLineItem", "Campaign", "CampaignMember", "CampaignMemberStatus", "Quote", "QuoteLineItem", "Task", "Event", "Note", "EmailMessage", "EmailMessageRelation"} {
			addedGrant = addedGrant || strings.HasPrefix(line, "object "+o+" ") || strings.HasPrefix(line, "field "+o+".")
		}
		if addedGrant {
			added = append(added, line)
		} else {
			rest = append(rest, line)
		}
	}
	if !reflect.DeepEqual(after, rest) {
		t.Fatal("a later migration changed existing grants")
	}
	for _, want := range []string{"object Product2 ", "object Pricebook2 ", "object PricebookEntry ", "object OpportunityLineItem ", "field Opportunity.Pricebook2Id "} {
		if !slices.ContainsFunc(added, func(line string) bool { return strings.HasPrefix(line, want) }) {
			t.Fatal("missing product grant", want)
		}
	}
	var preserved string
	if e := p.QueryRow(ctx, `SELECT name FROM public.accounts WHERE tenant_id='leads-old' AND id='001000000000001AAA'`).Scan(&preserved); e != nil || preserved != "Preserved" {
		t.Fatal(preserved, e)
	}
	var custom bool
	if e := p.QueryRow(ctx, `SELECT permissions_convert_leads FROM sc_setup.permission_sets WHERE tenant_id='leads-old' AND name='Custom'`).Scan(&custom); e != nil || custom {
		t.Fatal("custom set gained ConvertLeads", e)
	}
	seedTenant(t, p, "leads-new")
	for _, tenant := range []string{"leads-old", "leads-new"} {
		if e := inTenant(p, tenant, func(tx pgx.Tx) error {
			s, e := metadata.Load(ctx, tx, tenant)
			if e != nil {
				return e
			}
			lead, e := s.Object("Lead")
			if e != nil {
				return e
			}
			for _, want := range metadata.StandardObjects() {
				if want.Name != "Lead" && want.Name != "LeadStatus" {
					continue
				}
				got, e := s.Object(want.Name)
				if e != nil {
					return e
				}
				for _, wf := range want.Fields {
					gf, e := s.Field(got.Name, wf.Name)
					if e != nil {
						return e
					}
					gf.ID = ""
					gf.Column = ""
					wf.Column = ""
					if !reflect.DeepEqual(gf, wf) {
						t.Errorf("%s %s.%s definition differs: got %+v want %+v", tenant, got.Name, wf.Name, gf, wf)
					}
				}
			}
			for role, want := range map[string]bool{"admin": true, "restricted": true} {
				perms, _, err := policy.RoleProfilePermissions(ctx, tx, tenant, role)
				if err != nil {
					return err
				}
				if perms.System().ConvertLeads != want || !perms.Object("Lead").Create {
					t.Errorf("%s %s loaded permissions incorrect", tenant, role)
				}
			}
			var n int
			if e = tx.QueryRow(ctx, `SELECT count(*) FROM sc_setup.lead_statuses WHERE tenant_id=$1`, tenant).Scan(&n); e != nil {
				return e
			}
			if n != 5 {
				t.Errorf("statuses=%d", n)
			}
			var access string
			if e = tx.QueryRow(ctx, `SELECT internal_access FROM sc_sharing.object_settings WHERE tenant_id=$1 AND object_id=$2`, tenant, lead.ID).Scan(&access); e != nil {
				return e
			}
			if access != "Edit" {
				t.Error(access)
			}
			if tenant == "leads-new" {
				if e = layout.SeedDefaults(ctx, tx, tenant); e != nil {
					return e
				}
				if e = listviews.EnsureBuiltins(ctx, tx, tenant, lead); e != nil {
					return e
				}
			}
			if e = tx.QueryRow(ctx, `SELECT count(*) FROM sc_setup.layouts WHERE tenant_id=$1 AND object_id=$2`, tenant, lead.ID).Scan(&n); e != nil {
				return e
			}
			if n != 1 {
				t.Error("layout missing")
			}
			var raw []byte
			if e = tx.QueryRow(ctx, `SELECT body FROM sc_setup.layouts WHERE tenant_id=$1 AND object_id=$2`, tenant, lead.ID).Scan(&raw); e != nil {
				return e
			}
			var body layout.Body
			if e = json.Unmarshal(raw, &body); e != nil {
				return e
			}
			if !reflect.DeepEqual(body, layout.DefaultBody("Lead")) {
				t.Error("layout differs")
			}
			if got := layout.ListColumns(lead, body); !reflect.DeepEqual(got, []string{"Name", "Company", "Status", "OwnerId", "Title"}) {
				t.Error("compact columns", got)
			}
			if e = tx.QueryRow(ctx, `SELECT count(*) FROM sc_ui.list_views WHERE tenant_id=$1 AND object_id=$2 AND label='All Open Leads' AND filters='[{"field":"IsConverted","operation":"equals","value":"false"}]'::jsonb`, tenant, lead.ID).Scan(&n); e != nil {
				return e
			}
			if n != 1 {
				t.Error("open leads view missing")
			}
			return nil
		}); e != nil {
			t.Fatal(e)
		}
	}
	for _, table := range []string{"public.leads", "sc_setup.lead_statuses"} {
		var forced bool
		if e := p.QueryRow(ctx, `SELECT relrowsecurity AND relforcerowsecurity FROM pg_class WHERE oid=$1::regclass`, table).Scan(&forced); e != nil || !forced {
			t.Fatal(table, forced, e)
		}
	}
}
