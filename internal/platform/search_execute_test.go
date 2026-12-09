package platform

import (
	"context"
	"reflect"
	"salescompel/internal/metadata"
	"salescompel/internal/policy"
	"salescompel/internal/search"
	soqleng "salescompel/internal/soql"
	"strings"
	"testing"
)

func searchAs(t *testing.T, f writeFixture, user, term string, class search.FieldClass, queries ...string) []map[string]any {
	t.Helper()
	terms, e := search.ParseTerms(term)
	if e != nil {
		t.Fatal(e)
	}
	req := search.Request{Terms: terms, In: class}
	for _, text := range queries {
		q, e := soqleng.Parse(text)
		if e != nil {
			t.Fatal(e)
		}
		req.Objects = append(req.Objects, search.ObjectSearch{Query: q})
	}
	var out []map[string]any
	e = as(t, f, user, func(s *Store, p Principal) error {
		snap, e := metadata.Load(context.Background(), s.tx, p.Tenant)
		if e != nil {
			return e
		}
		exec, e := policy.ForAPI(p, "65.0")
		if e != nil {
			return e
		}
		out, e = search.Execute(context.Background(), s.tx, exec, snap, req)
		return e
	})
	if e != nil {
		t.Fatal(e)
	}
	return out
}
func searchIDs(rows []map[string]any) []string {
	out := []string{}
	for _, r := range rows {
		out = append(out, r["Id"].(string))
	}
	return out
}
func TestSearchHiddenFieldNeverMatches(t *testing.T) {
	f := newWriteFixture(t)
	user := sharingUser(t, f, "searcher", "Standard User")
	id := mustCreate(t, f, user, "Contact", map[string]any{"LastName": "Visible", "Email": "secretmarker@example.com"})
	_, e := f.s.pool.Exec(context.Background(), `UPDATE sc_setup.field_permissions SET permissions_read=false,permissions_edit=false WHERE tenant_id=$1 AND field='Contact.Email'`, f.tenant)
	if e == nil {
		_, e = f.s.pool.Exec(context.Background(), `UPDATE sc_setup.revisions SET revision=revision+1 WHERE tenant_id=$1`, f.tenant)
	}
	if e != nil {
		t.Fatal(e)
	}
	if got := searchIDs(searchAs(t, f, user, "visible", "", "SELECT Id FROM Contact")); !reflect.DeepEqual(got, []string{id}) {
		t.Fatal("contact not readable", got)
	}
	if got := searchAs(t, f, user, "secretmarker", "", "SELECT Id FROM Contact"); len(got) != 0 {
		t.Fatal(got)
	}
	if got := searchIDs(searchAs(t, f, f.user, "secretmarker", "", "SELECT Id FROM Contact")); !reflect.DeepEqual(got, []string{id}) {
		t.Fatal(got)
	}
}
func TestSearchLimitsCountVisibleOnly(t *testing.T) {
	f := newWriteFixture(t)
	user := sharingUser(t, f, "searcher", "Standard User")
	setOWD(t, f, "Account", "None")
	a := mustCreate(t, f, user, "Account", map[string]any{"Name": "Visible one", "BillingCity": "Rankmarker"})
	b := mustCreate(t, f, user, "Account", map[string]any{"Name": "Visible two", "BillingCity": "Rankmarker"})
	hidden := mustCreate(t, f, f.user, "Account", map[string]any{"Name": "Rankmarker"})
	if got := searchIDs(searchAs(t, f, f.user, "rankmarker", "", "SELECT Id FROM Account LIMIT 1")); !reflect.DeepEqual(got, []string{hidden}) {
		t.Fatal("hidden must rank first for admin", got)
	}
	got := searchIDs(searchAs(t, f, user, "rankmarker", "", "SELECT Id FROM Account LIMIT 2"))
	if len(got) != 2 || !(got[0] == a || got[0] == b) || got[0] == got[1] {
		t.Fatal(got)
	}
}
func TestSearchSharingAndTenants(t *testing.T) {
	f := newWriteFixture(t)
	user := sharingUser(t, f, "searcher", "Standard User")
	setOWD(t, f, "Account", "None")
	visible := mustCreate(t, f, user, "Account", map[string]any{"Name": "Tenantmarker"})
	mustCreate(t, f, f.user, "Account", map[string]any{"Name": "Tenantmarker"})
	_, other := principals(t, f.s)
	if _, e := f.s.Create(context.Background(), other, "Account", map[string]any{"Name": "Tenantmarker"}); e != nil {
		t.Fatal(e)
	}
	got := searchIDs(searchAs(t, f, user, "tenantmarker", ""))
	if !reflect.DeepEqual(got, []string{visible}) {
		t.Fatal(got)
	}
}
func TestSearchRankOrder(t *testing.T) {
	f := newWriteFixture(t)
	other := mustCreate(t, f, f.user, "Account", map[string]any{"Name": "Other", "Compat_Text__c": "Rankmarker"})
	a := mustCreate(t, f, f.user, "Account", map[string]any{"Name": "Rankmarker"})
	b := mustCreate(t, f, f.user, "Account", map[string]any{"Name": "Rankmarker"})
	setModified := func(id, when string) {
		t.Helper()
		if _, e := f.s.pool.Exec(context.Background(), `UPDATE accounts SET last_modified_date=$3::timestamptz WHERE tenant_id=$1 AND id=$2`, f.tenant, id, when); e != nil {
			t.Fatal(e)
		}
	}
	lo, hi := a, b
	if hi < lo {
		lo, hi = hi, lo
	}
	const older, newer = "2020-01-01T00:00:00Z", "2021-01-01T00:00:00Z"
	for _, tc := range []struct {
		name         string
		aWhen, bWhen string
		want         []string
	}{
		{"b newer", older, newer, []string{b, a, other}},
		{"a newer", newer, older, []string{a, b, other}},
		{"equal falls back to id", newer, newer, []string{lo, hi, other}},
	} {
		setModified(a, tc.aWhen)
		setModified(b, tc.bWhen)
		for i := 0; i < 5; i++ {
			got := searchIDs(searchAs(t, f, f.user, "RANKMARKER", ""))
			if !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("%s: got %v want %v", tc.name, got, tc.want)
			}
		}
	}
}
func TestSearchOrderByAndWhere(t *testing.T) {
	f := newWriteFixture(t)
	for _, name := range []string{"Sortmarker A", "Sortmarker B", "Sortmarker C", "Sortmarker D"} {
		mustCreate(t, f, f.user, "Account", map[string]any{"Name": name, "Industry": "Energy"})
	}
	mustCreate(t, f, f.user, "Account", map[string]any{"Name": "Sortmarker Z", "Industry": "Banking"})
	got := searchAs(t, f, f.user, "sortmarker", "", "SELECT Id,Name FROM Account WHERE Industry='Energy' ORDER BY Name DESC LIMIT 2 OFFSET 1")
	if len(got) != 2 || got[0]["Name"] != "Sortmarker C" || got[1]["Name"] != "Sortmarker B" {
		t.Fatal(got)
	}
	got = searchAs(t, f, f.user, "sortmarker", "", "SELECT Id,Name FROM Account WHERE Industry='Energy' LIMIT 2 OFFSET 1")
	if len(got) != 2 {
		t.Fatal(got)
	}
}
func TestSearchInFieldClasses(t *testing.T) {
	f := newWriteFixture(t)
	id := mustCreate(t, f, f.user, "Contact", map[string]any{"LastName": "Emailmarker", "Email": "mailmarker@example.com", "Phone": "(415) 555-0199"})
	if got := searchAs(t, f, f.user, "emailmarker", search.ClassEmail); len(got) != 0 {
		t.Fatal(got)
	}
	for _, tc := range []struct {
		term  string
		class search.FieldClass
	}{{"mailmarker", search.ClassEmail}, {"4155550199", search.ClassPhone}} {
		if got := searchIDs(searchAs(t, f, f.user, tc.term, tc.class)); !reflect.DeepEqual(got, []string{id}) {
			t.Fatal(got)
		}
	}
}
func TestTermsSpecialPostgres(t *testing.T) {
	s := testStore(t)
	for _, raw := range []string{`O'Brien`, `{acme}`, `a&b`, `"half quote`, `***`, `x:y|z!`, `foo\bar`, `foo?bar`, `*acme`, `ac*`, `"acme corp"`} {
		for _, text := range []string{raw, search.EscapeTerms(raw)} {
			terms, e := search.ParseTerms(text)
			if e != nil {
				continue
			}
			var q string
			if e = s.pool.QueryRow(context.Background(), "SELECT to_tsquery('simple',$1)::text", terms.TSQuery()).Scan(&q); e != nil {
				t.Fatalf("%q: %v", text, e)
			}
		}
	}
}

