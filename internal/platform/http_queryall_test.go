package platform

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"sort"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	soqlpkg "salescompel/internal/soql"
)

// queryAllFixture makes n live and m deleted accounts named QA-<tag>-<i>.
func queryAllFixture(t *testing.T, f writeFixture, live, dead int) (liveIDs, deadIDs []string) {
	t.Helper()
	ctx := context.Background()
	p := Principal{Tenant: f.tenant, User: f.user}
	for i := 0; i < live+dead; i++ {
		id, e := f.s.Create(ctx, p, "Account", map[string]any{"Name": fmt.Sprintf("QA-%03d", i)})
		if e != nil {
			t.Fatal(e)
		}
		if i < live {
			liveIDs = append(liveIDs, id)
			continue
		}
		if e = f.s.Delete(ctx, p, "Account", id); e != nil {
			t.Fatal(e)
		}
		deadIDs = append(deadIDs, id)
	}
	return
}

func queryAllGet(f writeFixture, path string) (int, map[string]any) {
	code, body := f.do("GET", path, "", false)
	m, _ := body.(map[string]any)
	return code, m
}

func recordIDs(m map[string]any) []string {
	var out []string
	switch recs := m["records"].(type) {
	case []any:
		for _, r := range recs {
			out = append(out, r.(map[string]any)["Id"].(string))
		}
	case []map[string]any:
		for _, r := range recs {
			out = append(out, r["Id"].(string))
		}
	}
	sort.Strings(out)
	return out
}

func sorted(s []string) []string { c := append([]string(nil), s...); sort.Strings(c); return c }

const qaWhere = " FROM Account WHERE Name LIKE 'QA-%'"

func TestQueryAllIncludesDeleted(t *testing.T) {
	f := newWriteFixture(t)
	live, dead := queryAllFixture(t, f, 2, 1)
	q := "SELECT Id, IsDeleted" + qaWhere
	code, m := queryAllGet(f, "queryAll?q="+url.QueryEscape(q))
	if code != 200 || fmt.Sprint(m["totalSize"]) != "3" {
		t.Fatal(code, m)
	}
	for _, r := range m["records"].([]any) {
		rec := r.(map[string]any)
		if want := rec["Id"] == dead[0]; rec["IsDeleted"] != want {
			t.Fatalf("%v: IsDeleted %v want %v", rec["Id"], rec["IsDeleted"], want)
		}
	}
	_, m = queryAllGet(f, "queryAll?q="+url.QueryEscape(q+" AND IsDeleted = true"))
	if got := recordIDs(m); fmt.Sprint(got) != fmt.Sprint(dead) {
		t.Fatalf("deleted only: %v want %v", got, dead)
	}
	_, m = queryAllGet(f, "query?q="+url.QueryEscape(q))
	if got := recordIDs(m); fmt.Sprint(got) != fmt.Sprint(sorted(live)) {
		t.Fatalf("plain query: %v want %v", got, live)
	}
	_, m = queryAllGet(f, "query?q="+url.QueryEscape(q+" AND IsDeleted = true"))
	if fmt.Sprint(m["totalSize"]) != "0" {
		t.Fatal("plain query returned deleted rows", m)
	}
	// A bin row keeps its lookup values (D30-14).
	p := Principal{Tenant: f.tenant, User: f.user}
	parent, _ := f.s.Create(context.Background(), p, "Account", map[string]any{"Name": "QA-parent"})
	child, _ := f.s.Create(context.Background(), p, "Contact", map[string]any{"LastName": "QA-kid", "AccountId": parent})
	if e := f.s.Delete(context.Background(), p, "Contact", child); e != nil {
		t.Fatal(e)
	}
	_, m = queryAllGet(f, "queryAll?q="+url.QueryEscape("SELECT Id, AccountId FROM Contact WHERE IsDeleted = true AND LastName = 'QA-kid'"))
	recs := m["records"].([]any)
	if len(recs) != 1 || recs[0].(map[string]any)["AccountId"] != parent {
		t.Fatal(m)
	}
}

