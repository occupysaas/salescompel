package records

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"salescompel/internal/metadata"
	"salescompel/internal/migration"
	"salescompel/internal/policy/policytest"
)

const testAuditUser = "005000000000001AAA"

// auditTenant seeds a tenant that outlives the test's transactions (they
// commit, so that each has its own transaction time) and removes it after.
func auditTenant(t *testing.T) (context.Context, *pgxpool.Pool, Principal) {
	t.Helper()
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err = migration.Up(ctx, pool); err != nil {
		t.Fatal(err)
	}
	tenant := fmt.Sprintf("audit-%d", time.Now().UnixNano())
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// A failed setup step calls t.Fatal, which runs the pool.Close cleanup
	// below; without the rollback, Close waits forever for the transaction's
	// connection. It does nothing after a successful Commit.
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "INSERT INTO tenants(id) VALUES($1)", tenant); err != nil {
		t.Fatal(err)
	}
	if _, err = metadata.SeedTenant(ctx, tx, tenant); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(ctx, "INSERT INTO public.users(id,tenant_id,username,username_canonical,password_hash,role) VALUES($1,$2,$3,$3,'','restricted')", testAuditUser, tenant, tenant+"@example.invalid"); err != nil {
		t.Fatal(err)
	}
	if _, err = tx.Exec(ctx, `INSERT INTO sc_setup.users(id,tenant_id,username,username_canonical,last_name,alias,email,profile_id,time_zone_sid_key,locale_sid_key,language_locale_key,email_encoding_key)
		SELECT $1,$2,$3,$3,'User','user',$3,id,'America/Los_Angeles','en_US','en_US','UTF-8' FROM sc_setup.profiles WHERE tenant_id=$2 AND name='System Administrator'`,
		testAuditUser, tenant, tenant+"@example.invalid"); err != nil {
		t.Fatal(err)
	}
	catalog, err := metadata.Load(ctx, tx, tenant)
	if err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, "DELETE FROM tenants WHERE id=$1", tenant) })
	return ctx, pool, Principal{Tenant: tenant, User: testAuditUser, Catalog: &catalog, Perms: policytest.Admin()}
}

// inTx runs fn in its own committed transaction, as the tenant.
func inTx(t *testing.T, ctx context.Context, pool *pgxpool.Pool, p Principal, fn func(db database)) {
	t.Helper()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "SELECT set_config('salescompel.tenant_id',$1,true)", p.Tenant); err != nil {
		t.Fatal(err)
	}
	fn(tx)
	if err = tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
}

type auditRow struct {
	created, modified, stamp time.Time
	createdBy, modifiedBy    string
	deleted                  bool
}

func readAudit(t *testing.T, ctx context.Context, pool *pgxpool.Pool, p Principal, table, id string) (r auditRow) {
	t.Helper()
	inTx(t, ctx, pool, p, func(db database) {
		err := db.QueryRow(ctx, "SELECT created_date,last_modified_date,system_modstamp,created_by_id,last_modified_by_id,is_deleted FROM "+table+" WHERE tenant_id=$1 AND id=$2", p.Tenant, id).
			Scan(&r.created, &r.modified, &r.stamp, &r.createdBy, &r.modifiedBy, &r.deleted)
		if err != nil {
			t.Fatal(err)
		}
	})
	return r
}

func TestAuditOnCreate(t *testing.T) {
	ctx, pool, p := auditTenant(t)
	var id string
	inTx(t, ctx, pool, p, func(db database) {
		var err error
		if id, err = create(ctx, db, p, "Account", map[string]any{"Name": "Audit"}); err != nil {
			t.Fatal(err)
		}
	})
	r := readAudit(t, ctx, pool, p, "public.accounts", id)
	if r.createdBy != testAuditUser || r.modifiedBy != testAuditUser || r.deleted {
		t.Fatal(r)
	}
	if !r.created.Equal(r.modified) || !r.created.Equal(r.stamp) {
		t.Fatal("the three timestamps differ on create", r)
	}
}

func TestAuditOnUpdate(t *testing.T) {
	ctx, pool, p := auditTenant(t)
	var id string
	inTx(t, ctx, pool, p, func(db database) {
		var err error
		if id, err = create(ctx, db, p, "Account", map[string]any{"Name": "Audit"}); err != nil {
			t.Fatal(err)
		}
	})
	before := readAudit(t, ctx, pool, p, "public.accounts", id)
	editor := p
	editor.User = "005000000000002AAA"
	inTx(t, ctx, pool, editor, func(db database) {
		if err := update(ctx, db, editor, "Account", id, map[string]any{"Name": "Audit 2"}); err != nil {
			t.Fatal(err)
		}
	})
	after := readAudit(t, ctx, pool, p, "public.accounts", id)
	if !after.created.Equal(before.created) || after.createdBy != testAuditUser {
		t.Fatal("create values moved", before, after)
	}
	if after.modifiedBy != editor.User || !after.modified.After(before.modified) || !after.stamp.After(before.stamp) || !after.modified.Equal(after.stamp) {
		t.Fatal(before, after)
	}
}

