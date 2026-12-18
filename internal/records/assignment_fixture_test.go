package records

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/assignment"
	"salescompel/internal/metadata"
	"salescompel/internal/policy/policytest"
	"salescompel/internal/recordid"
)

// Assignment rule fixtures (Plan 76). Users are synthetic.

var activeRule = AutoAssign{Mode: AutoAssignActive}

// leadUsername is the username profileUser gives id.
func leadUsername(id string) string { return strings.ToLower(id) + "@example.invalid" }

// leadUser adds an active Standard User with the profile's permission set
// assigned, so policy.LoadPermissions gives Lead read (checkOwner).
func (b *binDB) leadUser(id string) {
	b.t.Helper()
	b.profileUser(id, "Standard User", true)
	b.do(func(db database) {
		grant, err := recordid.New("0Pa")
		if err != nil {
			b.t.Fatal(err)
		}
		if _, err = db.Exec(b.ctx, `INSERT INTO sc_setup.permission_set_assignments(id,tenant_id,assignee_id,permission_set_id)
 SELECT $3,u.tenant_id,u.id,p.permission_set_id FROM sc_setup.users u JOIN sc_setup.profiles p ON p.tenant_id=u.tenant_id AND p.id=u.profile_id
 WHERE u.tenant_id=$1 AND u.id=$2`, b.p.Tenant, id, grant); err != nil {
			b.t.Fatal(err)
		}
		if err = RebuildSharing(b.ctx, db, b.p.Tenant); err != nil {
			b.t.Fatal(err)
		}
	})
}

// installAssignment makes rules the tenant's Lead rules, activates the one
// named active ("" activates none), reloads the catalog and returns each
// rule's ID by name.
func (b *binDB) installAssignment(rules []assignment.Rule, active string) map[string]string {
	b.t.Helper()
	for i := range rules {
		rules[i].Position = i
	}
	ids := map[string]string{}
	err := metadata.OwnerTx(b.ctx, b.pool, b.p.Tenant, func(tx pgx.Tx) error {
		stored, err := assignment.Replace(b.ctx, tx, "Lead", rules, b.p.User)
		if err != nil {
			return err
		}
		for _, r := range stored {
			ids[r.Name] = r.ID
		}
		if active == "" {
			return nil
		}
		id, ok := ids[active]
		if !ok {
			return fmt.Errorf("no rule %q to activate", active)
		}
		return assignment.SetActive(b.ctx, tx, id, true)
	})
	if err != nil {
		b.t.Fatal(err)
	}
	b.do(func(db database) {
		snap, err := metadata.Load(b.ctx, db.(pgx.Tx), b.p.Tenant)
		if err != nil {
			b.t.Fatal(err)
		}
		b.p.Catalog = &snap
	})
	return ids
}

// leadRule is a Lead rule with its entries numbered in order.
func leadRule(name string, entries ...assignment.Entry) assignment.Rule {
	for i := range entries {
		entries[i].Order = i + 1
	}
	return assignment.Rule{Object: "Lead", Name: name, Entries: entries}
}

// toUser is an entry assigning to user; without criteria it is a catch-all.
func toUser(user string, criteria ...assignment.Criterion) assignment.Entry {
	return assignment.Entry{AssignedTo: user, AssignedToType: "User", Criteria: criteria}
}

func item(field, op, value string) assignment.Criterion {
	return assignment.Criterion{Field: field, Operation: op, Value: value}
}

// newLead is the body of a Lead create.
func newLead(company string, pairs ...any) map[string]any {
	return with(map[string]any{"LastName": "Assign", "Company": company}, pairs...)
}

// assignCreate creates a Lead as p with the choice; a failure rolls back.
func (b *binDB) assignCreate(p Principal, choice AutoAssign, data map[string]any) (string, error) {
	b.t.Helper()
	var id string
	err := b.attempt(func(db database) error {
		var err error
		id, err = create(WithAutoAssign(b.ctx, choice), db, p, "Lead", data)
		return err
	})
	return id, err
}

