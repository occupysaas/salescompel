package extract

import (
	"context"
	"net/http"
	"os"
	"reflect"
	"strings"
	"testing"
)

func serveFile(t *testing.T, f *fake, pattern, file string) {
	t.Helper()
	b, err := os.ReadFile("testdata/" + file)
	if err != nil {
		t.Fatal(err)
	}
	f.handle(pattern, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write(b)
	})
}

func TestListObjectsSkips(t *testing.T) {
	f := newFake(t)
	serveFile(t, f, "GET /services/data/v65.0/sobjects", "describe-global.json")
	got, err := ListObjects(context.Background(), mustClient(t, f, "t"), nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range got {
		for _, bad := range []string{"AccountShare", "AccountHistory", "AccountFeed", "AccountChangeEvent",
			"Ping__e", "Setting__mdt", "Ext__x", "Big__b", "AccountTag", "AggregateResult",
			"ActiveProfileMetric", "Seg__dlm"} {
			if g == bad {
				t.Errorf("%s not skipped", g)
			}
		}
	}
	for _, want := range []string{"Account", "Contact", "Custom__c"} {
		found := false
		for _, g := range got {
			found = found || g == want
		}
		if !found {
			t.Errorf("%s missing from %v", want, got)
		}
	}
	for i := 1; i < len(got); i++ {
		if got[i-1] > got[i] {
			t.Errorf("not sorted: %v", got)
		}
	}
}

func TestListObjectsRetrieveable(t *testing.T) {
	f := newFake(t)
	f.handle("GET /services/data/v65.0/sobjects", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"sobjects":[
			{"name":"Keep","queryable":true},
			{"name":"Explicit","queryable":true,"retrieveable":true},
			{"name":"EntityDefinition","queryable":true,"retrieveable":false},
			{"name":"RecentlyViewed","queryable":true}]}`))
	})
	got, err := ListObjects(context.Background(), mustClient(t, f, "t"), nil)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"Explicit", "Keep"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestListObjectsOnly(t *testing.T) {
	f := newFake(t)
	serveFile(t, f, "GET /services/data/v65.0/sobjects", "describe-global.json")
	c := mustClient(t, f, "t")
	got, err := ListObjects(context.Background(), c, []string{"account"})
	if err != nil || !reflect.DeepEqual(got, []string{"Account"}) {
		t.Fatalf("got %v, %v", got, err)
	}
	if _, err := ListObjects(context.Background(), c, []string{"Nope"}); err == nil || !strings.Contains(err.Error(), "Nope") {
		t.Fatalf("err = %v", err)
	}
}

func TestDescribeFields(t *testing.T) {
	f := newFake(t)
	serveFile(t, f, "GET /services/data/v65.0/sobjects/Account/describe", "describe-account.json")
	serveFile(t, f, "GET /services/data/v65.0/sobjects/ContentVersion/describe", "describe-contentversion.json")
	c := mustClient(t, f, "t")
	o, err := Describe(context.Background(), c, "Account")
	if err != nil {
		t.Fatal(err)
	}
	idx := map[string]int{}
	for i, n := range o.Fields {
		idx[n] = i
	}
	if _, ok := idx["BillingAddress"]; ok {
		t.Error("BillingAddress kept")
	}
	if _, ok := idx["BillingStreet"]; !ok {
		t.Error("BillingStreet missing")
	}
	if o.Fields[0] != "Id" || idx["Name"] > idx["BillingStreet"] || idx["BillingStreet"] > idx["Phone"] {
		t.Errorf("order not kept: %v", o.Fields)
	}
	cv, err := Describe(context.Background(), c, "ContentVersion")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(cv.Base64, []string{"VersionData"}) {
		t.Errorf("Base64 = %v", cv.Base64)
	}
	for _, n := range cv.Fields {
		if n == "VersionData" {
			t.Error("VersionData in Fields")
		}
	}
}

func TestListObjectsSourceKind(t *testing.T) {
	serve := func(f *fake) {
		f.handle("GET /services/data/v65.0/sobjects", func(w http.ResponseWriter, r *http.Request) {
			w.Write([]byte(`{"sobjects":[
				{"name":"Account","queryable":true},
				{"name":"OpportunityHistory","queryable":true},
				{"name":"AccountShare","queryable":true},
				{"name":"AccountFeed","queryable":true},
				{"name":"AuthSession","queryable":true},
				{"name":"NotQueryableShare","queryable":false}]}`))
		})
	}
	for _, tc := range []struct {
		kind           string
		names, dropped []string
	}{
		{"salesforce", []string{"Account"}, []string{"AccountFeed", "AccountShare", "AuthSession", "OpportunityHistory"}},
		{"salescompel", []string{"Account", "OpportunityHistory"}, []string{"AccountFeed", "AccountShare", "AuthSession"}},
	} {
		f := newFake(t)
		serve(f)
		names, dropped, err := listObjects(context.Background(), mustClient(t, f, "t"), nil, tc.kind)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(names, tc.names) || !reflect.DeepEqual(dropped, tc.dropped) {
			t.Errorf("%s: names %v dropped %v", tc.kind, names, dropped)
		}
	}
}

func TestRunDeclaresSkippedObjects(t *testing.T) {
	for _, kind := range []string{"salesforce", "salescompel"} {
		o := newOrg(t)
		opts := runOpts(t.TempDir())
		opts.NoMetadata, opts.SourceKind = true, kind
		if _, err := Run(context.Background(), o.client(t), opts); err != nil {
			t.Fatal(err)
		}
		b, err := os.ReadFile(opts.Out + "/manifest.json")
		if err != nil {
			t.Fatal(err)
		}
		has := strings.Contains(string(b), "not extracted: share, history or feed object")
		if has != (kind == "salescompel") {
			t.Errorf("%s: declared=%v\n%s", kind, has, b)
		}
	}
}