func TestSearchBeyondBatch(t *testing.T) {
	f := newWriteFixture(t)
	user := sharingUser(t, f, "batchsearcher", "Standard User")
	setOWD(t, f, "Account", "None")
	ctx := context.Background()
	_, e := f.s.pool.Exec(ctx, `INSERT INTO accounts(tenant_id,id,name,owner_id)
 SELECT $1,'001'||lpad(n::text,12,'0')||'AAA','Batchmarker',CASE WHEN n>501 THEN $2 ELSE $3 END
 FROM generate_series(1,504) n`, f.tenant, user, f.user)
	if e != nil {
		t.Fatal(e)
	}
	e = as(t, f, f.user, func(s *Store, p Principal) error {
		snap, e := metadata.Load(ctx, s.tx, p.Tenant)
		if e != nil {
			return e
		}
		o, e := snap.Object("Account")
		if e != nil {
			return e
		}
		field, e := snap.Field("Account", "Name")
		if e != nil {
			return e
		}
		return search.IndexField(ctx, s.tx, p.Tenant, o, field)
	})
	if e != nil {
		t.Fatal(e)
	}
	global := searchIDs(searchAs(t, f, user, "batchmarker", ""))
	if !reflect.DeepEqual(global, []string{"001000000000502AAA", "001000000000503AAA", "001000000000504AAA"}) {
		t.Fatal("global merge must also reach matches beyond the first hidden batch", global)
	}
	want := []string{"001000000000503AAA", "001000000000504AAA"}
	for _, q := range []string{"SELECT Id FROM Account LIMIT 2 OFFSET 1", "SELECT Id FROM Account ORDER BY Id LIMIT 2 OFFSET 1"} {
		got := searchIDs(searchAs(t, f, user, "batchmarker", "", q))
		if !reflect.DeepEqual(got, want) {
			t.Fatalf("%s: %v", q, got)
		}
	}
}