func TestAuditNotWritable(t *testing.T) {
	ctx, pool, p := auditTenant(t)
	var id string
	inTx(t, ctx, pool, p, func(db database) {
		var err error
		if id, err = create(ctx, db, p, "Account", map[string]any{"Name": "Audit"}); err != nil {
			t.Fatal(err)
		}
	})
	values := map[string]any{"CreatedDate": "2020-01-01T00:00:00.000+0000", "CreatedById": testAuditUser, "LastModifiedDate": "2020-01-01T00:00:00.000+0000",
		"LastModifiedById": testAuditUser, "SystemModstamp": "2020-01-01T00:00:00.000+0000", "IsDeleted": true}
	const tail = ". Please check the security settings of this field and verify that it is read/write for your profile or permission set."
	inTx(t, ctx, pool, p, func(db database) {
		for name, v := range values {
			for _, op := range []string{"create", "update"} {
				var err error
				if op == "create" {
					_, err = create(ctx, db, p, "Account", map[string]any{"Name": "X", name: v})
				} else {
					err = update(ctx, db, p, "Account", id, map[string]any{name: v})
				}
				api := apiError(t, err)
				if api.Status != 400 || api.Code != "INVALID_FIELD_FOR_INSERT_UPDATE" || api.Message != "Unable to create/update fields: "+name+tail || len(api.Fields) != 1 || api.Fields[0] != name {
					t.Fatal(op, name, api)
				}
			}
		}
		// Several fields are named together, in the shape of the observed body.
		raw, err := os.ReadFile("../platform/testdata/lifecycle/audit-field-not-writable.json")
		if err != nil {
			t.Fatal(err)
		}
		var want []struct {
			Message, ErrorCode string
			Fields             []string
		}
		if err = json.Unmarshal(raw, &want); err != nil {
			t.Fatal(err)
		}
		_, err = create(ctx, db, p, "Account", map[string]any{"Name": "X", "LastModifiedDate": "2020", "CreatedDate": "2020"})
		api := apiError(t, err)
		if api.Message != want[0].Message || api.Code != want[0].ErrorCode || fmt.Sprint(api.Fields) != fmt.Sprint(want[0].Fields) {
			t.Fatal(api)
		}
	})
}

func TestAuditOnSystemWrite(t *testing.T) {
	ctx, pool, p := auditTenant(t)
	var campaign, lead string
	inTx(t, ctx, pool, p, func(db database) {
		var err error
		if campaign, err = create(ctx, db, p, "Campaign", map[string]any{"Name": "Audit"}); err != nil {
			t.Fatal(err)
		}
		if lead, err = create(ctx, db, p, "Lead", map[string]any{"LastName": "Turner", "Company": "Example"}); err != nil {
			t.Fatal(err)
		}
	})
	before := readAudit(t, ctx, pool, p, "public.campaigns", campaign)
	// A member row arrives and the campaign totals are recounted, as the
	// campaign member hooks do; a touch then moves the stamp again.
	inTx(t, ctx, pool, p, func(db database) {
		if _, err := db.Exec(ctx, "INSERT INTO public.campaign_members(tenant_id,id,campaign_id,lead_id) VALUES($1,'00v000000000001AAA',$2,$3)", p.Tenant, campaign, lead); err != nil {
			t.Fatal(err)
		}
		if err := recountCampaigns(ctx, db, p, campaign); err != nil {
			t.Fatal(err)
		}
	})
	after := readAudit(t, ctx, pool, p, "public.campaigns", campaign)
	if !after.stamp.After(before.stamp) {
		t.Fatal("SystemModstamp did not move", before, after)
	}
	if !after.modified.Equal(before.modified) || after.modifiedBy != before.modifiedBy {
		t.Fatal("a system write moved the last-modified pair", before, after)
	}
	again := readAudit(t, ctx, pool, p, "public.campaigns", campaign)
	inTx(t, ctx, pool, p, func(db database) {
		if err := touchRows(ctx, db, p, "Campaign", []string{campaign}); err != nil {
			t.Fatal(err)
		}
	})
	last := readAudit(t, ctx, pool, p, "public.campaigns", campaign)
	if !last.stamp.After(again.stamp) || !last.modified.Equal(before.modified) || last.modifiedBy != before.modifiedBy {
		t.Fatal(again, last)
	}
}
