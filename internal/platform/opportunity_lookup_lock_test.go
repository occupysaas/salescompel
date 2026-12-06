package platform

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
)

// An open write to an opportunity or a contact role must not hold up a write
// that only points a lookup at that row. The first writer could need the
// second writer's record next, and the two would deadlock.
func TestOpportunityWriteLeavesLookupsFree(t *testing.T) {
	f := newWriteFixture(t)
	ctx := context.Background()
	for _, in := range []metadata.FieldInput{
		{Object: "Account", Name: "Main__c", Label: "Main", Type: "Lookup", ReferenceTo: "Opportunity", RelationshipName: "Main__r", ChildRelationshipName: "MainFor"},
		{Object: "Account", Name: "Buyer__c", Label: "Buyer", Type: "Lookup", ReferenceTo: "OpportunityContactRole", RelationshipName: "Buyer__r", ChildRelationshipName: "BuyerFor"},
	} {
		field, e := metadata.CreateField(ctx, f.s.pool, f.tenant, in)
		if e != nil {
			t.Fatal(in.Name, e)
		}
		t.Cleanup(func() {
			f.s.pool.Exec(ctx, "ALTER TABLE public.accounts DROP COLUMN "+pgx.Identifier{field.Column}.Sanitize())
		})
	}
	opp := mustCreate(t, f, f.user, "Opportunity", opportunityData())
	contact := mustCreate(t, f, f.user, "Contact", map[string]any{"LastName": "Buyer"})
	role := mustCreate(t, f, f.user, "OpportunityContactRole", map[string]any{"OpportunityId": opp, "ContactId": contact})
	for i, tc := range []struct {
		name, object, id string
		data             map[string]any
		lookup, target   string
	}{
		{"opportunity", "Opportunity", opp, map[string]any{"Description": "x"}, "Main__c", opp},
		{"opportunity stage", "Opportunity", opp, map[string]any{"StageName": "Propose"}, "Main__c", opp},
		{"opportunity amount", "Opportunity", opp, map[string]any{"Amount": "1200"}, "Main__c", opp},
		{"new role, lookup to its opportunity", "OpportunityContactRole", "", map[string]any{"OpportunityId": opp, "ContactId": contact}, "Main__c", opp},
		{"role, lookup to its opportunity", "OpportunityContactRole", role, map[string]any{"Role": "Evaluator"}, "Main__c", opp},
		{"role, lookup to the role", "OpportunityContactRole", role, map[string]any{"Role": "Decision Maker"}, "Buyer__c", role},
	} {
		t.Run(tc.name, func(t *testing.T) {
			account := mustCreate(t, f, f.user, "Account", map[string]any{"Name": "Lookup"})
			phone := fmt.Sprint("555-010", i)
			if e := as(t, f, f.user, func(s *Store, p Principal) error {
				var e error
				if tc.id == "" {
					_, e = s.recordTx(p).Create(ctx, tc.object, tc.data)
				} else {
					e = s.recordTx(p).Update(ctx, tc.object, tc.id, tc.data)
				}
				if e != nil {
					return e
				}
				// The second writer commits while this transaction is open.
				limited, cancel := context.WithTimeout(ctx, 10*time.Second)
				defer cancel()
				if e = f.s.within(limited, p, func(s *Store, p Principal) error {
					return s.recordTx(p).Update(limited, "Account", account, map[string]any{tc.lookup: tc.target})
				}); e != nil {
					return fmt.Errorf("the lookup waited for the open write: %w", e)
				}
				return s.recordTx(p).Update(ctx, "Account", account, map[string]any{"Phone": phone})
			}); e != nil {
				t.Fatal(e)
			}
			r := queryAs(t, f, f.user, "SELECT Phone,"+tc.lookup+" FROM Account WHERE Id = '"+account+"'").Records
			if len(r) != 1 || r[0]["Phone"] != phone || r[0][tc.lookup] != tc.target {
				t.Fatal(r)
			}
		})
	}
}
