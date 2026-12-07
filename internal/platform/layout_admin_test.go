package platform

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/layout"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
)

func TestSetLayoutBumpsRevision(t *testing.T) {
	s := testStore(t)
	p, other := principals(t, s)
	ctx := context.Background()
	check := func(fn func(pgx.Tx, metadata.Snapshot)) {
		t.Helper()
		if e := s.tenantTx(ctx, p.Tenant, func(tx pgx.Tx, snap metadata.Snapshot) error { fn(tx, snap); return nil }); e != nil {
			t.Fatal(e)
		}
	}
	var oldRev int64
	check(func(tx pgx.Tx, _ metadata.Snapshot) {
		if e := s.resolveAccess(ctx, tx, &p); e != nil {
			t.Fatal(e)
		}
		var e error
		oldRev, e = policy.Revision(ctx, tx, p.Tenant)
		if e != nil {
			t.Fatal(e)
		}
	})
	body := layout.DefaultBody("Account")
	body.Detail[0].Heading = "Changed heading"
	raw, _ := json.Marshal(body)
	id, e := s.SetLayout(ctx, p.Tenant, "Account", "Account Layout", raw)
	if e != nil {
		t.Fatal(e)
	}
	check(func(tx pgx.Tx, snap metadata.Snapshot) {
		rev, e := policy.Revision(ctx, tx, p.Tenant)
		if e != nil || rev != oldRev+1 {
			t.Fatalf("revision %d -> %d: %v", oldRev, rev, e)
		}
		if e = s.resolveAccess(ctx, tx, &p); e != nil {
			t.Fatal(e)
		}
		if _, ok := s.permsCache().Get(p.Tenant, "role:admin", rev); !ok {
			t.Fatal("cached permissions were not reloaded at new revision")
		}
		got, e := layout.Resolve(ctx, tx, snap, p.Tenant, p.ProfileID, "Account")
		if e != nil || got.ID != id || got.Body.Detail[0].Heading != "Changed heading" {
			t.Fatalf("layout reload: %#v %v", got, e)
		}
	})
	// A tenant cannot see another tenant's layout body.
	got, e := s.ShowLayout(ctx, other.Tenant, "Account", "Account Layout")
	var otherBody layout.Body
	if e != nil || json.Unmarshal(got, &otherBody) != nil || otherBody.Detail[0].Heading == "Changed heading" {
		t.Fatalf("tenant isolation: %s %v", got, e)
	}
}

func TestDeletedLayoutStaysDeleted(t *testing.T) {
	for _, createUser := range []bool{true, false} {
		t.Run(fmt.Sprint(createUser), func(t *testing.T) {
			s := testStore(t)
			p, _ := principals(t, s)
			ctx := context.Background()
			if e := s.DeleteLayout(ctx, p.Tenant, "Contact", "Contact Layout"); e != nil {
				t.Fatal(e)
			}
			if createUser {
				if _, e := s.CreateUserWithProfile(ctx, p.Tenant, "second@"+p.Tenant+".example.com", "secret-password", "Standard User"); e != nil {
					t.Fatal(e)
				}
			} else {
				if e := s.Provision(ctx, "second-token-"+p.Tenant, Principal{Tenant: p.Tenant, User: "second", Role: "admin"}); e != nil {
					t.Fatal(e)
				}
			}
			if _, e := s.ShowLayout(ctx, p.Tenant, "Contact", "Contact Layout"); e == nil {
				t.Fatal("creating another user/token resurrected deleted layout")
			}
		})
	}
}

