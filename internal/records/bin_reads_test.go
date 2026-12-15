package records_test

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/files"
	"salescompel/internal/listviews"
	"salescompel/internal/metadata"
	"salescompel/internal/migration"
	"salescompel/internal/policy"
	"salescompel/internal/policy/policytest"
	"salescompel/internal/recentviews"
	"salescompel/internal/records"
	"salescompel/internal/reports"
	"salescompel/internal/search"
	"salescompel/internal/soql"
)

type readsTenant struct {
	t    *testing.T
	ctx  context.Context
	pool *pgxpool.Pool
	p    policy.Principal
}

func newReadsTenant(t *testing.T) *readsTenant {
	t.Helper()
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" || testing.Short() {
		t.Skip("TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err = migration.Up(ctx, pool); err != nil {
		t.Fatal(err)
	}
	tenant := fmt.Sprintf("reads-%d", time.Now().UnixNano())
	const user = "005000000000003AAA"
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	for _, sql := range []string{
		"INSERT INTO tenants(id) VALUES($1)",
		"INSERT INTO public.users(id,tenant_id,username,username_canonical,password_hash,role) VALUES($2,$1,$1||'@example.invalid',$1||'@example.invalid','','restricted')",
		`INSERT INTO sc_setup.users(id,tenant_id,username,username_canonical,last_name,alias,email,profile_id,time_zone_sid_key,locale_sid_key,language_locale_key,email_encoding_key)
		 SELECT $2,$1,$1||'@example.invalid',$1||'@example.invalid','User','user',$1||'@example.invalid',id,'America/Los_Angeles','en_US','en_US','UTF-8' FROM sc_setup.profiles WHERE tenant_id=$1 AND name='System Administrator'`,
	} {
		if sql == "INSERT INTO tenants(id) VALUES($1)" {
			if _, err = tx.Exec(ctx, sql, tenant); err != nil {
				t.Fatal(err)
			}
			if _, err = metadata.SeedTenant(ctx, tx, tenant); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if _, err = tx.Exec(ctx, sql, tenant, user); err != nil {
			t.Fatal(err)
		}
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, "DELETE FROM tenants WHERE id=$1", tenant) })
	return &readsTenant{t, ctx, pool, policy.Principal{Tenant: tenant, User: user, Perms: policytest.Admin()}}
}

// within runs fn in one committed request transaction.
func (r *readsTenant) within(fn func(tx pgx.Tx, rt *records.Tx, exec policy.ExecutionContext, snap metadata.Snapshot)) {
	r.t.Helper()
	exec, err := policy.ForAPI(r.p, "65.0")
	if err != nil {
		r.t.Fatal(err)
	}
	err = records.WithTenantTx(r.ctx, r.pool, exec, func(tx pgx.Tx) error {
		snap, e := metadata.Load(r.ctx, tx, r.p.Tenant)
		if e != nil {
			return e
		}
		rt := records.Bind(tx, exec, snap)
		exec.Principal.Catalog = &snap
		fn(tx, rt, exec, snap)
		return nil
	})
	if err != nil {
		r.t.Fatal(err)
	}
}

func (r *readsTenant) create(object string, data map[string]any) string {
	r.t.Helper()
	var id string
	r.within(func(_ pgx.Tx, rt *records.Tx, _ policy.ExecutionContext, _ metadata.Snapshot) {
		var err error
		if id, err = rt.Create(r.ctx, object, data); err != nil {
			r.t.Fatal(object, err)
		}
	})
	return id
}

func num(v string) json.Number { return json.Number(v) }

// target is one record to delete and the parent whose child subquery lists it.
type target struct {
	data                      func(token string) map[string]any
	make                      func(token string) string // a record not created directly
	parent, parentID, through string
}

