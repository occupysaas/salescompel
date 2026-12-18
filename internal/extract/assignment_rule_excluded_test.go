package extract

import (
	"context"
	"net/http"
	"reflect"
	"testing"
)

// TestExtractSkipsAssignmentRule: AssignmentRule is on the skip list (Plan
// 76), so an extract leaves it out of a Salesforce org and of SalesCompel
// alike, and it can't be extracted by name.
func TestExtractSkipsAssignmentRule(t *testing.T) {
	f := newFake(t)
	f.handle("GET /services/data/v65.0/sobjects", func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`{"sobjects":[
			{"name":"Keep","queryable":true},
			{"name":"AssignmentRule","queryable":true}]}`))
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
		if want := []string{"AssignmentRule"}; !reflect.DeepEqual(dropped, want) {
			t.Fatalf("%s: dropped %v want %v", kind, dropped, want)
		}
	}
	if _, err := ListObjects(context.Background(), c, []string{"AssignmentRule"}); err == nil {
		t.Fatal("AssignmentRule extractable by name")
	}
}
