package records

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"os"
	"salescompel/internal/contract"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"salescompel/internal/validation"
	"testing"
)

func ruleFixture(t *testing.T) *binDB {
	t.Helper()
	if os.Getenv("TEST_DATABASE_URL") == "" {
		t.Skip("TEST_DATABASE_URL unset")
	}
	ctx, pool, p := auditTenant(t)
	return &binDB{t, ctx, pool, p}
}
func (b *binDB) installRule(object, name, formula string, active, refused bool) {
	b.t.Helper()
	e := metadata.OwnerTx(b.ctx, b.pool, b.p.Tenant, func(tx pgx.Tx) error {
		probs, e := validation.Save(b.ctx, tx, b.p.Catalog, b.p.Tenant, b.p.User, validation.Rule{Object: object, Name: name, Formula: formula, Message: "refused", Active: active})
		if (len(probs) > 0) != refused {
			b.t.Fatal(probs)
		}
		return e
	})
	if e != nil {
		b.t.Fatal(e)
	}
	b.do(func(db database) {
		snap, e := metadata.Load(b.ctx, db.(pgx.Tx), b.p.Tenant)
		if e != nil {
			b.t.Fatal(e)
		}
		b.p.Catalog = &snap
	})
}
func ruleFailure(t *testing.T, e error) *contract.APIError {
	t.Helper()
	var api *contract.APIError
	if !errors.As(e, &api) || api.Code != "FIELD_CUSTOM_VALIDATION_EXCEPTION" {
		t.Fatalf("expected validation refusal, got %v", e)
	}
	return api
}
func TestPlainPathObjectEnforced(t *testing.T) {
	b := ruleFixture(t)
	b.installRule("Account", "Bad", "ISNEW()", true, false)
	ruleFailure(t, b.attempt(func(db database) error {
		_, e := create(b.ctx, db, b.p, "Account", map[string]any{"Name": "Bad"})
		return e
	}))
}
func TestRuleRunsOnMergedRow(t *testing.T) {
	b := ruleFixture(t)
	id := b.create("Account", map[string]any{"Name": "Kept"})
	b.installRule("Account", "Merged", `AND(Name = "Kept", ISCHANGED(Phone))`, true, false)
	ruleFailure(t, b.attempt(func(db database) error { return update(b.ctx, db, b.p, "Account", id, map[string]any{"Phone": "555"}) }))
}
func TestInactiveAndRefusedRulesIgnored(t *testing.T) {
	b := ruleFixture(t)
	b.installRule("Account", "Inactive", "ISNEW()", false, false)
	b.installRule("Account", "Invalid", "Missing__c = 0", true, true)
	b.create("Account", map[string]any{"Name": "Allowed"})
}
func TestRuleRuntimeErrorKeepsTx(t *testing.T) {
	b := ruleFixture(t)
	b.installRule("Account", "Runtime", "1/0 > 0", true, false)
	b.do(func(db database) {
		_, e := create(b.ctx, db, b.p, "Account", map[string]any{"Name": "Runtime"})
		api := ruleFailure(t, e)
		if api.Message != `Validation Formula "Runtime" Invalid (Error evaluating formula)` {
			t.Fatal(api)
		}
		var n int
		if e = db.QueryRow(b.ctx, "SELECT 1").Scan(&n); e != nil {
			t.Fatal(e)
		}
	})
}
func TestLoadSkipsRulesUnlessAsked(t *testing.T) {
	b := ruleFixture(t)
	b.installRule("Account", "Reject", "ISNEW()", true, false)
	p := b.loader()
	b.mustCreateAs(p, "Account", map[string]any{"Name": "Load"})
	p.LoadValidationRules = true
	ruleFailure(t, b.attempt(func(db database) error {
		_, e := create(b.ctx, db, p, "Account", map[string]any{"Name": "Load"})
		return e
	}))
}
func TestSystemWritesExempt(t *testing.T) {
	for _, tc := range []struct {
		name string
		run  func(*binDB)
	}{
		{"lead conversion", func(b *binDB) {
			sys := b.p.Perms.System()
			sys.ConvertLeads = true
			b.p.Perms = policy.Union(policy.PermissionSet{System: sys})
			id := b.create("Lead", map[string]any{"Company": "Convert", "LastName": "Test"})
			for _, object := range []string{"Lead", "Account", "Contact", "Opportunity"} {
				b.installRule(object, "Reject", "1=1", true, false)
			}
			if e := b.binTx(b.p, func(tx *Tx) error {
				tx.execution = policy.ExecutionContext{Principal: b.p, APIVersion: "65.0", SharingMode: "tenant", PrivilegeMode: "user"}
				_, e := tx.ConvertLead(b.ctx, ConvertRequest{LeadID: id, ConvertedStatus: "Qualified"})
				return e
			}); e != nil {
				b.t.Fatal(e)
			}
		}},
		{"quote sync and mirror", func(b *binDB) {
			opp, entry := pricedOpportunity(b, "0")
			quote := b.create("Quote", map[string]any{"Name": "Sync", "OpportunityId": opp, "Pricebook2Id": b.standardBook()})
			line := b.create("QuoteLineItem", with(numbers("Quantity", "1", "UnitPrice", "100"), "QuoteId", quote, "PricebookEntryId", entry))
			b.installRule("OpportunityLineItem", "Reject", "1=1", true, false)
			b.update("Opportunity", opp, map[string]any{"SyncedQuoteId": quote})
			b.installRule("Opportunity", "Reject", "1=1", true, false)
			b.update("QuoteLineItem", line, numbers("Quantity", "2"))
			if got := b.text("SELECT amount::text FROM public.opportunities WHERE tenant_id=$1 AND id=$2", opp); got != "200.00" {
				b.t.Fatal(got)
			}
		}},
		{"campaign totals", func(b *binDB) {
			id := b.create("Campaign", map[string]any{"Name": "Totals"})
			b.installRule("Campaign", "Reject", "1=1", true, false)
			b.do(func(db database) {
				if e := recountCampaigns(b.ctx, db, b.p, id); e != nil {
					b.t.Fatal(e)
				}
			})
		}},
		{"undelete", func(b *binDB) {
			id := b.create("Account", map[string]any{"Name": "Restore"})
			b.mustRemove("Account", id)
			b.installRule("Account", "Reject", "1=1", true, false)
			if r := b.undelete(id)[0]; !r.Success {
				b.t.Fatal(r)
			}
		}},
		{"setup", func(b *binDB) {
			b.installRule("Group", "Reject", "1=1", true, false)
			id := b.create("Group", map[string]any{"Name": "Exempt", "DeveloperName": "Exempt", "Type": "Regular"})
			b.update("Group", id, map[string]any{"Name": "Updated"})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) { tc.run(ruleFixture(t)) })
	}
}