func (b *binDB) mustAssignCreate(p Principal, choice AutoAssign, data map[string]any) string {
	b.t.Helper()
	id, err := b.assignCreate(p, choice, data)
	if err != nil {
		b.t.Fatal("create Lead:", err)
	}
	return id
}

// assignUpdate updates a Lead as p with the choice; a failure rolls back.
func (b *binDB) assignUpdate(p Principal, choice AutoAssign, id string, data map[string]any) error {
	b.t.Helper()
	return b.attempt(func(db database) error {
		return update(WithAutoAssign(b.ctx, choice), db, p, "Lead", id, data)
	})
}

func (b *binDB) mustAssignUpdate(p Principal, choice AutoAssign, id string, data map[string]any) {
	b.t.Helper()
	if err := b.assignUpdate(p, choice, id, data); err != nil {
		b.t.Fatal("update Lead:", err)
	}
}

func (b *binDB) leadOwner(id string) string {
	b.t.Helper()
	return b.text("SELECT coalesce(owner_id,'') FROM public.leads WHERE tenant_id=$1 AND id=$2", id)
}

func (b *binDB) leadCount() int {
	b.t.Helper()
	return b.count("SELECT count(*) FROM public.leads WHERE tenant_id=$1")
}

// wantOwner fails unless Lead id is owned by want (both 18 characters).
func (b *binDB) wantOwner(id, want, what string) {
	b.t.Helper()
	if got := b.leadOwner(id); got != want {
		b.t.Fatalf("%s: owner %s, want %s", what, got, want)
	}
}

func wantInvalidRule(t *testing.T, err error) {
	t.Helper()
	api := apiError(t, err)
	if api.Status != 400 || api.Code != "INVALID_CROSS_REFERENCE_KEY" || api.Message != "Invalid assignment rule ID" {
		t.Fatalf("got %d %s %q, want 400 INVALID_CROSS_REFERENCE_KEY \"Invalid assignment rule ID\"", api.Status, api.Code, api.Message)
	}
}

// otherTenant adds a second tenant on b's pool with its own administrator.
// auditTenant's administrator ID is a key of public.users across tenants,
// so a second ruleFixture in the same test would collide with the first.
func (b *binDB) otherTenant(admin string) *binDB {
	b.t.Helper()
	ctx := b.ctx
	tenant := fmt.Sprintf("assign-%d", time.Now().UnixNano())
	tx, err := b.pool.Begin(ctx)
	if err != nil {
		b.t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, "INSERT INTO tenants(id) VALUES($1)", tenant); err != nil {
		b.t.Fatal(err)
	}
	if _, err = metadata.SeedTenant(ctx, tx, tenant); err != nil {
		b.t.Fatal(err)
	}
	name := leadUsername(admin)
	if _, err = tx.Exec(ctx, "INSERT INTO public.users(id,tenant_id,username,username_canonical,password_hash,role) VALUES($1,$2,$3,$3,'','restricted')", admin, tenant, name); err != nil {
		b.t.Fatal(err)
	}
	if _, err = tx.Exec(ctx, `INSERT INTO sc_setup.users(id,tenant_id,username,username_canonical,last_name,alias,email,profile_id,time_zone_sid_key,locale_sid_key,language_locale_key,email_encoding_key)
 SELECT $1,$2,$3,$3,'User','adm',$3,id,'America/Los_Angeles','en_US','en_US','UTF-8' FROM sc_setup.profiles WHERE tenant_id=$2 AND name='System Administrator'`, admin, tenant, name); err != nil {
		b.t.Fatal(err)
	}
	catalog, err := metadata.Load(ctx, tx, tenant)
	if err != nil {
		b.t.Fatal(err)
	}
	if err = tx.Commit(ctx); err != nil {
		b.t.Fatal(err)
	}
	b.t.Cleanup(func() { _, _ = b.pool.Exec(context.Background(), "DELETE FROM tenants WHERE id=$1", tenant) })
	return &binDB{b.t, ctx, b.pool, Principal{Tenant: tenant, User: admin, Catalog: &catalog, Perms: policytest.Admin()}}
}