// TestDeletedInvisible deletes one record of every deletable record object
// and checks that no read surface returns it.
func TestDeletedInvisible(t *testing.T) {
	r := newReadsTenant(t)
	standard := ""
	r.within(func(tx pgx.Tx, _ *records.Tx, _ policy.ExecutionContext, _ metadata.Snapshot) {
		if err := tx.QueryRow(r.ctx, "SELECT id FROM public.pricebooks WHERE tenant_id=$1 AND is_standard", r.p.Tenant).Scan(&standard); err != nil {
			t.Fatal(err)
		}
	})
	account := r.create("Account", map[string]any{"Name": "Parent"})
	campaign := r.create("Campaign", map[string]any{"Name": "Parent"})
	lead := r.create("Lead", map[string]any{"LastName": "Parent", "Company": "Co"})
	contact := r.create("Contact", map[string]any{"LastName": "Parent", "AccountId": account})
	opportunity := r.create("Opportunity", map[string]any{"Name": "Parent", "StageName": "Qualify", "CloseDate": "2030-12-31", "AccountId": account, "Pricebook2Id": standard})
	product := r.create("Product2", map[string]any{"Name": "Parent", "IsActive": true})
	entry := r.create("PricebookEntry", map[string]any{"Pricebook2Id": standard, "Product2Id": product, "UnitPrice": num("10"), "IsActive": true})
	book := r.create("Pricebook2", map[string]any{"Name": "Parent", "IsActive": true})
	quote := r.create("Quote", map[string]any{"Name": "Parent", "OpportunityId": opportunity, "Pricebook2Id": standard})
	targets := map[string]target{
		"Task": {data: func(s string) map[string]any { return map[string]any{"Subject": s, "WhatId": account} }, parent: "Account", parentID: account, through: "WhatId"},
		"Event": {data: func(s string) map[string]any {
			return map[string]any{"Subject": s, "WhoId": contact, "StartDateTime": "2030-12-31T10:00:00Z", "EndDateTime": "2030-12-31T11:00:00Z"}
		}, parent: "Contact", parentID: contact, through: "WhoId"},
		"Note":       {data: func(s string) map[string]any { return map[string]any{"Title": s, "ParentId": account} }, parent: "Account", parentID: account, through: "ParentId"},
		"Account":    {data: func(s string) map[string]any { return map[string]any{"Name": s} }},
		"Campaign":   {data: func(s string) map[string]any { return map[string]any{"Name": s} }},
		"Lead":       {data: func(s string) map[string]any { return map[string]any{"LastName": s, "Company": "Co"} }},
		"Product2":   {data: func(s string) map[string]any { return map[string]any{"Name": s} }},
		"Pricebook2": {data: func(s string) map[string]any { return map[string]any{"Name": s} }},
		"Contact":    {data: func(s string) map[string]any { return map[string]any{"LastName": s, "AccountId": account} }, parent: "Account", parentID: account, through: "AccountId"},
		"Opportunity": {data: func(s string) map[string]any {
			return map[string]any{"Name": s, "StageName": "Qualify", "CloseDate": "2030-12-31", "AccountId": account}
		}, parent: "Account", parentID: account, through: "AccountId"},
		"CampaignMember":         {data: func(string) map[string]any { return map[string]any{"CampaignId": campaign, "LeadId": lead} }, parent: "Campaign", parentID: campaign, through: "CampaignId"},
		"CampaignMemberStatus":   {data: func(s string) map[string]any { return map[string]any{"CampaignId": campaign, "Label": s} }, parent: "Campaign", parentID: campaign, through: "CampaignId"},
		"OpportunityContactRole": {data: func(string) map[string]any { return map[string]any{"OpportunityId": opportunity, "ContactId": contact} }, parent: "Opportunity", parentID: opportunity, through: "OpportunityId"},
		"OpportunityLineItem": {data: func(string) map[string]any {
			return map[string]any{"OpportunityId": opportunity, "PricebookEntryId": entry, "Quantity": num("1"), "UnitPrice": num("10")}
		}, parent: "Opportunity", parentID: opportunity, through: "OpportunityId"},
		"PricebookEntry": {data: func(string) map[string]any {
			return map[string]any{"Pricebook2Id": book, "Product2Id": product, "UnitPrice": num("9"), "IsActive": true}
		}, parent: "Pricebook2", parentID: book, through: "Pricebook2Id"},
		"Quote": {data: func(s string) map[string]any { return map[string]any{"Name": s, "OpportunityId": opportunity} }, parent: "Opportunity", parentID: opportunity, through: "OpportunityId"},
		"QuoteLineItem": {data: func(string) map[string]any {
			return map[string]any{"QuoteId": quote, "PricebookEntryId": entry, "Quantity": num("1"), "UnitPrice": num("10")}
		}, parent: "Quote", parentID: quote, through: "QuoteId"},
		// Plan 52: an email related to the account, and a recipient of another.
		"EmailMessage": {data: func(s string) map[string]any { return map[string]any{"Subject": s, "RelatedToId": account} }, parent: "Account", parentID: account, through: "RelatedToId"},
	}
	message := r.create("EmailMessage", map[string]any{"Subject": "Parent"})
	targets["EmailMessageRelation"] = target{data: func(string) map[string]any {
		return map[string]any{"EmailMessageId": message, "RelationType": "ToAddress", "RelationAddress": "to@example.com", "RelationId": contact}
	}, parent: "EmailMessage", parentID: message, through: "EmailMessageId"}
	// A custom object has the bin twin that the upgrade or createBinTable gave it.
	if _, err := metadata.CreateObject(r.ctx, r.pool, r.p.Tenant, metadata.ObjectInput{Name: "Probe__c", Label: "Probe", PluralLabel: "Probes"}); err != nil {
		t.Fatal(err)
	}
	targets["Probe__c"] = target{data: func(s string) map[string]any { return map[string]any{"Name": s} }}
	// Files (Plan 45): an attachment and a link on the account; a document
	// comes with its first version.
	records.SetBlobStore(files.NewPostgres(r.pool))
	t.Cleanup(func() { records.SetBlobStore(nil) })
	document := func(title string) string {
		version := r.create("ContentVersion", map[string]any{"Title": title, "PathOnClient": "f.txt", "VersionData": "Zg=="})
		var doc string
		r.within(func(tx pgx.Tx, _ *records.Tx, _ policy.ExecutionContext, _ metadata.Snapshot) {
			if err := tx.QueryRow(r.ctx, "SELECT content_document_id FROM public.content_versions WHERE tenant_id=$1 AND id=$2", r.p.Tenant, version).Scan(&doc); err != nil {
				t.Fatal(err)
			}
		})
		return doc
	}
	linked := document("Linked")
	targets["Attachment"] = target{data: func(s string) map[string]any { return map[string]any{"Name": s, "ParentId": account, "Body": "Zg=="} }, parent: "Account", parentID: account, through: "ParentId"}
	targets["ContentDocument"] = target{make: document}
	targets["ContentDocumentLink"] = target{data: func(string) map[string]any {
		return map[string]any{"ContentDocumentId": linked, "LinkedEntityId": account}
	},
		parent: "Account", parentID: account, through: "LinkedEntityId"}
	var snap metadata.Snapshot
	r.within(func(_ pgx.Tx, _ *records.Tx, _ policy.ExecutionContext, s metadata.Snapshot) { snap = s })
	for _, o := range snap.Objects {
		if !metadata.Recyclable(o) || !o.Deletable {
			continue
		}
		tc, ok := targets[o.Name]
		if !ok {
			t.Errorf("%s: no fixture; add one so its deleted rows are checked", o.Name)
			continue
		}
		t.Run(o.Name, func(t *testing.T) {
			token := "Gone" + strings.ToLower(o.Prefix) + fmt.Sprint(time.Now().UnixNano()%1e6)
			var id string
			if tc.make != nil {
				id = tc.make(token)
			} else {
				id = r.create(o.Name, tc.data(token))
			}
			r.within(func(tx pgx.Tx, rt *records.Tx, _ policy.ExecutionContext, _ metadata.Snapshot) {
				if err := recentviews.RecordViews(r.ctx, tx, r.p.Tenant, r.p.User, o.ID, []string{id}); err != nil {
					t.Fatal(err)
				}
			})
			before := r.surfaces(t, o, tc, id, token)
			r.within(func(_ pgx.Tx, rt *records.Tx, _ policy.ExecutionContext, _ metadata.Snapshot) {
				if err := rt.Delete(r.ctx, o.Name, id); err != nil {
					t.Fatal(err)
				}
			})
			after := r.surfaces(t, o, tc, id, token)
			for name, seen := range after {
				if seen {
					t.Errorf("deleted row is visible in %s", name)
				}
			}
			if !before["SOQL by id"] || !before["list view"] || !before["tabular report"] || !before["recent items"] {
				t.Errorf("checks did not see the live row: %v", before)
			}
			if o.Searchable && !before["SOSL"] {
				t.Errorf("SOSL did not see the live row")
			}
			if tc.parent != "" && !before["child subquery"] {
				t.Errorf("child subquery did not see the live row")
			}
		})
	}
}

