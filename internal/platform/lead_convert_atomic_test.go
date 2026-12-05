package platform

import (
	"context"
	"salescompel/internal/metadata"
	"salescompel/internal/records"
	"testing"
)

func TestConvertRollsBack(t *testing.T) {
	f := newWriteFixture(t)
	id := conversionLead(t, f, f.user)
	if _, err := metadata.CreateField(context.Background(), f.s.pool, f.tenant, metadata.FieldInput{Object: "Opportunity", Name: "Required__c", Label: "Required", Type: "Text", Length: 80}); err != nil {
		t.Fatal(err)
	}
	// The schema API forbids required custom fields on shared standard tables.
	// Create the field through that API, then inject required catalog metadata
	// in this isolated tenant to exercise late records validation and rollback.
	conversionSQL(t, f, `UPDATE sc_catalog.fields SET definition=jsonb_set(definition,'{field,nillable}','false') WHERE tenant_id=$1 AND api_name='Required__c'`)
	before := f.setupCount("SELECT count(*) FROM public.accounts WHERE tenant_id=$1")
	_, err := convertAs(t, f, f.user, records.ConvertRequest{LeadID: id, ConvertedStatus: "Qualified"})
	wantCode(t, "required Opportunity field", err, "REQUIRED_FIELD_MISSING")
	if f.setupCount("SELECT count(*) FROM public.accounts WHERE tenant_id=$1") != before {
		t.Fatal("account survived")
	}
	for _, table := range []string{"contacts", "opportunities", "opportunity_contact_roles"} {
		if n := f.setupCount("SELECT count(*) FROM public." + table + " WHERE tenant_id=$1"); n != 0 {
			t.Fatalf("%s survived: %d", table, n)
		}
	}
	assertConversionFields(t, conversionRow(t, f, "Lead", id), map[string]any{"IsConverted": false, "ConvertedAccountId": nil})
}
func TestConvertConcurrent(t *testing.T) {
	f := newWriteFixture(t)
	id := conversionLead(t, f, f.user)
	start := make(chan struct{})
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() {
			<-start
			_, err := convertAs(t, f, f.user, records.ConvertRequest{LeadID: id, ConvertedStatus: "Qualified"})
			results <- err
		}()
	}
	close(start)
	successes := 0
	for i := 0; i < 2; i++ {
		if err := <-results; err == nil {
			successes++
		} else {
			wantConvertError(t, err, "CANNOT_UPDATE_CONVERTED_LEAD", "This lead was already converted.")
		}
	}
	if successes != 1 {
		t.Fatal(successes)
	}
	if n := f.setupCount("SELECT count(*) FROM public.contacts WHERE tenant_id=$1"); n != 1 {
		t.Fatal(n)
	}
}
func TestConvertDeleteTargets(t *testing.T) {
	f := newWriteFixture(t)
	id := conversionLead(t, f, f.user)
	result, err := convertAs(t, f, f.user, records.ConvertRequest{LeadID: id, ConvertedStatus: "Qualified"})
	if err != nil {
		t.Fatal(err)
	}
	for _, target := range []struct{ object, id string }{{"Opportunity", *result.OpportunityID}, {"Contact", result.ContactID}, {"Account", result.AccountID}} {
		if err := deleteAs(t, f, f.user, target.object, target.id); err != nil {
			t.Fatal(err)
		}
	}
	assertConversionFields(t, conversionRow(t, f, "Lead", id), map[string]any{"IsConverted": true, "ConvertedAccountId": nil, "ConvertedContactId": nil, "ConvertedOpportunityId": nil})
}

func TestConvertOwnerAndTenantStage(t *testing.T) {
	f := newWriteFixture(t)
	owner := sharingUser(t, f, "converted-owner", "Standard User")
	conversionSQL(t, f, `UPDATE sc_setup.opportunity_stages SET sort_order=0 WHERE tenant_id=$1 AND api_name='Propose'`)
	id := conversionLead(t, f, f.user)
	result, err := convertAs(t, f, f.user, records.ConvertRequest{LeadID: id, ConvertedStatus: "Qualified", OwnerID: owner})
	if err != nil {
		t.Fatal(err)
	}
	for _, target := range []struct{ object, id string }{{"Account", result.AccountID}, {"Contact", result.ContactID}, {"Opportunity", *result.OpportunityID}} {
		if got := ownerOf(t, f, target.object, target.id); got != owner {
			t.Fatal(target.object, got)
		}
	}
	assertConversionFields(t, conversionRow(t, f, "Opportunity", *result.OpportunityID), map[string]any{"StageName": "Propose"})
	id = conversionLead(t, f, f.user)
	conversionSQL(t, f, `UPDATE sc_setup.users SET is_active=false WHERE tenant_id=$1 AND id=$2`, owner)
	_, err = convertAs(t, f, f.user, records.ConvertRequest{LeadID: id, ConvertedStatus: "Qualified", OwnerID: owner})
	wantCode(t, "inactive owner", err, "INVALID_CROSS_REFERENCE_KEY")
}

func TestConvertSearchIndex(t *testing.T) {
	f := newWriteFixture(t)
	id := conversionLead(t, f, f.user)
	// A stale name term proves conversion ran the normal search-sync path.
	conversionSQL(t, f, `UPDATE sc_search.field_terms SET terms=to_tsvector('simple','staleterm') WHERE tenant_id=$1 AND record_id=$2`, id)
	if _, err := convertAs(t, f, f.user, records.ConvertRequest{LeadID: id, ConvertedStatus: "Qualified"}); err != nil {
		t.Fatal(err)
	}
	if n := f.setupCount(`SELECT count(*) FROM sc_search.field_terms WHERE tenant_id=$1 AND record_id=$2 AND terms @@ plainto_tsquery('simple','staleterm')`, id); n != 0 {
		t.Fatal("stale conversion index", n)
	}
	if n := f.setupCount(`SELECT count(*) FROM sc_search.field_terms WHERE tenant_id=$1 AND record_id=$2 AND terms @@ plainto_tsquery('simple','Turner')`, id); n == 0 {
		t.Fatal("missing lead name terms")
	}
}
