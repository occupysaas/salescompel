package formula

import (
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"salescompel/internal/metadata"
)

func checkedFor(t *testing.T, s *metadata.Snapshot, obj, src string, typ Type) *Checked {
	t.Helper()
	c, p := Compile(s, obj, src, Options{Type: typ, Blanks: BlankAsBlank})
	if len(p) > 0 {
		t.Fatal(p)
	}
	return c
}
func TestResolverNullLookup(t *testing.T) {
	tx, _, s := newProbeTenant(t)
	c := checkedFor(t, s, probeObject, "Account__r.Acct_Num__c", TNumber)
	got, err := Eval(t.Context(), tx, s, c, probeObject, Env{}, []map[string]any{{}})
	if err != nil || len(got) != 1 || got[0] != (Result{}) {
		t.Fatal(got, err)
	}
}
func TestResolverTenantIsolation(t *testing.T) {
	tx, tenant, s := newProbeTenant(t)
	other := tenant + "-other"
	id := "001000000000001AAA"
	_, err := tx.Exec(t.Context(), "INSERT INTO tenants(id) VALUES($1)", other)
	if err != nil {
		t.Fatal(err)
	}
	f, _ := s.Field("Account", "Acct_Num__c")
	_, err = tx.Exec(t.Context(), "INSERT INTO accounts(tenant_id,id,name,"+pgx.Identifier{f.Column}.Sanitize()+") VALUES($1,$2,'foreign',42)", other, id)
	if err != nil {
		t.Fatal(err)
	}
	c := checkedFor(t, s, probeObject, "Account__r.Acct_Num__c", TNumber)
	got, err := Eval(t.Context(), tx, s, c, probeObject, Env{}, []map[string]any{{"Account__c": id}})
	if err != nil || len(got) != 1 || got[0] != (Result{}) {
		t.Fatal(got, err)
	}
}
func TestResolverTwoLevelsAndReuse(t *testing.T) {
	tx, tenant, s := newProbeTenant(t)
	id := "003000000000001AAA"
	_, err := tx.Exec(t.Context(), "INSERT INTO accounts(tenant_id,id,name) VALUES($1,'001000000000001AAA','parent')", tenant)
	if err != nil {
		t.Fatal(err)
	}
	_, err = tx.Exec(t.Context(), "INSERT INTO contacts(tenant_id,id,last_name,account_id) VALUES($1,$2,'contact','001000000000001AAA')", tenant, id)
	if err != nil {
		t.Fatal(err)
	}
	// Both tenants have the same account ID. An unscoped second join
	// would also return the foreign account for the local contact.
	other := tenant + "-other"
	if _, err := tx.Exec(t.Context(), "INSERT INTO tenants(id) VALUES ($1)", other); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(t.Context(), "INSERT INTO accounts(tenant_id,id,name) VALUES($1,'001000000000001AAA','foreign')", other); err != nil {
		t.Fatal(err)
	}
	obj := "OpportunityContactRole"
	c := checkedFor(t, s, obj, "Contact.Account.Name & Contact.Account.Name", TText)
	r := NewTableResolver(s, "r", time.Time{}, time.UTC, 1)
	if _, err = c.SQL(r); err != nil || strings.Count(r.Joins(), " LEFT JOIN ") != 2 {
		t.Fatal(r.Joins(), err)
	}
	got, err := Eval(t.Context(), tx, s, c, obj, Env{}, []map[string]any{{"ContactId": id}})
	if err != nil || len(got) != 1 || got[0] != (Result{Value: "parentparent"}) {
		t.Fatal(got, err)
	}
}

func TestResolverConfiguration(t *testing.T) {
	s := &metadata.Snapshot{Objects: metadata.StandardObjects()}
	for _, root := range []string{"", "R", "1r", "r.r", "r;"} {
		if _, err := NewTableResolver(s, root, time.Time{}, nil, 1).Column(nil, metadata.Field{}); err == nil {
			t.Fatalf("accepted %q", root)
		}
	}
	if _, err := NewTableResolver(nil, "r", time.Time{}, nil, 1).Column(nil, metadata.Field{}); err == nil {
		t.Fatal("accepted nil snapshot")
	}
	path := []metadata.Field{{Name: "AccountId", Column: "account_id", ReferenceTo: []string{"Account"}}}
	reserved := NewTableResolver(s, "select", time.Time{}, nil, 1)
	field := metadata.Field{Column: "name"}
	if col, err := reserved.Column(nil, field); err != nil || col != `"select"."name"` {
		t.Fatal(col, err)
	}
	if _, err := reserved.Column(path, field); err != nil || !strings.Contains(reserved.Joins(), ` = "select".tenant_id`) || !strings.Contains(reserved.Joins(), ` = "select"."account_id"`) {
		t.Fatal(reserved.Joins(), err)
	}
	seen := map[string]bool{}
	for range 2 {
		r := NewTableResolver(s, "r", time.Time{}, nil, 1)
		col, err := r.Column(path, metadata.Field{Column: "name"})
		if err != nil || !strings.HasPrefix(col, "r_j") || seen[col] {
			t.Fatal(col, err)
		}
		seen[col] = true
	}
}
