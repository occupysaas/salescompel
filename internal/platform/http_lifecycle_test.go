package platform

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

// sqlAs runs statements as the database owner, for fixtures the API cannot
// make: creation and modification times are set in SQL, never waited for.
func (f readFixture) sqlAs(sql string, args ...any) {
	f.t.Helper()
	c, e := pgx.Connect(context.Background(), os.Getenv("TEST_DATABASE_URL"))
	if e != nil {
		f.t.Fatal(e)
	}
	defer c.Close(context.Background())
	if _, e = c.Exec(context.Background(), sql, args...); e != nil {
		f.t.Fatal(sql, e)
	}
}

// changesFixture is a tenant created ten days ago with accounts stamped
// base, base+1s and base+1h (two days ago).
type changesFixture struct {
	writeFixture
	base time.Time
	ids  []string
}

func newChangesFixture(t *testing.T) changesFixture {
	t.Helper()
	f := changesFixture{writeFixture: newWriteFixture(t), base: time.Now().UTC().Add(-48 * time.Hour).Truncate(time.Hour)}
	f.sqlAs("UPDATE sc_catalog.settings SET created_at=now()-interval '10 days' WHERE tenant_id=$1", f.tenant)
	p := Principal{Tenant: f.tenant, User: f.user}
	f.ids = []string{}
	for i, d := range []time.Duration{0, time.Second, time.Hour} {
		id, e := f.s.Create(context.Background(), p, "Account", map[string]any{"Name": "Changes " + string(rune('A'+i))})
		if e != nil {
			t.Fatal(e)
		}
		f.sqlAs("UPDATE public.accounts SET system_modstamp=$3 WHERE tenant_id=$1 AND id=$2", f.tenant, id, f.base.Add(d))
		f.ids = append(f.ids, id)
	}
	// The fixture account stays out of the range.
	f.sqlAs("UPDATE public.accounts SET system_modstamp=$3 WHERE tenant_id=$1 AND id=$2", f.tenant, f.account, f.base.Add(-72*time.Hour))
	return f
}

func (f changesFixture) rangeQuery(object, kind string, start, end time.Time) string {
	v := url.Values{"start": {start.Format("2006-01-02T15:04:05.000Z07:00")}, "end": {end.Format("2006-01-02T15:04:05.000Z07:00")}}
	return "sobjects/" + object + "/" + kind + "?" + v.Encode()
}

// raw returns the response body text, to check key order.
func (f changesFixture) raw(path string) (int, string) {
	r := httptest.NewRequest("GET", apiBase+path, nil)
	r.Header.Set("Authorization", "Bearer "+f.token)
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, r)
	return w.Code, w.Body.String()
}

func fixtureJSON(t *testing.T, name string) any {
	t.Helper()
	b, e := os.ReadFile("testdata/lifecycle/" + name)
	if e != nil {
		t.Fatal(e)
	}
	var v any
	if e = json.Unmarshal(b, &v); e != nil {
		t.Fatal(e)
	}
	return v
}

// shape reduces JSON to its keys and value types.
func shape(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := map[string]any{}
		for k, e := range x {
			out[k] = shape(e)
		}
		return out
	case []any:
		if len(x) == 0 {
			return []any{}
		}
		return []any{shape(x[0])}
	case string:
		return "string"
	}
	return v
}

var restDate = regexp.MustCompile(`^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\.000\+0000$`)

func TestUpdatedREST(t *testing.T) {
	f := newChangesFixture(t)
	code, body := f.do("GET", f.rangeQuery("Account", "updated", f.base.Add(-time.Minute), f.base.Add(2*time.Hour)), "", false)
	m, _ := body.(map[string]any)
	if code != 200 || !reflect.DeepEqual(shape(body), shape(fixtureJSON(t, "updated.json"))) {
		t.Fatal(code, body)
	}
	var got []string
	for _, id := range m["ids"].([]any) {
		got = append(got, id.(string))
	}
	if want := sorted(f.ids); !reflect.DeepEqual(got, want) {
		t.Fatalf("ids %v, want %v (the fixture account is out of range)", got, want)
	}
	if s := m["latestDateCovered"].(string); !restDate.MatchString(s) || !strings.HasSuffix(s, ":00.000+0000") {
		t.Fatalf("latestDateCovered %q is not a minute in the REST format", s)
	}
	// An end in the future is allowed (D30-18); the range may still be empty.
	code, body = f.do("GET", f.rangeQuery("Account", "updated", f.base.Add(30*time.Minute), f.base.Add(31*time.Minute)), "", false)
	if m, _ = body.(map[string]any); code != 200 || len(m["ids"].([]any)) != 0 {
		t.Fatal(code, body)
	}
	// start >= end is an empty list, not an error.
	code, body = f.do("GET", f.rangeQuery("Account", "updated", f.base, f.base), "", false)
	if m, _ = body.(map[string]any); code != 200 || len(m["ids"].([]any)) != 0 {
		t.Fatal(code, body)
	}
}

