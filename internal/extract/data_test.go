package extract

import (
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"salescompel/internal/bundle"
)

func dataFixture(t *testing.T, f *fake) {
	t.Helper()
	p1, _ := os.ReadFile("testdata/query-page1.json")
	p2, _ := os.ReadFile("testdata/query-page2.json")
	f.handle("GET /services/data/v65.0/query", func(w http.ResponseWriter, r *http.Request) {
		w.Write(p1)
	})
	f.handle("GET /services/data/v65.0/query/", func(w http.ResponseWriter, r *http.Request) {
		w.Write(p2)
	})
}

func dataEnv(t *testing.T, f *fake) (*Client, *bundle.Writer, string) {
	t.Helper()
	retryDelay = 0
	c, err := NewClient(f.URL, "tok", "65.0", nil)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "out")
	w, err := bundle.NewWriter(dir, bundle.ManifestSource{Kind: "salesforce", APIVersion: "65.0"}, time.Unix(0, 0))
	if err != nil {
		t.Fatal(err)
	}
	return c, w, dir
}

func readCSVFile(t *testing.T, path string) [][]string {
	t.Helper()
	fh, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer fh.Close()
	recs, err := csv.NewReader(fh).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	return recs
}

var acct = Object{Name: "Account", Fields: []string{"Id", "Name", "AnnualRevenue", "IsBuyer", "Phone"}}

func TestExtractPaged(t *testing.T) {
	f := newFake(t)
	dataFixture(t, f)
	c, w, dir := dataEnv(t, f)
	res, err := ExtractObject(context.Background(), c, w, acct, "")
	if err != nil || res.Inaccessible != nil || res.Rows != 3 {
		t.Fatalf("%+v %v", res, err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	recs := readCSVFile(t, filepath.Join(dir, "data", "Account.csv"))
	want := [][]string{
		{"Id", "Name", "AnnualRevenue", "IsBuyer", "Phone"},
		{"001000000000001AAA", "Example One", "1250000.5", "false", ""},
		{"001000000000002AAA", "Example Two", "0", "true", "555-0100"},
		{"001000000000003AAA", "Example Three", "66.08", "false", ""},
	}
	if !reflect.DeepEqual(recs, want) {
		t.Fatalf("got %q", recs)
	}
}

func TestCellValues(t *testing.T) {
	f := newFake(t)
	f.handle("GET /services/data/v65.0/query", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"done":true,"records":[{"attributes":{"type":"X"},"Name":"a,\"b\"\nc é","Big":12345678901234567890.123,"Flag":false,"Gone":null,"When":"2026-01-01T00:00:00.000+0000","Rel":{"Name":"n"}}]}`)
	})
	c, w, dir := dataEnv(t, f)
	o := Object{Name: "X", Fields: []string{"Name", "Big", "Flag", "Gone", "When"}}
	if _, err := ExtractObject(context.Background(), c, w, o, ""); err != nil {
		t.Fatal(err)
	}
	w.Close()
	recs := readCSVFile(t, filepath.Join(dir, "data", "X.csv"))
	want := []string{"a,\"b\"\nc é", "12345678901234567890.123", "false", "", "2026-01-01T00:00:00.000+0000"}
	if len(recs) != 2 || !reflect.DeepEqual(recs[1], want) {
		t.Fatalf("got %q", recs)
	}
}

func TestEmptyObjectHeaderOnly(t *testing.T) {
	f := newFake(t)
	f.handle("GET /services/data/v65.0/query", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"totalSize":0,"done":true,"records":[]}`)
	})
	c, w, dir := dataEnv(t, f)
	res, err := ExtractObject(context.Background(), c, w, acct, "")
	if err != nil || res.Rows != 0 || res.Inaccessible != nil {
		t.Fatalf("%+v %v", res, err)
	}
	w.Close()
	recs := readCSVFile(t, filepath.Join(dir, "data", "Account.csv"))
	if len(recs) != 1 || len(recs[0]) != 5 {
		t.Fatalf("got %q", recs)
	}
}

func TestPage2ErrorMakesInaccessible(t *testing.T) {
	f := newFake(t)
	p1, _ := os.ReadFile("testdata/query-page1.json")
	f.handle("GET /services/data/v65.0/query", func(w http.ResponseWriter, r *http.Request) { w.Write(p1) })
	f.handle("GET /services/data/v65.0/query/", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(400)
		fmt.Fprint(w, `[{"message":"m","errorCode":"INVALID_QUERY_LOCATOR"}]`)
	})
	c, w, dir := dataEnv(t, f)
	res, err := ExtractObject(context.Background(), c, w, acct, "")
	if err != nil || res.Inaccessible == nil || res.Inaccessible.Reason != "INVALID_QUERY_LOCATOR" ||
		res.Inaccessible.Area != "data" || res.Inaccessible.Object != "Account" {
		t.Fatalf("%+v %v", res, err)
	}
	w.Close()
	if _, err := os.Stat(filepath.Join(dir, "data", "Account.csv")); !os.IsNotExist(err) {
		t.Fatalf("partial file remains: %v", err)
	}
}

