package platform

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"salescompel/internal/records"
)

// A failure of any single write leaves no trace of the conversion.
func TestConvertLeadRollsBackEveryStep(t *testing.T) {
	f := newWriteFixture(t)
	ctx := context.Background()
	account := mustCreate(t, f, f.user, "Account", map[string]any{"Name": "Existing"})
	contact := mustCreate(t, f, f.user, "Contact", map[string]any{"LastName": "Existing", "AccountId": account})
	if _, e := f.s.pool.Exec(ctx, "CREATE FUNCTION public.refuse_write() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN RAISE EXCEPTION 'refused by test'; END $$"); e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { f.s.pool.Exec(context.Background(), "DROP FUNCTION IF EXISTS public.refuse_write() CASCADE") })
	for _, existing := range []bool{false, true} {
		lead := mustCreate(t, f, f.user, "Lead", fullLead())
		in := records.LeadConvert{LeadID: lead}
		if existing {
			in.AccountID, in.ContactID = account, contact
		}
		before := convertState(t, f)
		for _, table := range []string{"accounts", "contacts", "opportunities", "opportunity_history", "opportunity_contact_roles", "leads"} {
			if _, e := f.s.pool.Exec(ctx, "CREATE TRIGGER refuse_write BEFORE INSERT OR UPDATE ON public."+table+" FOR EACH ROW WHEN (NEW.tenant_id='"+f.tenant+"') EXECUTE FUNCTION public.refuse_write()"); e != nil {
				t.Fatal(e)
			}
			_, e := convertAs(f, f.user, in)
			if _, de := f.s.pool.Exec(ctx, "DROP TRIGGER refuse_write ON public."+table); de != nil {
				t.Fatal(de)
			}
			if e == nil {
				t.Errorf("existing=%v: conversion succeeded although %s refused the write", existing, table)
			}
			if after := convertState(t, f); after != before {
				t.Errorf("existing=%v: a failed write to %s left changes", existing, table)
			}
		}
		// Nothing kept the lead from being converted afterwards.
		mustConvert(t, f, f.user, in)
	}
}

func TestConvertLeadTwiceAtOnce(t *testing.T) {
	f := newWriteFixture(t)
	ctx := context.Background()
	for round := 0; round < 5; round++ {
		lead := mustCreate(t, f, f.user, "Lead", leadData())
		var before, after int
		const accounts = "SELECT count(*) FROM accounts WHERE tenant_id=$1"
		if e := f.s.pool.QueryRow(ctx, accounts, f.tenant).Scan(&before); e != nil {
			t.Fatal(e)
		}
		errs := make([]error, 3)
		var wg sync.WaitGroup
		for i := range errs {
			wg.Add(1)
			go func() {
				defer wg.Done()
				_, errs[i] = convertAs(f, f.user, records.LeadConvert{LeadID: lead})
			}()
		}
		wg.Wait()
		won := 0
		for _, e := range errs {
			if e == nil {
				won++
			} else {
				wantCode(t, "lost race", e, "CANNOT_UPDATE_CONVERTED_LEAD")
			}
		}
		if e := f.s.pool.QueryRow(ctx, accounts, f.tenant).Scan(&after); e != nil || won != 1 || after != before+1 {
			t.Fatalf("%d conversions succeeded, %d new accounts (%v)", won, after-before, e)
		}
	}
}