func TestQueryAllPaging(t *testing.T) {
	f := newWriteFixture(t)
	// The smallest batch is 200, so 202 rows make two pages. The deleted rows
	// sort last, so the second page holds only deleted rows.
	live, dead := queryAllFixture(t, f, 101, 101)
	want := sorted(append(append([]string(nil), live...), dead...))
	ctx := context.Background()
	p := Principal{Tenant: f.tenant, User: f.user}
	first, e := f.s.restQueryAll(ctx, p, "SELECT Id"+qaWhere+" ORDER BY Name", url.Values{}, 200, true)
	if e != nil {
		t.Fatal(e)
	}
	next, _ := first["nextRecordsUrl"].(string)
	locator := strings.TrimPrefix(next, apiBase+"query/")
	if locator == next || !strings.HasPrefix(locator, "01g") || !strings.HasSuffix(locator, "-200") {
		t.Fatal("nextRecordsUrl", next)
	}
	got := recordIDs(first)
	for _, route := range []string{"query/", "queryAll/"} {
		code, last := queryAllGet(f, route+locator)
		if code != 200 || last["done"] != true || last["nextRecordsUrl"] != nil {
			t.Fatal(route, code, last)
		}
		ids := recordIDs(last)
		if len(ids) != 2 {
			t.Fatal(route, ids)
		}
		for _, id := range ids {
			if !contains(dead, id) {
				t.Fatalf("%s: page two row %s is not a deleted row", route, id)
			}
		}
	}
	_, last := queryAllGet(f, "query/"+locator)
	got = append(got, recordIDs(last)...)
	if fmt.Sprint(sorted(got)) != fmt.Sprint(want) {
		t.Fatalf("got %d ids, want %d distinct", len(got), len(want))
	}
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func TestQueryAllErrors(t *testing.T) {
	f := newWriteFixture(t)
	for _, route := range []string{"queryAll/nonsense", "query/nonsense", "queryAll/01gAAAAAAAAAAAAAA-0"} {
		code, m := queryAllGet(f, route)
		if code != 400 || fmt.Sprint(m) == "" {
			t.Fatal(route, code, m)
		}
	}
	w := bodyValidationRequest(t, f.h, "GET", apiBase+"queryAll/nonsense", "", f.token)
	if w.Code != 400 || !strings.Contains(w.Body.String(), "INVALID_QUERY_LOCATOR") || !strings.Contains(w.Body.String(), "bad id nonsense") {
		t.Fatal(w.Code, w.Body.String())
	}
	for _, path := range []string{"queryAll", "queryAll?q="} {
		w = bodyValidationRequest(t, f.h, "GET", apiBase+path, "", f.token)
		if w.Code != 400 || !strings.Contains(w.Body.String(), "MALFORMED_QUERY") || !strings.Contains(w.Body.String(), "A query string has to be specified") {
			t.Fatal(path, w.Code, w.Body.String())
		}
	}
}

func TestQueryAllSharing(t *testing.T) {
	f := newWriteFixture(t)
	owner := sharingUser(t, f, "qo", "Standard User")
	peer := sharingUser(t, f, "qp", "Standard User")
	setOWD(t, f, "Account", "None")
	id := mustCreate(t, f, owner, "Account", map[string]any{"Name": "QA-private"})
	if e := as(t, f, owner, func(s *Store, p Principal) error { return s.recordTx(p).Delete(context.Background(), "Account", id) }); e != nil {
		t.Fatal(e)
	}
	count := func(user string) int {
		var n int
		if e := as(t, f, user, func(s *Store, p Principal) error {
			res, e := s.recordTx(p).Query(context.Background(), "SELECT Id FROM Account WHERE Name = 'QA-private'", soqlOptionsAll(true))
			n = res.TotalSize
			return e
		}); e != nil {
			t.Fatal(e)
		}
		return n
	}
	if count(owner) != 1 {
		t.Fatal("owner lost the deleted record")
	}
	if count(peer) != 0 {
		t.Fatal("another user sees a private deleted record")
	}
}

func TestQueryAllAggregate(t *testing.T) {
	f := newWriteFixture(t)
	queryAllFixture(t, f, 2, 2)
	for q, want := range map[string]string{
		"SELECT COUNT()" + qaWhere + " AND IsDeleted = true": "2",
		"SELECT COUNT()" + qaWhere:                           "4",
	} {
		_, m := queryAllGet(f, "queryAll?q="+url.QueryEscape(q))
		if fmt.Sprint(m["totalSize"]) != want {
			t.Fatal(q, m)
		}
	}
	_, m := queryAllGet(f, "queryAll?q="+url.QueryEscape("SELECT IsDeleted, COUNT(Id) n"+qaWhere+" GROUP BY IsDeleted"))
	if len(m["records"].([]any)) != 2 {
		t.Fatal(m)
	}
}

func TestQueryAllExpiredBin(t *testing.T) {
	f := newWriteFixture(t)
	_, dead := queryAllFixture(t, f, 1, 2)
	url_ := os.Getenv("TEST_DATABASE_URL")
	c, e := pgx.Connect(context.Background(), url_)
	if e != nil {
		t.Fatal(e)
	}
	defer c.Close(context.Background())
	if _, e = c.Exec(context.Background(), "UPDATE sc_bin.accounts SET deleted_date = now() - interval '16 days' WHERE tenant_id=$1 AND id=$2", f.tenant, dead[0]); e != nil {
		t.Fatal(e)
	}
	_, m := queryAllGet(f, "queryAll?q="+url.QueryEscape("SELECT Id"+qaWhere+" AND IsDeleted = true"))
	if got := recordIDs(m); fmt.Sprint(got) != fmt.Sprint([]string{dead[1]}) {
		t.Fatalf("expired bin row returned: %v", got)
	}
}

func TestQueryAllSetupObjectIsPlain(t *testing.T) {
	f := newWriteFixture(t)
	code, m := queryAllGet(f, "queryAll?q="+url.QueryEscape("SELECT Id, Name FROM Profile"))
	if code != 200 || fmt.Sprint(m["totalSize"]) == "0" {
		t.Fatal(code, m)
	}
}

func soqlOptionsAll(all bool) soqlpkg.Options { return soqlpkg.Options{IncludeDeleted: all} }
