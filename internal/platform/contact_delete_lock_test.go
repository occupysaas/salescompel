package platform

import (
	"context"
	"errors"
	"fmt"
	"testing"
)

// The Account delete wins. A Contact delete that reaches the Account only
// when touchLinks rechecks the Lead's FK already holds the Contact.
func TestContactDeleteConcurrentAccountDelete(t *testing.T) {
	f := newWriteFixture(t)
	c := taskContact(t, f, f.account)
	lead := taskLead(t, f)
	if _, err := f.s.pool.Exec(context.Background(), `UPDATE public.leads SET status='Qualified',is_converted=true,converted_date=(now() AT TIME ZONE 'UTC')::date,converted_account_id=$3,converted_contact_id=$4 WHERE tenant_id=$1 AND id=$2`, f.tenant, lead, f.account, c); err != nil {
		t.Fatal(err)
	}
	accountWinsDelete(t, f, c)
	if f.setupCount("SELECT count(*) FROM public.leads WHERE tenant_id=$1 AND id=$2 AND converted_contact_id IS NULL AND converted_account_id IS NULL", lead) != 1 {
		t.Error("converted Lead kept a deleted link")
	}
}

func accountWinsDelete(t *testing.T, f writeFixture, c string) {
	t.Helper()
	raceAccountDelete(t, f, func(ctx context.Context, s *Store, p Principal) error {
		err := s.recordTx(p).Delete(ctx, "Contact", c)
		var api *APIError
		if errors.As(err, &api) && api.Code == "ENTITY_IS_DELETED" {
			return nil
		}
		if err == nil {
			return errors.New("Contact was already deleted by Account cascade")
		}
		return err
	})
	requireBinned(t, f, map[string]string{"Contact": c}, f.account)
}

// The Account also needs the Opportunity whose lookup Contact delete clears.
func TestContactDeleteConcurrentAccountDeleteWithOpportunity(t *testing.T) {
	f := newWriteFixture(t)
	c, o, _ := contactLookupOpportunity(t, f)
	accountWinsDelete(t, f, c)
	if f.setupCount("SELECT count(*) FROM sc_bin.opportunities WHERE tenant_id=$1 AND id=$2 AND delete_root=$3", o, f.account) != 1 {
		t.Error("Opportunity absent from Account bin")
	}
}

func TestContactDeleteConcurrentPrimaryRoleUndelete(t *testing.T) {
	f := newWriteFixture(t)
	c, o, _ := contactLookupOpportunity(t, f)
	role := mustCreate(t, f, f.user, "OpportunityContactRole", map[string]any{"ContactId": c, "OpportunityId": o, "IsPrimary": true})
	if err := deleteAs(t, f, f.user, "OpportunityContactRole", role); err != nil {
		t.Fatal(err)
	}
	runActivityContenders(t, f, holdOpportunityNKU, o, deleteContactOp(c),
		func(ctx context.Context, s *Store, p Principal) error {
			r, err := s.recordTx(p).Undelete(ctx, []string{role})
			if err != nil {
				return err
			}
			if r[0].Err == nil || r[0].Err.Code != "UNDELETE_FAILED" || r[0].Err.Message != "Cannot undelete because a parent record is deleted." {
				return fmt.Errorf("expected deleted parent refusal, got %+v", r[0])
			}
			return nil
		})
	requireBinned(t, f, map[string]string{"Contact": c}, c)
	if f.setupCount("SELECT count(*) FROM sc_bin.opportunity_contact_roles WHERE tenant_id=$1 AND id=$2 AND delete_root=$2", role) != 1 {
		t.Error("role did not stay in its own bin")
	}
}

// The Opportunity's Account can differ from the Contact's. Both deletes
// succeed because deleting that Account only cascades to the Opportunity.
func TestContactDeleteConcurrentAccountDeleteAcrossAccounts(t *testing.T) {
	f := newWriteFixture(t)
	c, o, _ := contactLookupOpportunity(t, f)
	if err := updateAs(t, f, f.user, "Contact", c, map[string]any{"AccountId": taskAccount(t, f)}); err != nil {
		t.Fatal(err)
	}
	raceAccountDelete(t, f, deleteContactOp(c))
	requireBinned(t, f, map[string]string{"Contact": c}, c)
	if f.setupCount("SELECT count(*) FROM sc_bin.opportunities WHERE tenant_id=$1 AND id=$2 AND delete_root=$3", o, f.account) != 1 {
		t.Error("Opportunity absent from Account bin")
	}
}

func raceAccountDelete(t *testing.T, f writeFixture, second activityOperation) {
	t.Helper()
	runActivityContenders(t, f, "SELECT id FROM public.accounts WHERE tenant_id=$1 AND id=$2 FOR UPDATE", f.account,
		func(ctx context.Context, s *Store, p Principal) error {
			return s.recordTx(p).Delete(ctx, "Account", f.account)
		}, second)
}
