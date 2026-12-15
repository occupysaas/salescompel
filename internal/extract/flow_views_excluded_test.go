package extract

import (
	"context"
	"net/http"
	"reflect"
	"testing"
)

// TestFlowViewsNotExtracted: the flow views are on the skip list, so an
// extract leaves them out even where describe global gives no retrieveable
// key, from a Salesforce org and from SalesCompel alike.
func TestFlowViewsNotExtracted(t *testing.T) {
	f := newFake(t)
	f.handle("GET /services/data/v65.0/sobjects", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"sobjects":[
			{"name":"Keep","queryable":true},
			{"name":"FlowDefinitionView","queryable":true},
			{"name":"FlowVersionView","queryable":true}]}`))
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
		if want := []string{"FlowDefinitionView", "FlowVersionView"}; !reflect.DeepEqual(dropped, want) {
			t.Fatalf("%s: dropped %v want %v", kind, dropped, want)
		}
	}
	if _, err := ListObjects(context.Background(), c, []string{"FlowVersionView"}); err == nil {
		t.Fatal("FlowVersionView extractable by name")
	}
}
