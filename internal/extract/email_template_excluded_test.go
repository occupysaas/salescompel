package extract

import (
	"context"
	"net/http"
	"reflect"
	"testing"
)

// TestExtractSkipsEmailTemplate: templates move as metadata (Plan 79), so an
// extract leaves EmailTemplate out, from a Salesforce org and from
// SalesCompel alike, and refuses it by name.
func TestExtractSkipsEmailTemplate(t *testing.T) {
	f := newFake(t)
	f.handle("GET /services/data/v65.0/sobjects", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"sobjects":[
			{"name":"Keep","queryable":true},
			{"name":"EmailTemplate","queryable":true}]}`))
	})
	c := mustClient(t, f, "t")
	for _, kind := range []string{"salesforce", "salescompel"} {
		names, dropped, err := listObjects(context.Background(), c, nil, kind)
		if err != nil {
			t.Fatal(kind, err)
		}
		if want := []string{"Keep"}; !reflect.DeepEqual(names, want) {
			t.Fatalf("%s: got %v want %v", kind, names, want)
		}
		if want := []string{"EmailTemplate"}; !reflect.DeepEqual(dropped, want) {
			t.Fatalf("%s: dropped %v want %v", kind, dropped, want)
		}
	}
	if _, err := ListObjects(context.Background(), c, []string{"EmailTemplate"}); err == nil {
		t.Fatal("EmailTemplate extractable by name")
	}
}
