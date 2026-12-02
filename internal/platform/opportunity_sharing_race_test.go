package platform

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// The mover owns the first parent lock and moves the child before releasing
// it. A pending peer write must not follow the child into a hidden parent.
func TestOpportunityContactRoleConcurrentReparentAccess(t *testing.T) {
	for _, op := range []string{"update", "delete"} {
		t.Run(op, func(t *testing.T) {
			f := newWriteFixture(t)
			peer := sharingUser(t, f, "opp-race-peer", "Standard User")
			setOWD(t, f, "Opportunity", "None")
			allowed := sharedOpportunity(t, f, peer, "")
			hidden := sharedOpportunity(t, f, f.user, "")
			contact := mustCreate(t, f, peer, "Contact", map[string]any{"LastName": "C"})
			role := mustCreate(t, f, f.user, "OpportunityContactRole", map[string]any{"OpportunityId": allowed, "ContactId": contact})
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			locked, reached := make(chan struct{}), make(chan struct{})
			moved, pending := make(chan error, 1), make(chan error, 1)
			go func() {
				moved <- f.s.within(ctx, Principal{Tenant: f.tenant, User: f.user}, func(s *Store, p Principal) error {
					var id string
					if e := s.tx.QueryRow(ctx, "SELECT id FROM public.opportunities WHERE tenant_id=$1 AND id=$2 FOR UPDATE", f.tenant, allowed).Scan(&id); e != nil {
						return e
					}
					close(locked)
					select {
					case <-reached:
					case <-ctx.Done():
						return ctx.Err()
					}
					// The mover holds both relevant parents before it updates the child.
					if e := s.tx.QueryRow(ctx, "SELECT id FROM public.opportunities WHERE tenant_id=$1 AND id=$2 FOR UPDATE", f.tenant, hidden).Scan(&id); e != nil {
						return e
					}
					_, e := s.tx.Exec(ctx, "UPDATE opportunity_contact_roles SET opportunity_id=$3 WHERE tenant_id=$1 AND id=$2", f.tenant, role, hidden)
					return e
				})
			}()
			go func() {
				select {
				case <-locked:
				case <-ctx.Done():
					pending <- ctx.Err()
					return
				}
				pending <- f.s.within(ctx, Principal{Tenant: f.tenant, User: peer}, func(s *Store, p Principal) error {
					s.tx = opportunityParentBarrierTx{Tx: s.tx, reached: reached}
					if op == "update" {
						return s.recordTx(p).Update(ctx, "OpportunityContactRole", role, map[string]any{"Role": "Decision Maker"})
					}
					return s.recordTx(p).Delete(ctx, "OpportunityContactRole", role)
				})
			}()
			select {
			case e := <-moved:
				if e != nil {
					t.Fatal(e)
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			select {
			case e := <-pending:
				var api *APIError
				if errors.Is(e, pgx.ErrNoRows) {
					t.Fatal("raw database error", e)
				}
				if !errors.As(e, &api) || api.Code != "NOT_FOUND" {
					t.Fatalf("%s after reparent: %v; want NOT_FOUND", op, e)
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			r := queryAs(t, f, f.user, "SELECT Role,OpportunityId FROM OpportunityContactRole WHERE Id = '"+role+"'")
			if r.TotalSize != 1 || r.Records[0]["OpportunityId"] != hidden || r.Records[0]["Role"] != nil {
				t.Fatal("pending write modified the hidden child", r)
			}
		})
	}
}
