package platform

import (
	"context"
	"errors"
	"fmt"

	"testing"
	"time"
)

type activityOperation func(context.Context, *Store, Principal) error

// Hold the first operation's row lock until PostgreSQL confirms the second
// transaction is waiting on it. Then finish both operations through records.
func runActivityContenders(t *testing.T, f writeFixture, lockSQL, id string, first, second activityOperation) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	pid := make(chan int32, 1)
	var done chan struct{}
	var secondErr error // read only after done closes
	early := func() error {
		if secondErr != nil {
			return fmt.Errorf("second transaction before blocking: %w", secondErr)
		}
		return errors.New("second transaction completed before blocking")
	}
	p := Principal{Tenant: f.tenant, User: f.user}
	err := f.s.within(ctx, p, func(s *Store, p Principal) error {
		if _, err := s.tx.Exec(ctx, lockSQL, p.Tenant, id); err != nil {
			return err
		}
		done = make(chan struct{})
		go func() {
			defer close(done)
			secondErr = f.s.within(ctx, p, func(s *Store, p Principal) error {
				pid <- int32(s.tx.Conn().PgConn().PID())
				return second(ctx, s, p)
			})
		}()
		var waiter int32
		select {
		case waiter = <-pid:
		case <-done:
			return early()
		case <-ctx.Done():
			return ctx.Err()
		}
		for {
			var waiting bool
			if err := s.tx.QueryRow(ctx, "SELECT pg_backend_pid()=ANY(pg_blocking_pids($1))", waiter).Scan(&waiting); err != nil {
				return err
			}
			if waiting {
				break
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-done:
				return early()
			case <-time.After(10 * time.Millisecond):
			}
		}
		return first(ctx, s, p)
	})
	if err != nil {
		t.Errorf("%v (cause %v)", err, errors.Unwrap(err))
	}
	if done == nil {
		return
	}
	select {
	case <-done:
		if secondErr != nil && !errors.Is(err, secondErr) {
			t.Errorf("%v (cause %v)", secondErr, errors.Unwrap(secondErr))
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}

func contactQuoteTask(t *testing.T, f writeFixture) (contact, opp, quote, task string) {
	contact = taskContact(t, f, f.account)
	d := opportunityData()
	d["AccountId"] = f.account
	opp = mustCreate(t, f, f.user, "Opportunity", d)
	quote = mustCreate(t, f, f.user, "Quote", map[string]any{"Name": "Proposal", "OpportunityId": opp, "ContactId": contact})
	task = mustCreate(t, f, f.user, "Task", map[string]any{"WhoId": contact, "WhatId": opp})
	return
}

func TestContactDeleteConcurrentOpportunityMove(t *testing.T) {
	f := newWriteFixture(t)
	c, o, q, task := contactQuoteTask(t, f)
	a := taskAccount(t, f)
	runActivityContenders(t, f, "SELECT id FROM public.quotes WHERE tenant_id=$1 AND id=$2 FOR NO KEY UPDATE", q,
		func(ctx context.Context, s *Store, p Principal) error { return s.recordTx(p).Delete(ctx, "Contact", c) },
		func(ctx context.Context, s *Store, p Principal) error {
			return s.recordTx(p).Update(ctx, "Opportunity", o, map[string]any{"AccountId": a})
		})
	requireBinned(t, f, map[string]string{"Task": task}, c)
}

func TestContactDeleteConcurrentOpportunityDelete(t *testing.T) {
	f := newWriteFixture(t)
	c, o, q, task := contactQuoteTask(t, f)
	runActivityContenders(t, f, `WITH parent AS MATERIALIZED (
 SELECT id FROM public.opportunities WHERE tenant_id=$1
 AND id=(SELECT opportunity_id FROM public.quotes WHERE tenant_id=$1 AND id=$2) FOR UPDATE)
 SELECT q.id FROM public.quotes q JOIN parent ON parent.id=q.opportunity_id
 WHERE q.tenant_id=$1 AND q.id=$2 FOR UPDATE OF q`, q,
		func(ctx context.Context, s *Store, p Principal) error {
			return s.recordTx(p).Delete(ctx, "Opportunity", o)
		},
		func(ctx context.Context, s *Store, p Principal) error { return s.recordTx(p).Delete(ctx, "Contact", c) })
	requireBinned(t, f, map[string]string{"Task": task, "Quote": q}, o)
}

// Contact deletion must wait on the Opportunity before locking a SetNull
// Quote. Its later audit update can recheck the Quote’s Opportunity FK.
func TestContactDeleteConcurrentOpportunityDeleteWithEvent(t *testing.T) {
	f := newWriteFixture(t)
	c, o, q, task := contactQuoteTask(t, f)
	activities := lifecycleActivities(t, f, c, o)
	runActivityContenders(t, f, "SELECT id FROM public.opportunities WHERE tenant_id=$1 AND id=$2 FOR UPDATE", o,
		func(ctx context.Context, s *Store, p Principal) error {
			return s.recordTx(p).Delete(ctx, "Opportunity", o)
		},
		func(ctx context.Context, s *Store, p Principal) error { return s.recordTx(p).Delete(ctx, "Contact", c) })
	requireBinned(t, f, activities, o)
	requireBinned(t, f, map[string]string{"Task": task, "Quote": q}, o)
}

func TestContactDeleteConcurrentTaskRefPatch(t *testing.T) {
	f := newWriteFixture(t)
	c, _, q, task := contactQuoteTask(t, f)
	runActivityContenders(t, f, "SELECT id FROM public.quotes WHERE tenant_id=$1 AND id=$2 FOR SHARE", q,
		func(ctx context.Context, s *Store, p Principal) error {
			return s.recordTx(p).Update(ctx, "Task", task, map[string]any{"WhatId": q})
		},
		func(ctx context.Context, s *Store, p Principal) error { return s.recordTx(p).Delete(ctx, "Contact", c) })
	requireBinned(t, f, map[string]string{"Task": task}, c)
	if f.setupCount("SELECT count(*) FROM sc_bin.tasks WHERE tenant_id=$1 AND id=$2 AND what_id=$3", task, q) != 1 {
		t.Error("binned Task lost the committed WhatId patch")
	}
}

func TestContactUndeleteConcurrentOpportunityMove(t *testing.T) {
	f := newWriteFixture(t)
	c, o, _, task := contactQuoteTask(t, f)
	a := taskAccount(t, f)
	if err := deleteAs(t, f, f.user, "Contact", c); err != nil {
		t.Fatal(err)
	}
	runActivityContenders(t, f, "SELECT id FROM public.opportunities WHERE tenant_id=$1 AND id=$2 FOR NO KEY UPDATE", o,
		func(ctx context.Context, s *Store, p Principal) error {
			return s.recordTx(p).Update(ctx, "Opportunity", o, map[string]any{"AccountId": a})
		},
		func(ctx context.Context, s *Store, p Principal) error {
			r, err := s.recordTx(p).Undelete(ctx, []string{c})
			if err == nil && !r[0].Success {
				return r[0].Err
			}
			return err
		})
	if !t.Failed() {
		assertConversionFields(t, conversionRow(t, f, "Task", task), map[string]any{"AccountId": a})
	}
}

func TestContactMoveTaskSystemModstamp(t *testing.T) {
	f := newWriteFixture(t)
	c := taskContact(t, f, f.account)
	id := mustCreate(t, f, f.user, "Task", map[string]any{"WhoId": c})
	checkAudit := checkSystemRewrite(t, f, map[string]string{"Task": id})
	if err := updateAs(t, f, f.user, "Contact", c, map[string]any{"AccountId": taskAccount(t, f)}); err != nil {
		t.Fatal(err)
	}
	checkAudit()
}

// The Opportunity delete holds a Task that the Contact cascade reaches after
// the contact role. The Contact delete must wait on the Opportunity before it
// locks the role.
func TestContactDeleteConcurrentOpportunityDeleteWithContactRole(t *testing.T) {
	f := newWriteFixture(t)
	c := taskContact(t, f, f.account)
	o := mustCreate(t, f, f.user, "Opportunity", opportunityData())
	role := mustCreate(t, f, f.user, "OpportunityContactRole", map[string]any{"ContactId": c, "OpportunityId": o})
	task := mustCreate(t, f, f.user, "Task", map[string]any{"WhoId": c, "WhatId": o})
	runActivityContenders(t, f, `WITH parent AS MATERIALIZED (
 SELECT id FROM public.opportunities WHERE tenant_id=$1
 AND id=(SELECT what_id FROM public.tasks WHERE tenant_id=$1 AND id=$2) FOR UPDATE)
 SELECT k.id FROM public.tasks k JOIN parent ON parent.id=k.what_id
 WHERE k.tenant_id=$1 AND k.id=$2 FOR UPDATE OF k`, task,
		func(ctx context.Context, s *Store, p Principal) error {
			return s.recordTx(p).Delete(ctx, "Opportunity", o)
		},
		func(ctx context.Context, s *Store, p Principal) error { return s.recordTx(p).Delete(ctx, "Contact", c) })
	requireBinned(t, f, map[string]string{"Task": task}, o)
	if f.setupCount("SELECT count(*) FROM sc_bin.opportunity_contact_roles WHERE tenant_id=$1 AND id=$2 AND delete_root=$3", role, o) != 1 {
		t.Error("contact role absent from Opportunity bin")
	}
}
