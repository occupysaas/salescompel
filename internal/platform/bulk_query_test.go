package platform

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"salescompel/internal/bulk"
	"salescompel/internal/bulk/bulkstore"
)

// bulkQuery creates and runs one query job as p through the real record
// service, with pages of pageRows rows (0 for the default), and returns the
// finished job and every result row (header first) across the pages.
func bulkQuery(t *testing.T, f writeFixture, p Principal, op, soql string, pageRows int, renew func() error) (bulk.Job, []string) {
	t.Helper()
	ctx := context.Background()
	svc := &bulk.Service{Pool: f.s.pool, Files: bulkstore.Postgres{}, Records: f.s.Bulk().Records, QueryPageRows: pageRows}
	j, e := svc.Create(ctx, p, bulk.JobSpec{Kind: bulk.KindQuery, Operation: op, Query: soql})
	if e != nil {
		t.Fatal(e)
	}
	if e = svc.ProcessQuery(ctx, &j, renew); e != nil {
		t.Fatal(e)
	}
	if j, e = svc.Get(ctx, p, bulk.KindQuery, j.ID); e != nil {
		t.Fatal(e)
	}
	var lines []string
	for locator := ""; ; {
		var b bytes.Buffer
		next, _, e := svc.QueryResults(ctx, p, j.ID, locator, 0, &b)
		if e != nil {
			t.Fatal(e)
		}
		rows := csvLines(t, b.String())
		if len(lines) == 0 {
			lines = rows
		} else if len(rows) > 0 {
			lines = append(lines, rows[1:]...)
		}
		if locator = next; next == "" {
			return j, lines
		}
	}
}

// csvLines splits a quoted CSV body into records, keeping embedded newlines.
func csvLines(t *testing.T, body string) []string {
	t.Helper()
	var out []string
	var cur strings.Builder
	quoted := false
	for _, r := range body {
		if r == '"' {
			quoted = !quoted
		}
		if r == '\n' && !quoted {
			out = append(out, cur.String())
			cur.Reset()
			continue
		}
		cur.WriteRune(r)
	}
	return out
}

// Real records come out in the observed header and value formats (D32-26).
func TestQueryJobFormats(t *testing.T) {
	f := newWriteFixture(t)
	admin := bulkAs(t, f, f.user)
	a := mustCreate(t, f, f.user, "Account", map[string]any{"Name": "Fmt A", "Description": "multi\nline, \"quoted\"", "NumberOfEmployees": json.Number("42"), "Type": "Customer"})
	mustCreate(t, f, f.user, "Account", map[string]any{"Name": "Fmt B", "AnnualRevenue": json.Number("1000"), "NumberOfEmployees": json.Number("7"), "Type": "Prospect"})
	mustCreate(t, f, f.user, "Account", map[string]any{"Name": "Fmt C", "AnnualRevenue": json.Number("-5"), "Description": "é ü 日本"})
	// Account.ParentId is not in SalesCompel's catalog (REST refuses
	// Parent.Name too), so the observed query runs without that column.
	header := strings.TrimSuffix(strings.Split(string(bulkTestdata(t, "query-results.csv")), "\n")[0], `,"Parent.Name"`)
	cols := strings.ReplaceAll(strings.Trim(header, `"`), `","`, ", ")
	j, lines := bulkQuery(t, f, admin, "query", "SELECT "+cols+" FROM Account WHERE Name LIKE 'Fmt %' ORDER BY Name", 0, nil)
	if j.State != bulk.StateJobComplete || j.RecordsProcessed != 3 || len(lines) != 4 || lines[0] != header {
		t.Fatalf("job %s %d %q: %q", j.State, j.RecordsProcessed, j.ErrorMessage, lines)
	}
	ts := `"\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d\.\d{3}Z"`
	for i, want := range []string{
		`"` + a + `","Fmt A","multi\nline, ""quoted""","","42","Customer","false",` + ts + `,` + ts + `,"[^"]+"`,
		`"001\w{15}","Fmt B","","1000.0","7","Prospect","false",` + ts + `,` + ts + `,"[^"]+"`,
		`"001\w{15}","Fmt C","é ü 日本","-5.0","","","false",` + ts + `,` + ts + `,"[^"]+"`,
	} {
		if !regexp.MustCompile("^" + want + "$").MatchString(lines[i+1]) {
			t.Fatalf("row %d: %q\nwant %s", i+1, lines[i+1], want)
		}
	}
	mustCreate(t, f, f.user, "Contact", map[string]any{"LastName": "Fmt Contact", "Email": "fmt@example.invalid", "Birthdate": "1990-02-03", "AccountId": a})
	// Contact.HasOptedOutOfEmail and ReportsToId are not in SalesCompel's
	// catalog; the observed query runs without them.
	header = strings.Split(string(bulkTestdata(t, "query-results-contact.csv")), "\n")[0]
	header = strings.NewReplacer(`,"HasOptedOutOfEmail"`, "", `,"ReportsTo.Email"`, "").Replace(header)
	cols = strings.ReplaceAll(strings.Trim(header, `"`), `","`, ", ")
	_, lines = bulkQuery(t, f, admin, "query", "SELECT "+cols+" FROM Contact WHERE LastName = 'Fmt Contact'", 0, nil)
	if len(lines) != 2 || lines[0] != header || !regexp.MustCompile(`^"003\w{15}","Fmt Contact","fmt@example.invalid","1990-02-03","Fmt A"$`).MatchString(lines[1]) {
		t.Fatalf("contact: %q", lines)
	}
}