func TestDeletedREST(t *testing.T) {
	f := newChangesFixture(t)
	ctx := context.Background()
	p := Principal{Tenant: f.tenant, User: f.user}
	for _, id := range f.ids[:2] {
		if e := f.s.Delete(ctx, p, "Account", id); e != nil {
			t.Fatal(e)
		}
	}
	stamp := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	f.sqlAs("UPDATE sc_bin.accounts SET deleted_date=$3 WHERE tenant_id=$1 AND id=$2", f.tenant, f.ids[0], stamp.Add(7*time.Second))
	f.sqlAs("UPDATE sc_bin.accounts SET deleted_date=$3 WHERE tenant_id=$1 AND id=$2", f.tenant, f.ids[1], stamp)
	path := f.rangeQuery("Account", "deleted", stamp.Add(-time.Minute), stamp.Add(time.Minute))
	code, body := f.do("GET", path, "", false)
	m, _ := body.(map[string]any)
	if code != 200 || !reflect.DeepEqual(shape(body), shape(fixtureJSON(t, "deleted.json"))) {
		t.Fatal(code, body)
	}
	recs := m["deletedRecords"].([]any)
	ids := []string{recs[0].(map[string]any)["id"].(string), recs[1].(map[string]any)["id"].(string)}
	if !sort.StringsAreSorted(ids) || len(recs) != 2 {
		t.Fatalf("deleted records %v are not ascending by id", recs)
	}
	for _, r := range recs {
		if d := r.(map[string]any)["deletedDate"].(string); !restDate.MatchString(d) {
			t.Fatalf("deletedDate %q", d)
		}
	}
	for _, k := range []string{"earliestDateAvailable", "latestDateCovered"} {
		if s := m[k].(string); !restDate.MatchString(s) || !strings.HasSuffix(s, ":00.000+0000") {
			t.Fatalf("%s %q", k, s)
		}
	}
	// The key order of the observed body: deletedDate before id.
	if _, text := f.raw(path); strings.Index(text, `"deletedDate"`) > strings.Index(text, `"id"`) || strings.Index(text, `"deletedRecords"`) > strings.Index(text, `"earliestDateAvailable"`) {
		t.Fatal(text)
	}
}

func TestChangesRangeErrorsREST(t *testing.T) {
	f := newChangesFixture(t)
	now := time.Now().UTC()
	code, body := f.do("GET", f.rangeQuery("Account", "updated", now.Add(-31*24*time.Hour), now), "", false)
	if code != 400 || !reflect.DeepEqual(body, fixtureJSON(t, "updated-range-error.json")) {
		t.Fatal(code, body)
	}
	for _, c := range []struct {
		query, code, msg string
	}{
		{"", "MISSING_ARGUMENT", "Missing 'start' date argument."},
		{"?start=2026-12-01T00:00:00Z", "MISSING_ARGUMENT", "Missing 'end' date argument."},
		{"?start=yesterday&end=2026-12-01T00:00:00Z", "INVALID_DATE_FORMAT", "Error parsing the 'start' date string."},
		{"?start=2026-12-01T00:00:00Z&end=tomorrow", "INVALID_DATE_FORMAT", "Error parsing the 'end' date string."},
		{"?start=" + url.QueryEscape(now.Add(-11*24*time.Hour).Format("2006-01-02T15:04:05.000-0700")) + "&end=" + url.QueryEscape(now.Format(time.RFC3339)), "INVALID_REPLICATION_DATE", "startDate before org replication enabled date"},
	} {
		for _, kind := range []string{"updated", "deleted"} {
			code, body := f.do("GET", "sobjects/Account/"+kind+c.query, "", false)
			list, _ := body.([]any)
			first, _ := list[0].(map[string]any)
			if code != 400 || first["errorCode"] != c.code || !strings.HasPrefix(first["message"].(string), c.msg) {
				t.Fatalf("%s %s: %d %v", kind, c.query, code, body)
			}
		}
	}
	code, body = f.do("GET", f.rangeQuery("Nothing__c", "updated", now.Add(-time.Hour), now), "", false)
	if got, _ := failure(body); code != 404 || got != "NOT_FOUND" {
		t.Fatal(code, body)
	}
	if code, _ = f.do("POST", f.rangeQuery("Account", "updated", now.Add(-time.Hour), now), "{}", false); code != 405 {
		t.Fatal("POST", code)
	}
}

// D33-02 and the read rules: a hidden object is unknown, and a user sees
// only the rows they could read.
func TestChangesVisibleOnlyREST(t *testing.T) {
	f := newChangesFixture(t)
	other := f.newUser("changes", "Standard User")
	now := time.Now().UTC()
	f.revoke("Standard User", "Account")
	code, body := other.do("GET", f.rangeQuery("Account", "updated", f.base.Add(-time.Minute), now), "", false)
	if got, _ := failure(body); code != 404 || got != "NOT_FOUND" {
		t.Fatalf("hidden object: %d %v", code, body)
	}
	code, body = f.do("GET", f.rangeQuery("Account", "updated", f.base.Add(-time.Minute), now), "", false)
	if m, _ := body.(map[string]any); code != 200 || len(m["ids"].([]any)) != 3 {
		t.Fatal(code, body)
	}
}
