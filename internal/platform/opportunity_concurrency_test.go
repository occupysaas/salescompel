package platform

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// Signal exactly when the update reaches the parent's lock request. With
// the old order it already holds the child lock; with parent-first it does not.
type opportunityParentBarrierTx struct {
	pgx.Tx
	reached chan<- struct{}
}

func (tx opportunityParentBarrierTx) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	if sql == "SELECT id FROM public.opportunities WHERE tenant_id=$1 AND id=$2 FOR NO KEY UPDATE" {
		close(tx.reached)
	}
	return tx.Tx.QueryRow(ctx, sql, args...)
}

func TestOpportunityContactRoleConcurrentUpdateCreate(t *testing.T) {
	f := newWriteFixture(t)
	opp := mustCreate(t, f, f.user, "Opportunity", opportunityData())
	contact := mustCreate(t, f, f.user, "Contact", map[string]any{"LastName": "Buyer"})
	role := mustCreate(t, f, f.user, "OpportunityContactRole", map[string]any{"OpportunityId": opp, "ContactId": contact, "IsPrimary": true})
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	parentLocked, updateAtParent := make(chan struct{}), make(chan struct{})
	results := make(chan error, 2)
	principal := Principal{Tenant: f.tenant, User: f.user}
	go func() {
		results <- f.s.within(ctx, principal, func(s *Store, p Principal) error {
			var id string
			if err := s.tx.QueryRow(ctx, "SELECT id FROM public.opportunities WHERE tenant_id=$1 AND id=$2 FOR UPDATE", f.tenant, opp).Scan(&id); err != nil {
				return err
			}
			close(parentLocked)
			select {
			case <-updateAtParent:
			case <-ctx.Done():
				return ctx.Err()
			}
			// The creator already holds the parent. Its After hook must acquire
			// the original primary's child lock to demote it before committing.
			_, err := s.recordTx(p).Create(ctx, "OpportunityContactRole", map[string]any{"OpportunityId": opp, "ContactId": contact, "IsPrimary": true})
			return err
		})
	}()
	go func() {
		select {
		case <-parentLocked:
		case <-ctx.Done():
			results <- ctx.Err()
			return
		}
		results <- f.s.within(ctx, principal, func(s *Store, p Principal) error {
			s.tx = opportunityParentBarrierTx{Tx: s.tx, reached: updateAtParent}
			return s.recordTx(p).Update(ctx, "OpportunityContactRole", role, map[string]any{"Role": "Decision Maker"})
		})
	}()
	for range 2 {
		select {
		case err := <-results:
			if err != nil {
				t.Errorf("concurrent transaction must commit without deadlock: %v", err)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	if t.Failed() {
		return
	}
	if n := f.setupCount("SELECT count(*) FROM public.opportunity_contact_roles WHERE tenant_id=$1 AND opportunity_id=$2 AND is_primary", opp); n != 1 {
		t.Fatalf("primary count: %d", n)
	}
	rows := queryAs(t, f, f.user, "SELECT Role,IsPrimary FROM OpportunityContactRole WHERE Id = '"+role+"'").Records
	if len(rows) != 1 || rows[0]["Role"] != "Decision Maker" || rows[0]["IsPrimary"] != false {
		t.Fatal(rows)
	}
}