func TestQueryAllJobIncludesDeleted(t *testing.T) {
	f := newWriteFixture(t)
	admin := bulkAs(t, f, f.user)
	keep := mustCreate(t, f, f.user, "Account", map[string]any{"Name": "QA keep"})
	gone := mustCreate(t, f, f.user, "Account", map[string]any{"Name": "QA gone"})
	if e := f.s.Delete(context.Background(), admin, "Account", gone); e != nil {
		t.Fatal(e)
	}
	q := "SELECT Id, IsDeleted FROM Account WHERE Name LIKE 'QA %' ORDER BY Name"
	_, live := bulkQuery(t, f, admin, "query", q, 0, nil)
	_, all := bulkQuery(t, f, admin, "queryAll", q, 0, nil)
	if len(live) != 2 || live[1] != `"`+keep+`","false"` {
		t.Fatalf("query: %q", live)
	}
	if len(all) != 3 || all[1] != `"`+gone+`","true"` || all[2] != `"`+keep+`","false"` {
		t.Fatalf("queryAll: %q", all)
	}
}

// Rows committed by another transaction after the job's snapshot began are
// not in the result: renew, after the first page, is the barrier.
func TestQuerySnapshot(t *testing.T) {
	f := newWriteFixture(t)
	admin := bulkAs(t, f, f.user)
	for i := 0; i < 5; i++ {
		mustCreate(t, f, f.user, "Account", map[string]any{"Name": fmt.Sprintf("Snap %d", i)})
	}
	renewals := 0
	renew := func() error {
		if renewals++; renewals == 1 {
			for i := 5; i < 8; i++ {
				mustCreate(t, f, f.user, "Account", map[string]any{"Name": fmt.Sprintf("Snap %d", i)})
			}
		}
		return nil
	}
	j, lines := bulkQuery(t, f, admin, "query", "SELECT Name FROM Account WHERE Name LIKE 'Snap %' ORDER BY Name", 2, renew)
	if j.State != bulk.StateJobComplete || j.RecordsProcessed != 5 || len(lines) != 6 || lines[5] != `"Snap 4"` || renewals != 3 {
		t.Fatalf("job %s %d, %d renewals: %q", j.State, j.RecordsProcessed, renewals, lines)
	}
}

// The results route: gzip when asked, the paging headers, maxRecords and
// locators, and a trailing slash.
func TestBulkQueryGzip(t *testing.T) {
	w := newWriteFixture(t)
	f := w.readFixture
	for i := 0; i < 3; i++ {
		mustCreate(t, w, w.user, "Account", map[string]any{"Name": fmt.Sprintf("Gz %d", i)})
	}
	id := f.bulkMap(f.bulkJSON("POST", "jobs/query", `{"operation":"query","query":"SELECT Id, Name FROM Account WHERE Name LIKE 'Gz %' ORDER BY Name"}`), 200)["id"].(string)
	svc := f.s.Bulk()
	p := Principal{Tenant: f.tenant, User: f.user}
	j, e := svc.Get(context.Background(), p, bulk.KindQuery, id)
	if e == nil {
		e = svc.ProcessQuery(context.Background(), &j, nil)
	}
	if e != nil {
		t.Fatal(e)
	}
	get := func(query string, gz bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", apiBase+"jobs/query/"+id+"/results"+query, nil)
		r.Header.Set("Authorization", "Bearer "+f.token)
		if gz {
			r.Header.Set("Accept-Encoding", "gzip, deflate, br")
		}
		rec := httptest.NewRecorder()
		f.h.ServeHTTP(rec, r)
		return rec
	}
	plain := get("", false)
	if plain.Code != 200 || plain.Header().Get("Content-Encoding") != "" || plain.Header().Get("Sforce-Locator") != "null" ||
		plain.Header().Get("Sforce-NumberOfRecords") != "3" || strings.Count(plain.Body.String(), "\n") != 4 {
		t.Fatalf("plain %d %v %q", plain.Code, plain.Header(), plain.Body.String())
	}
	zipped := get("", true)
	zr, e := gzip.NewReader(zipped.Body)
	if e != nil || zipped.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("gzip %v %v", e, zipped.Header())
	}
	if b, _ := io.ReadAll(zr); string(b) != plain.Body.String() {
		t.Fatalf("gzip body %q", b)
	}
	first := get("?maxRecords=2", false)
	loc := first.Header().Get("Sforce-Locator")
	if first.Header().Get("Sforce-NumberOfRecords") != "2" || loc == "null" || loc == "" {
		t.Fatalf("maxRecords: %v", first.Header())
	}
	rest := get("/?maxRecords=2&locator="+loc, false)
	if rest.Code != 200 || rest.Header().Get("Sforce-NumberOfRecords") != "1" || rest.Header().Get("Sforce-Locator") != "null" ||
		rest.Body.String() != strings.Split(plain.Body.String(), "\n")[0]+"\n"+strings.Split(plain.Body.String(), "\n")[3]+"\n" {
		t.Fatalf("locator page %d %v %q", rest.Code, rest.Header(), rest.Body.String())
	}
	if pages := f.bulkJSON("GET", "jobs/query/"+id+"/resultPages", ""); pages.Code != 404 { // resultPages is not built (D32-03)
		t.Fatalf("resultPages %d", pages.Code)
	}
}