// surfaces reports, per read surface, whether it returns id.
func (r *readsTenant) surfaces(t *testing.T, o metadata.Object, tc target, id, token string) map[string]bool {
	t.Helper()
	out := map[string]bool{}
	r.within(func(tx pgx.Tx, rt *records.Tx, exec policy.ExecutionContext, snap metadata.Snapshot) {
		query := func(text string, opt soql.Options) []map[string]any {
			res, err := rt.Query(r.ctx, text, opt)
			if err != nil {
				t.Fatal(text, err)
			}
			return res.Records
		}
		has := func(rows []map[string]any) bool {
			return slices.ContainsFunc(rows, func(row map[string]any) bool { return row["Id"] == id })
		}
		out["SOQL by id"] = has(query("SELECT Id FROM "+o.Name+" WHERE Id = '"+id+"'", soql.Options{}))
		out["SOQL IsDeleted = true"] = has(query("SELECT Id FROM "+o.Name+" WHERE IsDeleted = true", soql.Options{}))
		out["recent items"] = has(query("SELECT Id FROM "+o.Name, soql.Options{RestrictIDs: []string{id}}))
		view := listviews.View{Object: o.Name, FilterScope: "Everything", Columns: []string{"Id"}, SortField: "Id", SortDirection: "ASC"}
		text, err := listviews.Compile(o, view, r.p.User, nil)
		if err != nil {
			t.Fatal(err)
		}
		out["list view"] = has(query(text, soql.Options{}))
		report, err := reports.Run(r.ctx, tx, exec, snap, reports.Definition{Object: o.Name, Format: "Tabular", Columns: []string{"Id"}, Scope: "Everything", Groupings: []reports.Grouping{}, Measures: []reports.Measure{}}, reports.RunOptions{})
		if err != nil {
			t.Fatal("report", err)
		}
		out["tabular report"] = slices.ContainsFunc(report.Rows, func(row []any) bool { return slices.Contains(row, any(id)) })
		if o.Searchable {
			terms, err := search.ParseTerms(token)
			if err != nil {
				t.Fatal(err)
			}
			found, err := search.Execute(r.ctx, tx, exec, snap, search.Request{Terms: terms, Objects: []search.ObjectSearch{{Query: &soql.Query{From: soql.Name(o.Name),
				Select: []soql.SelectItem{&soql.FieldRef{Path: []string{"Id"}}}}}}})
			if err != nil {
				t.Fatal("search", err)
			}
			out["SOSL"] = has(found)
		}
		if tc.parent != "" {
			rel := ""
			for _, c := range snap.ChildRelationships(tc.parent) {
				if c.ChildSObject == o.Name && c.Field == tc.through {
					rel = c.RelationshipName
				}
			}
			rows := query("SELECT Id, (SELECT Id FROM "+rel+") FROM "+tc.parent+" WHERE Id = '"+tc.parentID+"'", soql.Options{})
			if len(rows) != 1 {
				t.Fatal("parent row", rows)
			}
			out["child subquery"] = strings.Contains(fmt.Sprint(rows[0][rel]), id)
		}
	})
	return out
}
