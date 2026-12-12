package platform

import (
	"context"
	"errors"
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
	done := make(chan error, 1)
	p := Principal{Tenant: f.tenant, User: f.user}
	err := f.s.within(ctx, p, func(s *Store, p Principal) error {
		if _, err := s.tx.Exec(ctx, lockSQL, p.Tenant, id); err != nil {
			return err
		}
		go func() {
			done <- f.s.within(ctx, p, func(s *Store, p Principal) error {
				pid <- int32(s.tx.Conn().PgConn().PID())
				return second(ctx, s, p)
			})
		}()
		var waiter int32
		select {
		case waiter = <-pid:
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
			case <-time.After(10 * time.Millisecond):
			}
		}
		return first(ctx, s, p)
	})
	if err != nil {
		t.Errorf("%v (cause %v)", err, errors.Unwrap(err))
	}
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("%v (cause %v)", err, errors.Unwrap(err))
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
}

func contactQuoteTask(t *testing.T, f writeFixture) (contact, opp, task string) {
	contact = taskContact(t, f, f.account)
	d := opportunityData()
	d["AccountId"] = f.account
	opp = mustCreate(t, f, f.user, "Opportunity", d)
	mustCreate(t, f, f.user, "Quote", map[string]any{"Name": "Proposal", "OpportunityId": opp, "ContactId": contact})
	task = mustCreate(t, f, f.user, "Task", map[string]any{"WhoId": contact, "WhatId": opp})
	return
}

func TestContactDeleteConcurrentOpportunityMove(t *testing.T) {
	f := newWriteFixture(t)
	c, o, task := contactQuoteTask(t, f)
	a := taskAccount(t, f)
	runActivityContenders(t, f, "SELECT id FROM public.tasks WHERE tenant_id=$1 AND id=$2 FOR UPDATE", task,
		func(ctx context.Context, s *Store, p Principal) error { return s.recordTx(p).Delete(ctx, "Contact", c) },
		func(ctx context.Context, s *Store, p Principal) error {
			return s.recordTx(p).Update(ctx, "Opportunity", o, map[string]any{"AccountId": a})
		})
	requireBinned(t, f, map[string]string{"Task": task}, c)
}

func TestContactUndeleteConcurrentOpportunityMove(t *testing.T) {
	f := newWriteFixture(t)
	c, o, task := contactQuoteTask(t, f)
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
	conversionSQL(t, f, "UPDATE public.tasks SET system_modstamp='2000-01-01' WHERE tenant_id=$1 AND id=$2", id)
	before := conversionRow(t, f, "Task", id)
	if err := updateAs(t, f, f.user, "Contact", c, map[string]any{"AccountId": taskAccount(t, f)}); err != nil {
		t.Fatal(err)
	}
	if f.setupCount("SELECT count(*) FROM public.tasks WHERE tenant_id=$1 AND id=$2 AND system_modstamp>'2000-01-01'", id) != 1 {
		t.Error("SystemModstamp did not advance")
	}
	assertConversionFields(t, conversionRow(t, f, "Task", id), map[string]any{"LastModifiedDate": before["LastModifiedDate"], "LastModifiedById": before["LastModifiedById"]})
}