func TestLayoutWriteRevisionsAndRollback(t *testing.T) {
	s := testStore(t)
	p, _ := principals(t, s)
	ctx := context.Background()
	revision := func() int64 {
		t.Helper()
		var rev int64
		e := s.tenantTx(ctx, p.Tenant, func(tx pgx.Tx, _ metadata.Snapshot) error {
			var e error
			rev, e = policy.Revision(ctx, tx, p.Tenant)
			return e
		})
		if e != nil {
			t.Fatal(e)
		}
		return rev
	}
	raw, _ := json.Marshal(layout.DefaultBody("Account"))
	before := revision()
	id, e := s.SetLayout(ctx, p.Tenant, "Account", "Z layout", raw)
	if e != nil || len(id) != 18 || id[:3] != "00h" || revision() != before+1 {
		t.Fatalf("create %s %v", id, e)
	}
	if _, e = s.SetLayout(ctx, p.Tenant, "Account", "Alpha layout", raw); e != nil {
		t.Fatal(e)
	}
	for _, name := range []string{"Z layout", "Alpha layout"} {
		before = revision()
		if e = s.AssignLayout(ctx, p.Tenant, "Account", "Standard User", name); e != nil || revision() != before+1 {
			t.Fatalf("assign: %v", e)
		}
	}
	listed, e := s.Layouts(ctx, p.Tenant, "")
	if e != nil || len(listed) != 10 || listed[0].Name != "Account Layout" || listed[1].Name != "Alpha layout" || listed[2].Name != "Z layout" || listed[3].Object != "Campaign" || listed[4].Object != "Contact" || listed[5].Object != "Lead" || listed[6].Object != "Opportunity" || listed[7].Object != "Pricebook2" || listed[8].Object != "Product2" || listed[9].Object != "Quote" || len(listed[2].Profiles) != 0 || len(listed[1].Profiles) != 1 {
		t.Fatalf("sorted layouts and reassignment: %#v %v", listed, e)
	}
	before = revision()
	if e = s.DeleteLayout(ctx, p.Tenant, "Account", "Z layout"); e != nil || revision() != before+1 {
		t.Fatalf("delete: %v", e)
	}
	before = revision()
	for _, bad := range [][]byte{[]byte(`{`), []byte(`null`), []byte(`{"version":2}`)} {
		if _, e = s.SetLayout(ctx, p.Tenant, "Account", "Alpha layout", bad); e == nil {
			t.Fatal("invalid body accepted")
		}
	}
	if e = s.DeleteLayout(ctx, p.Tenant, "Account", "Alpha layout"); e == nil {
		t.Fatal("assigned layout deleted")
	}
	if e = s.AssignLayout(ctx, p.Tenant, "Account", "Missing", "Alpha layout"); e == nil {
		t.Fatal("unknown profile accepted")
	}
	if e = s.AssignLayout(ctx, p.Tenant, "Account", "Standard User", "Missing"); e == nil {
		t.Fatal("unknown layout accepted")
	}
	if e = s.DeleteLayout(ctx, p.Tenant, "Account", "Missing"); e == nil {
		t.Fatal("unknown layout deleted")
	}
	if revision() != before {
		t.Fatal("failed writes changed revision")
	}
	got, e := s.ShowLayout(ctx, p.Tenant, "Account", "Alpha layout")
	var body layout.Body
	if e != nil || json.Unmarshal(got, &body) != nil || body.Version != 1 {
		t.Fatalf("failed replacement changed body: %s %v", got, e)
	}
}

func TestOAuthAppBeforeLayoutCatalog(t *testing.T) {
	for _, createUser := range []bool{true, false} {
		t.Run(fmt.Sprint(createUser), func(t *testing.T) {
			s := testStore(t)
			ctx := context.Background()
			tenant := fmt.Sprintf("app-layouts-%d", time.Now().UnixNano())
			t.Cleanup(func() {
				if _, e := s.pool.Exec(ctx, "DELETE FROM tenants WHERE id=$1", tenant); e != nil {
					t.Error(e)
				}
			})
			if _, _, e := s.CreateApp(ctx, AppInput{Tenant: tenant, Name: "First app"}, time.Now()); e != nil {
				t.Fatal(e)
			}
			if createUser {
				if _, e := s.CreateUserWithProfile(ctx, tenant, "first@"+tenant+".example.com", "secret-password", "Standard User"); e != nil {
					t.Fatal(e)
				}
			} else {
				if e := s.Provision(ctx, "token-"+tenant, Principal{Tenant: tenant, User: "first", Role: "admin"}); e != nil {
					t.Fatal(e)
				}
			}
			layouts, e := s.Layouts(ctx, tenant, "")
			if e != nil || len(layouts) != 8 {
				t.Fatalf("default layouts after OAuth-app-first setup: %#v %v", layouts, e)
			}
			for object, label := range map[string]string{"Account": "Account", "Contact": "Contact", "Opportunity": "Opportunity", "Product2": "Product", "Pricebook2": "Price Book", "Quote": "Quote"} {
				got, e := s.ShowLayout(ctx, tenant, object, label+" Layout")
				expected, _ := json.MarshalIndent(layout.DefaultBody(object), "", "  ")
				if e != nil || string(got) != string(expected)+"\n" {
					t.Fatalf("default %s layout: %s %v", object, got, e)
				}
			}
		})
	}
}
