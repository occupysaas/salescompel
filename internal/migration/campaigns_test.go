package migration

import "testing"

// A version 16 tenant may already have edited its Opportunity layout or
// created profiles that should receive no new campaign grants.
func TestCampaignUpgradePreservesTenantConfiguration(t *testing.T) {
	p := testPool(t)
	ctx := t.Context()
	if err := up(ctx, p, manifest()[:1]); err != nil {
		t.Fatal(err)
	}
	productExec(t, p, "INSERT INTO tenants VALUES('campaign-old')")
	if err := up(ctx, p, manifest()[:16]); err != nil {
		t.Fatal(err)
	}
	productExec(t, p,
		`UPDATE sc_setup.layouts SET body=jsonb_set(body,'{detailSections,0,heading}','"Edited"') WHERE tenant_id='campaign-old' AND name='Opportunity Layout'`,
		`WITH profile AS (INSERT INTO sc_setup.profiles(id,tenant_id,name,permission_set_id) VALUES('00e000000000001AAA','campaign-old','Custom','0PS000000000001AAA') RETURNING *)
     INSERT INTO sc_setup.permission_sets(id,tenant_id,name,label,is_owned_by_profile,profile_id) SELECT permission_set_id,tenant_id,'Custom','Custom',true,id FROM profile`)
	if err := Up(ctx, p); err != nil {
		t.Fatal(err)
	}
	var heading string
	var grants int
	if err := p.QueryRow(ctx, `SELECT body#>>'{detailSections,0,heading}',
 (SELECT count(*) FROM sc_setup.object_permissions WHERE parent_id='0PS000000000001AAA') +
 (SELECT count(*) FROM sc_setup.field_permissions WHERE parent_id='0PS000000000001AAA')
 FROM sc_setup.layouts WHERE tenant_id='campaign-old' AND name='Opportunity Layout'`).Scan(&heading, &grants); err != nil || heading != "Edited" || grants != 0 {
		t.Fatalf("heading %q, grants %d, error %v", heading, grants, err)
	}
}