func TestQueryTooLong(t *testing.T) {
	f := newFake(t)
	c, w, _ := dataEnv(t, f)
	o := Object{Name: "Account", Fields: []string{strings.Repeat("F", maxSOQL)}}
	res, err := ExtractObject(context.Background(), c, w, o, "")
	if err != nil || res.Inaccessible == nil || res.Inaccessible.Reason != "query too long" {
		t.Fatalf("%+v %v", res, err)
	}
	if len(f.calls()) != 0 {
		t.Fatalf("calls %v", f.calls())
	}
}

func TestUnauthorizedStops(t *testing.T) {
	f := newFake(t)
	f.handle("GET /services/data/v65.0/query", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(401)
		fmt.Fprint(w, `[{"message":"m","errorCode":"INVALID_SESSION_ID"}]`)
	})
	c, w, _ := dataEnv(t, f)
	res, err := ExtractObject(context.Background(), c, w, acct, "")
	if !errors.Is(err, ErrUnauthorized) || res.Inaccessible != nil {
		t.Fatalf("%+v %v", res, err)
	}
}

func TestBundleReadsBack(t *testing.T) {
	f := newFake(t)
	dataFixture(t, f)
	c, w, dir := dataEnv(t, f)
	if _, err := ExtractObject(context.Background(), c, w, acct, ""); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	in, err := bundle.Open([]string{dir}, bundle.DefaultLimits)
	if err != nil {
		t.Fatal(err)
	}
	defer in.Close()
	if len(in.Problems) != 0 {
		t.Fatalf("problems %v", in.Problems)
	}
	of := in.Objects["Account"]
	if of == nil {
		t.Fatalf("objects %v", in.Objects)
	}
	var rows [][]string
	if _, err := of.Rows(func(n int, rec []string) error {
		rows = append(rows, append([]string(nil), rec...))
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if len(rows) != 3 || rows[1][1] != "Example Two" || rows[2][2] != "66.08" {
		t.Fatalf("rows %q", rows)
	}
}

func TestCancelDuringBodyReturnsContextError(t *testing.T) {
	f := newFake(t)
	started := make(chan struct{})
	f.handle("GET /services/data/v65.0/query", func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"done":true,"records":[{"Id":"1"`)
		w.(http.Flusher).Flush()
		close(started)
		<-r.Context().Done()
	})
	c, w, _ := dataEnv(t, f)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		<-started
		cancel()
	}()
	res, err := ExtractObject(ctx, c, w, acct, "")
	if !errors.Is(err, context.Canceled) || res.Inaccessible != nil {
		t.Fatalf("%+v %v", res, err)
	}
}

// A broken paging chain may be the source's passing fault: it stops the
// object instead of marking it inaccessible, so a resume reads it again.
func TestBadPagingStops(t *testing.T) {
	cases := map[string]func(w http.ResponseWriter, r *http.Request){
		"empty next": func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, `{"done":false,"records":[]}`)
		},
		"repeated next": func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, `{"done":false,"nextRecordsUrl":"/services/data/v65.0/query/loop-1","records":[]}`)
		},
	}
	for name, h := range cases {
		t.Run(name, func(t *testing.T) {
			f := newFake(t)
			f.handle("GET /services/data/v65.0/query", h)
			f.handle("GET /services/data/v65.0/query/", h)
			c, w, _ := dataEnv(t, f)
			res, err := ExtractObject(context.Background(), c, w, acct, "")
			var ae *APIError
			if !errors.As(err, &ae) || ae.Code != "BAD_RESPONSE" || res.Inaccessible != nil {
				t.Fatalf("%+v %v", res, err)
			}
		})
	}
}

func TestCellStripsNUL(t *testing.T) {
	if got := cell("a\x00b\x00"); got != "ab" {
		t.Fatalf("%q", got)
	}
}

func TestQueryText(t *testing.T) {
	for _, tc := range []struct{ where, want string }{
		{"", "SELECT Id,Name FROM Account"},
		{"IsLatest = true", "SELECT Id,Name FROM Account WHERE IsLatest = true"},
	} {
		f := newFake(t)
		var q string
		f.handle("GET /services/data/v65.0/query", func(w http.ResponseWriter, r *http.Request) {
			q = r.URL.Query().Get("q")
			fmt.Fprint(w, `{"done":true,"records":[]}`)
		})
		c, w, _ := dataEnv(t, f)
		o := Object{Name: "Account", Fields: []string{"Id", "Name"}}
		if _, err := ExtractObject(context.Background(), c, w, o, tc.where); err != nil {
			t.Fatal(err)
		}
		if q != tc.want {
			t.Fatalf("q %q want %q", q, tc.want)
		}
	}
}