// A writer that creates a contact role locks the opportunity and then, through
// the foreign key, the contact. A conversion into the same two records locks
// the contact first. That order must not deadlock.
func TestConvertLeadWithConcurrentContactRole(t *testing.T) {
	f := newWriteFixture(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	account := mustCreate(t, f, f.user, "Account", map[string]any{"Name": "A"})
	contact := mustCreate(t, f, f.user, "Contact", map[string]any{"LastName": "C", "AccountId": account})
	data := opportunityData()
	data["AccountId"] = account
	opportunity := mustCreate(t, f, f.user, "Opportunity", data)
	lead := mustCreate(t, f, f.user, "Lead", leadData())
	tx, e := f.s.pool.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer tx.Rollback(context.Background())
	var writer int
	if e = tx.QueryRow(ctx, "SELECT pg_backend_pid() FROM opportunities WHERE tenant_id=$1 AND id=$2 FOR UPDATE", f.tenant, opportunity).Scan(&writer); e != nil {
		t.Fatal(e)
	}
	done := make(chan error, 1)
	go func() {
		_, e := convertAs(f, f.user, records.LeadConvert{LeadID: lead, AccountID: account, ContactID: contact, OpportunityID: opportunity})
		done <- e
	}()
	for waiting := false; !waiting; {
		select {
		case e := <-done:
			t.Fatal("the conversion did not wait for the opportunity:", e)
		case <-time.After(10 * time.Millisecond):
		}
		if e = f.s.pool.QueryRow(ctx, "SELECT EXISTS(SELECT FROM pg_stat_activity WHERE $1=ANY(pg_blocking_pids(pid)))", writer).Scan(&waiting); e != nil {
			t.Fatal(e)
		}
	}
	if _, e = tx.Exec(ctx, "INSERT INTO opportunity_contact_roles(tenant_id,id,opportunity_id,contact_id,is_primary) VALUES($1,'00K000000000001AAA',$2,$3,true)", f.tenant, opportunity, contact); e != nil {
		t.Fatal("contact role:", e)
	}
	if e = tx.Commit(ctx); e != nil {
		t.Fatal(e)
	}
	if e = <-done; e != nil {
		t.Fatal("conversion:", e)
	}
	var roles int
	if e = f.s.pool.QueryRow(ctx, "SELECT count(*) FROM opportunity_contact_roles WHERE tenant_id=$1 AND opportunity_id=$2", f.tenant, opportunity).Scan(&roles); e != nil || roles != 1 {
		t.Fatal("the conversion repeated a role created meanwhile:", roles, e)
	}
}

// An ordinary update and a conversion of one lead: whichever comes second sees
// the other's result.
func TestConvertLeadAgainstUpdate(t *testing.T) {
	f := newWriteFixture(t)
	for round := 0; round < 5; round++ {
		lead := mustCreate(t, f, f.user, "Lead", leadData())
		var wg sync.WaitGroup
		var converted, updated error
		var out records.LeadConvertResult
		wg.Add(2)
		go func() {
			defer wg.Done()
			out, converted = convertAs(f, f.user, records.LeadConvert{LeadID: lead})
		}()
		go func() {
			defer wg.Done()
			updated = f.s.Update(context.Background(), Principal{Tenant: f.tenant, User: f.user}, "Lead", lead, map[string]any{"Title": "CEO"})
		}()
		wg.Wait()
		if converted != nil {
			t.Fatal(converted)
		}
		title, contactTitle := storedJSON(t, f, "leads", lead)["title"], storedJSON(t, f, "contacts", out.ContactID)["title"]
		if updated != nil {
			if !strings.Contains(updated.Error(), "CANNOT_UPDATE_CONVERTED_LEAD") || title != nil || contactTitle != nil {
				t.Fatal(updated, title, contactTitle)
			}
		} else if title != "CEO" || contactTitle != "CEO" {
			t.Fatal("the update was lost:", title, contactTitle)
		}
	}
}

// A failed conversion inside a larger transaction leaves that transaction
// usable and clean: the conversion has its own savepoint.
func TestConvertLeadUsesASavepoint(t *testing.T) {
	f := newWriteFixture(t)
	ctx := context.Background()
	long := leadData()
	long["Company"] = strings.Repeat("x", 121) // the opportunity step fails
	lead := mustCreate(t, f, f.user, "Lead", long)
	var later string
	if e := f.s.within(ctx, Principal{Tenant: f.tenant, User: f.user}, func(s *Store, p Principal) error {
		_, e := s.ConvertLead(ctx, p, records.LeadConvert{LeadID: lead, ConvertedStatus: "Qualified"}, convertNow)
		wantCode(t, "conversion", e, "STRING_TOO_LONG")
		later, e = s.Create(ctx, p, "Account", map[string]any{"Name": "Later"})
		return e
	}); e != nil {
		t.Fatal(e)
	}
	var names string
	if e := f.s.pool.QueryRow(ctx, "SELECT string_agg(name,',' ORDER BY name) FROM accounts WHERE tenant_id=$1 AND id<>$2", f.tenant, f.account).Scan(&names); e != nil || names != "Later" {
		t.Fatal("accounts after the failed conversion:", names, e)
	}
	if storedJSON(t, f, "accounts", later)["name"] != "Later" || storedJSON(t, f, "leads", lead)["is_converted"] != false {
		t.Fatal("wrong state after the failed conversion")
	}
}

// Access that ends while the conversion waits for a lock counts.
func TestConvertLeadRechecksAccessAfterLocking(t *testing.T) {
	for name, c := range map[string]struct {
		lock, change, code string
		account            bool
	}{
		"lead":    {"leads", "DELETE FROM sc_sharing.shares WHERE tenant_id=$1 AND record_id=$2", "NOT_FOUND", false},
		"account": {"accounts", "UPDATE accounts SET owner_id=(SELECT owner_id FROM leads WHERE tenant_id=$1) WHERE tenant_id=$1 AND id=$2", "INVALID_CROSS_REFERENCE_KEY", true},
		"deleted": {"accounts", "DELETE FROM accounts WHERE tenant_id=$1 AND id=$2", "INVALID_CROSS_REFERENCE_KEY", true},
	} {
		t.Run(name, func(t *testing.T) {
			f := newWriteFixture(t)
			ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
			defer cancel()
			owner, caller := sharingUser(t, f, "lead-owner", "Standard User"), sharingUser(t, f, "converter", "Standard User")
			privateDefaults(t, f)
			setOWD(t, f, "Lead", "None")
			lead := leadOwnedBy(t, f, owner)
			mustCreate(t, f, owner, "LeadShare", map[string]any{"LeadId": lead, "UserOrGroupId": caller, "LeadAccessLevel": "Edit"})
			in, locked := records.LeadConvert{LeadID: lead}, lead
			if c.account {
				in.AccountID = mustCreate(t, f, caller, "Account", map[string]any{"Name": "Mine"})
				locked = in.AccountID
			}
			tx, e := f.s.pool.Begin(ctx)
			if e != nil {
				t.Fatal(e)
			}
			defer tx.Rollback(context.Background())
			var blocker int
			if e = tx.QueryRow(ctx, "SELECT pg_backend_pid() FROM "+c.lock+" WHERE tenant_id=$1 AND id=$2 FOR UPDATE", f.tenant, locked).Scan(&blocker); e != nil {
				t.Fatal(e)
			}
			done := make(chan error, 1)
			go func() {
				_, e := convertAs(f, caller, in)
				done <- e
			}()
			for waiting := false; !waiting; {
				select {
				case e := <-done:
					t.Fatal("the conversion did not wait:", e)
				case <-time.After(10 * time.Millisecond):
				}
				if e = f.s.pool.QueryRow(ctx, "SELECT EXISTS(SELECT FROM pg_stat_activity WHERE $1=ANY(pg_blocking_pids(pid)))", blocker).Scan(&waiting); e != nil {
					t.Fatal(e)
				}
			}
			if _, e = tx.Exec(ctx, c.change, f.tenant, locked); e != nil {
				t.Fatal(e)
			}
			if e = tx.Commit(ctx); e != nil {
				t.Fatal(e)
			}
			wantCode(t, name, <-done, c.code)
			if storedJSON(t, f, "leads", lead)["is_converted"] != false {
				t.Fatal("converted without access")
			}
		})
	}
}

// A custom lookup may point to a lead. Its foreign key check takes KEY SHARE on
// the lead, and the writer of the lookup can hold the opportunity that the
// conversion needs next. So neither an update nor a conversion waits for it.
func TestLeadLocksLeaveForeignKeysAlone(t *testing.T) {
	f := newWriteFixture(t)
	ctx := context.Background()
	lead := mustCreate(t, f, f.user, "Lead", leadData())
	check, e := f.s.pool.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer check.Rollback(ctx)
	if _, e = check.Exec(ctx, "SELECT id FROM leads WHERE tenant_id=$1 AND id=$2 FOR KEY SHARE", f.tenant, lead); e != nil {
		t.Fatal(e)
	}
	for _, c := range []struct {
		what  string
		write func(*Store, Principal) error
	}{
		{"update", func(s *Store, p Principal) error {
			return s.recordTx(p).Update(ctx, "Lead", lead, map[string]any{"Title": "CEO"})
		}},
		{"conversion", func(s *Store, p Principal) error {
			_, e := s.recordTx(p).ConvertLead(ctx, records.LeadConvert{LeadID: lead, ConvertedStatus: "Qualified"}, convertNow)
			return e
		}},
	} {
		if e = as(t, f, f.user, func(s *Store, p Principal) error {
			if _, e := s.tx.Exec(ctx, "SET LOCAL lock_timeout='500ms'"); e != nil {
				return e
			}
			return c.write(s, p)
		}); e != nil {
			t.Errorf("the %s waited for a foreign key check: %v", c.what, e)
		}
	}
	if row := storedJSON(t, f, "leads", lead); row["title"] != "CEO" || row["is_converted"] != true {
		t.Error(row)
	}
}

// A caller who can't see a record is refused before the conversion waits for its
// lock, so the time of the answer says nothing about the record.
func TestConvertLeadDeniedBeforeLocking(t *testing.T) {
	f := newWriteFixture(t)
	ctx := context.Background()
	caller := sharingUser(t, f, "locked-out", "Standard User")
	setOWD(t, f, "Lead", "None")
	setOWD(t, f, "Contact", "ControlledByParent")
	setOWD(t, f, "Account", "None")
	hiddenLead := mustCreate(t, f, f.user, "Lead", leadData())
	hiddenAccount := mustCreate(t, f, f.user, "Account", map[string]any{"Name": "Hidden"})
	ownLead := mustCreate(t, f, caller, "Lead", leadData())
	lock, e := f.s.pool.Begin(ctx)
	if e != nil {
		t.Fatal(e)
	}
	defer lock.Rollback(ctx)
	for table, id := range map[string]string{"leads": hiddenLead, "accounts": hiddenAccount} {
		if _, e = lock.Exec(ctx, "SELECT id FROM "+table+" WHERE tenant_id=$1 AND id=$2 FOR UPDATE", f.tenant, id); e != nil {
			t.Fatal(e)
		}
	}
	for code, in := range map[string]records.LeadConvert{
		"NOT_FOUND":                   {LeadID: hiddenLead},
		"INVALID_CROSS_REFERENCE_KEY": {LeadID: ownLead, AccountID: hiddenAccount},
	} {
		in.ConvertedStatus = "Qualified"
		e = tryAs(t, f, caller, func(s *Store, p Principal) error {
			if _, e := s.tx.Exec(ctx, "SET LOCAL lock_timeout='500ms'"); e != nil {
				return e
			}
			_, e := s.recordTx(p).ConvertLead(ctx, in, convertNow)
			return e
		})
		wantCode(t, "refused without waiting", e, code)
	}
}