type ruleCountingDB struct {
	database
	queries int
}

func (d *ruleCountingDB) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	d.queries++
	return d.database.Query(ctx, sql, args...)
}
func TestRuleQueryCount(t *testing.T) {
	b := ruleFixture(t)
	check := func(want int) {
		t.Helper()
		b.do(func(db database) {
			counted := &ruleCountingDB{database: db}
			e := enforceWrite(b.ctx, counted, b.p, b.object("Account"), "", nil, map[string]any{"Name": "Allowed"}, nil)
			if e != nil || counted.queries != want {
				t.Fatalf("%d queries, want %d: %v", counted.queries, want, e)
			}
		})
	}
	check(0)
	b.installRule("Account", "First", `Name = "Bad"`, true, false)
	b.installRule("Account", "Second", `Name = "Worse"`, true, false)
	check(2)
	check(2)
}

func TestRuleSeesBeforeHookValues(t *testing.T) {
	b := ruleFixture(t)
	b.installRule("Opportunity", "Won", "AND(IsWon, Probability = 1)", true, false)
	ruleFailure(t, b.attempt(func(db database) error {
		_, e := create(b.ctx, db, b.p, "Opportunity", map[string]any{"Name": "Won", "StageName": "Closed Won", "CloseDate": "2030-12-31"})
		return e
	}))
	id := b.create("Opportunity", map[string]any{"Name": "Open", "StageName": "Qualify", "CloseDate": "2030-12-31"})
	ruleFailure(t, b.attempt(func(db database) error {
		return update(b.ctx, db, b.p, "Opportunity", id, map[string]any{"StageName": "Closed Won"})
	}))
}
