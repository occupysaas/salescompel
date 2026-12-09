package migration

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgconn"
	"salescompel/internal/recordid"
)

func TestMigrationOpportunityStageIDs(t *testing.T) {
	p := opportunityUpgrade(t, nil)
	rows, e := p.Query(context.Background(), "SELECT id FROM sc_setup.opportunity_stages")
	if e != nil {
		t.Fatal(e)
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if e = rows.Scan(&id); e != nil {
			t.Fatal(e)
		}
		if _, e = recordid.Normalize("01J", id); e != nil {
			t.Fatalf("stage ID %s: %v", id, e)
		}
	}
	if e = rows.Err(); e != nil {
		t.Fatal(e)
	}
}

func TestMigrationOpportunityForeignKeys(t *testing.T) {
	p := opportunityUpgrade(t, nil)
	ctx := context.Background()
	for _, sql := range []string{
		"INSERT INTO accounts(tenant_id,id,name) VALUES('opp-old','001000000000001AAA','Account')",
		"INSERT INTO contacts(tenant_id,id,last_name) VALUES('opp-old','003000000000001AAA','Buyer')",
		"INSERT INTO opportunities(tenant_id,id,name,account_id,close_date,stage_name) VALUES('opp-old','006000000000001AAA','Deal','001000000000001AAA','2027-01-01','Qualify')",
		"INSERT INTO opportunity_contact_roles(tenant_id,id,opportunity_id,contact_id) VALUES('opp-old','00K000000000001AAA','006000000000001AAA','003000000000001AAA')",
		"INSERT INTO opportunity_history(tenant_id,id,opportunity_id,stage_name,close_date) VALUES('opp-old','008000000000001AAA','006000000000001AAA','Qualify','2027-01-01')",
	} {
		if _, e := p.Exec(ctx, sql); e != nil {
			t.Fatal(e)
		}
	}
	var pe *pgconn.PgError
	// Contact.AccountId and Opportunity.AccountId cascade since Plan 30.
	func() {
		tx, e := p.Begin(ctx)
		if e != nil {
			t.Fatal(e)
		}
		defer tx.Rollback(ctx)
		if _, e = tx.Exec(ctx, "DELETE FROM accounts WHERE tenant_id='opp-old'"); e != nil {
			t.Fatalf("account cascade: %v", e)
		}
		var left int
		if e = tx.QueryRow(ctx, "SELECT (SELECT count(*) FROM opportunities WHERE tenant_id='opp-old')+(SELECT count(*) FROM opportunity_contact_roles WHERE tenant_id='opp-old')+(SELECT count(*) FROM opportunity_history WHERE tenant_id='opp-old')").Scan(&left); e != nil || left != 0 {
			t.Fatalf("account cascade left %d rows: %v", left, e)
		}
	}()
	var e error
	_, e = p.Exec(ctx, "INSERT INTO opportunities(tenant_id,id,name,account_id,close_date,stage_name) VALUES('opp-other','006000000000002AAA','Other deal','001000000000001AAA','2027-01-01','Qualify')")
	if !errors.As(e, &pe) || pe.Code != "23503" {
		t.Fatalf("cross-tenant FK: %v", e)
	}
	for _, parent := range []string{"contacts", "opportunities"} {
		tx, e := p.Begin(ctx)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = tx.Exec(ctx, "DELETE FROM "+parent+" WHERE tenant_id='opp-old'"); e != nil {
			t.Fatal(e)
		}
		var roles, history int
		e = tx.QueryRow(ctx, "SELECT (SELECT count(*) FROM opportunity_contact_roles),(SELECT count(*) FROM opportunity_history)").Scan(&roles, &history)
		wantHistory := 1
		if parent == "opportunities" {
			wantHistory = 0
		}
		if e != nil || roles != 0 || history != wantHistory {
			t.Fatal(parent, roles, history, e)
		}
		if e = tx.Rollback(ctx); e != nil {
			t.Fatal(e)
		}
	}
	// The database rejects history updates/deletes and all writes to stage rows,
	// using the real runtime login, even with a matching tenant context.
	runtime := recordsPool(t, p)
	for _, sql := range []string{"UPDATE opportunity_history SET amount=1", "DELETE FROM opportunity_history", "UPDATE sc_setup.opportunity_stages SET is_active=false", "DELETE FROM sc_setup.opportunity_stages"} {
		tx, e := runtime.Begin(ctx)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id','opp-old',true)"); e != nil {
			t.Fatal(e)
		}
		_, e = tx.Exec(ctx, sql)
		if !errors.As(e, &pe) || pe.Code != "42501" {
			t.Fatalf("%s: %v", sql, e)
		}
		if e = tx.Rollback(ctx); e != nil {
			t.Fatal(e)
		}
	}
}

func TestMigrationOpportunityTenantCascade(t *testing.T) {
	p := opportunityUpgrade(t, nil)
	ctx := context.Background()
	for _, sql := range []string{
		"INSERT INTO public.users(id,tenant_id,username,username_canonical,password_hash,role) VALUES('005000000000001AAA','opp-old','actor','actor','unused','admin')",
		"INSERT INTO sc_setup.users(id,tenant_id,username,username_canonical,last_name,alias,email,profile_id,time_zone_sid_key,locale_sid_key,language_locale_key,email_encoding_key) SELECT '005000000000001AAA','opp-old','actor','actor','Actor','actor','actor@example.com',id,'America/Los_Angeles','en_US','en_US','UTF-8' FROM sc_setup.profiles WHERE tenant_id='opp-old' AND name='System Administrator'",
		"INSERT INTO opportunities(tenant_id,id,name,close_date,stage_name) VALUES('opp-old','006000000000001AAA','Deal','2027-01-01','Qualify')",
		"INSERT INTO opportunity_history(tenant_id,id,opportunity_id,stage_name,close_date,created_by_id) VALUES('opp-old','008000000000001AAA','006000000000001AAA','Qualify','2027-01-01','005000000000001AAA')",
		"DELETE FROM tenants WHERE id='opp-old'",
	} {
		if _, e := p.Exec(ctx, sql); e != nil {
			t.Fatal(sql, e)
		}
	}
	var n int
	if e := p.QueryRow(ctx, "SELECT count(*) FROM opportunity_history WHERE tenant_id='opp-old'").Scan(&n); e != nil || n != 0 {
		t.Fatal(n, e)
	}
}
