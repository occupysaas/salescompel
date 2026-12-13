package records

import (
	"context"
	"errors"
	"github.com/jackc/pgx/v5"
	"os"
	"salescompel/internal/contract"
	"salescompel/internal/files"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"salescompel/internal/recordid"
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
			owner, err := recordid.New("005")
			if err != nil {
				b.t.Fatal(err)
			}
			b.standardUser(owner, nil)
			assignment, err := recordid.New("0Pa")
			if err != nil {
				b.t.Fatal(err)
			}
			b.do(func(db database) {
				_, err := db.Exec(b.ctx, `INSERT INTO sc_setup.permission_set_assignments(id,tenant_id,assignee_id,permission_set_id)
 SELECT $3,u.tenant_id,u.id,p.permission_set_id FROM sc_setup.users u JOIN sc_setup.profiles p ON p.tenant_id=u.tenant_id AND p.id=u.profile_id WHERE u.tenant_id=$1 AND u.id=$2`, b.p.Tenant, owner, assignment)
				if err != nil {
					b.t.Fatal(err)
				}
			})
			account := b.create("Account", map[string]any{"Name": "Existing"})
			contact := b.create("Contact", map[string]any{"LastName": "Existing", "AccountId": account})
			existing := b.create("Lead", map[string]any{"Company": "Existing", "LastName": "Test", "LeadSource": "Partner"})
			id := b.create("Lead", map[string]any{"Company": "Convert", "LastName": "Test"})
			for _, object := range []string{"Lead", "Account", "Contact", "Opportunity", "OpportunityContactRole"} {
				b.installRule(object, "Reject", "1=1", true, false)
			}
			if e := b.binTx(b.p, func(tx *Tx) error {
				tx.execution = policy.ExecutionContext{Principal: b.p, APIVersion: "65.0", SharingMode: "tenant", PrivilegeMode: "user"}
				_, e := tx.ConvertLead(b.ctx, ConvertRequest{LeadID: existing, ConvertedStatus: "Qualified", AccountID: account, ContactID: contact, OverwriteLeadSource: true})
				if e != nil {
					return e
				}
				_, e = tx.ConvertLead(b.ctx, ConvertRequest{LeadID: id, ConvertedStatus: "Qualified", OwnerID: owner})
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
			contact := b.create("Contact", map[string]any{"LastName": "Member"})
			b.create("CampaignMember", map[string]any{"CampaignId": id, "ContactId": contact})
			if got := b.text("SELECT number_of_contacts::text FROM public.campaigns WHERE tenant_id=$1 AND id=$2", id); got != "1" {
				b.t.Fatal(got)
			}
		}},
		{"file document and links", func(b *binDB) {
			SetBlobStore(files.NewPostgres(b.pool))
			b.t.Cleanup(func() { SetBlobStore(nil) })
			account := b.create("Account", map[string]any{"Name": "Publish"})
			for _, obj := range []string{"ContentDocument", "ContentDocumentLink"} {
				b.installRule(obj, "Reject", "1=1", true, false)
			}
			version := b.create("ContentVersion", map[string]any{"PathOnClient": "a.txt", "VersionData": b64("file"), "FirstPublishLocationId": account})
			doc := b.version(version)["ContentDocumentId"]
			if got := b.count("SELECT count(*) FROM public.content_document_links WHERE tenant_id=$1 AND content_document_id=$2", doc); got != 2 {
				b.t.Fatal(got)
			}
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
			// The rule is stored with the deferred setup-object problem (G62-22).
			b.installRule("Group", "Reject", "1=1", true, true)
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

func TestRuleHookValueTypes(t *testing.T) {
	b := ruleFixture(t)
	SetBlobStore(files.NewPostgres(b.pool))
	t.Cleanup(func() { SetBlobStore(nil) })
	campaign := b.create("Campaign", map[string]any{"Name": "Types"})
	contact := b.create("Contact", map[string]any{"LastName": "Types"})
	for _, tc := range []struct {
		object, formula string
		create, update  map[string]any
	}{
		{"Task", "1=0", map[string]any{"Subject": "Task", "WhoId": contact}, map[string]any{"Subject": "Changed"}},
		{"Event", "WhatCount < 0", map[string]any{"Subject": "Event", "StartDateTime": "2030-01-01T10:00:00Z", "EndDateTime": "2030-01-01T11:00:00Z"}, map[string]any{"Subject": "Changed"}},
		{"CampaignMember", "AND(ISBLANK(FirstRespondedDate),1=0)", map[string]any{"CampaignId": campaign, "ContactId": contact}, map[string]any{"Status": "Responded"}},
		{"CampaignMemberStatus", "SortOrder < 0", map[string]any{"CampaignId": campaign, "Label": "New"}, map[string]any{"Label": "Changed"}},
		{"Attachment", "BodyLength < 0", map[string]any{"Name": "a.txt", "ParentId": contact, "Body": b64("body")}, map[string]any{"Body": b64("changed")}},
		{"ContentVersion", "ContentSize < 0", map[string]any{"PathOnClient": "a.txt", "VersionData": b64("body")}, map[string]any{"Title": "Changed"}},
	} {
		t.Run(tc.object, func(t *testing.T) {
			fixture := *b
			fixture.t = t
			fixture.installRule(tc.object, "Allow", tc.formula, true, false)
			id := fixture.create(tc.object, tc.create)
			fixture.update(tc.object, id, tc.update)
		})
	}
	b.installRule("Task", "Refuse", "WhoCount = 1", true, false)
	ruleFailure(t, b.attempt(func(db database) error {
		_, err := create(b.ctx, db, b.p, "Task", map[string]any{"Subject": "Refuse", "WhoId": contact})
		return err
	}))
}