func TestSearchObjectGrouping(t *testing.T) {
	f := newWriteFixture(t)
	a := mustCreate(t, f, f.user, "Account", map[string]any{"Name": "Other", "Compat_Text__c": "Groupmarker"})
	c := mustCreate(t, f, f.user, "Contact", map[string]any{"LastName": "Groupmarker"})
	got := searchAs(t, f, f.user, "groupmarker", "")
	if !reflect.DeepEqual(searchIDs(got), []string{c, a}) {
		t.Fatal(got)
	}
	for _, row := range got {
		if len(row) != 2 || row["attributes"] == nil {
			t.Fatal(row)
		}
	}
	got = searchAs(t, f, f.user, "groupmarker", "", "SELECT Id FROM Account", "SELECT Id FROM Contact")
	if !reflect.DeepEqual(searchIDs(got), []string{a, c}) {
		t.Fatal(got)
	}
}

func TestSearchExplicitProjection(t *testing.T) {
	f := newWriteFixture(t)
	mustCreate(t, f, f.user, "Account", map[string]any{"Name": "Projectionmarker"})
	got := searchAs(t, f, f.user, "projectionmarker", "", "SELECT Name FROM Account")
	if len(got) != 1 || len(got[0]) != 2 || got[0]["Name"] != "Projectionmarker" || got[0]["attributes"] == nil {
		t.Fatal(got)
	}
	if _, ok := got[0]["Id"]; ok {
		t.Fatal("explicit RETURNING does not implicitly expose Id", got)
	}
}

func TestSearchRejectsAggregateQueries(t *testing.T) {
	f := newWriteFixture(t)
	mustCreate(t, f, f.user, "Account", map[string]any{"Name": "Aggregatemarker"})
	for _, text := range []string{"SELECT COUNT() FROM Account", "SELECT Name FROM Account GROUP BY Name"} {
		q, e := soqleng.Parse(text)
		if e != nil {
			t.Fatal(e)
		}
		terms, _ := search.ParseTerms("aggregatemarker")
		e = as(t, f, f.user, func(s *Store, p Principal) error {
			snap, e := metadata.Load(context.Background(), s.tx, p.Tenant)
			if e != nil {
				return e
			}
			exec, e := policy.ForAPI(p, "65.0")
			if e != nil {
				return e
			}
			_, e = search.Execute(context.Background(), s.tx, exec, snap, search.Request{Terms: terms, Objects: []search.ObjectSearch{{Query: q}}})
			return e
		})
		if e == nil || !strings.Contains(e.Error(), "MALFORMED_SEARCH") {
			t.Fatalf("%s: %v", text, e)
		}
	}
}
