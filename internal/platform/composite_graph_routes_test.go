package platform

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
)

// Read, update, upsert and delete nodes answer in a graph exactly as the same
// subrequests do in Composite with allOrNone. Each run gets its own account
// and upsert key; the comparison swaps them. spec: Plan 51, Graph execution
func TestCompositeGraphRecordRoutesMatchComposite(t *testing.T) {
	s := testStore(t)
	a, _ := principals(t, s)
	ctx := context.Background()
	subs := func(id, key string) []CompositeSubrequest {
		return []CompositeSubrequest{
			sub31("GET", "sobjects/Account/"+id+"?fields=Name", "read", nil),
			sub31("PATCH", "sobjects/Account/"+id, "update", map[string]any{"Name": "P51 routes renamed"}),
			sub31("PATCH", "sobjects/Account/Compat_Key__c/"+key, "upsert", map[string]any{"Name": "P51 routes upsert"}),
			sub31("DELETE", "sobjects/Account/"+id, "delete", nil),
		}
	}
	account := func() string {
		id, err := s.Create(ctx, a, "Account", map[string]any{"Name": "P51 routes"})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	c, g := account(), account()
	comp, err := s.Composite(ctx, a, CompositeRequest{AllOrNone: true, CompositeRequest: subs(c, "p51-routes-c-"+a.Tenant)})
	if err != nil {
		t.Fatal(err)
	}
	gr, err := s.CompositeGraph(ctx, a, CompositeGraphRequest{Graphs: []CompositeGraph{graph51("g", subs(g, "p51-routes-g-"+a.Tenant)...)}})
	if err != nil || len(gr.Graphs) != 1 || !gr.Graphs[0].IsSuccessful {
		t.Fatalf("graph: %v %+v", err, gr)
	}
	if got := graphStatuses(gr.Graphs[0]); !reflect.DeepEqual(got, []int{200, 204, 201, 204}) {
		t.Fatalf("graph statuses: %v", got)
	}
	blank := func(r CompositeResponse) {
		if m, ok := r.CompositeResponse[2].Body.(map[string]any); ok {
			m["id"] = ""
		}
	}
	blank(comp)
	blank(gr.Graphs[0].GraphResponse)
	want := strings.ReplaceAll(stringJSON(comp), c, g)
	if got := stringJSON(gr.Graphs[0].GraphResponse); got != want {
		t.Fatalf("graph node results %s differ from composite %s", got, want)
	}
	if countNamed(t, s, a, "P51 routes upsert") != 2 || countNamed(t, s, a, "P51 routes renamed") != 0 {
		t.Fatal("rows after record routes")
	}
}

// Graph nodes keep Plan 31's httpHeaders rules (D51-13): an empty object is
// accepted, a reserved header is a request error, and any other header fails
// the node as in Composite. spec: Plan 51, D51-13
func TestCompositeGraphNodeHeaders(t *testing.T) {
	s := testStore(t)
	a, _ := principals(t, s)
	ctx := context.Background()
	node := func(name string, headers map[string]string) CompositeSubrequest {
		sub := sub31("POST", "sobjects/Account", "a", map[string]any{"Name": name})
		sub.HTTPHeaders = headers
		return sub
	}
	gr, err := s.CompositeGraph(ctx, a, CompositeGraphRequest{Graphs: []CompositeGraph{graph51("g", node("P51 hdr empty", map[string]string{}))}})
	if err != nil || !gr.Graphs[0].IsSuccessful || countNamed(t, s, a, "P51 hdr empty") != 1 {
		t.Fatalf("empty httpHeaders: %v %+v", err, gr)
	}
	_, err = s.CompositeGraph(ctx, a, CompositeGraphRequest{Graphs: []CompositeGraph{graph51("g", node("P51 hdr reserved", map[string]string{"Content-Type": "text/plain"}))}})
	var api *APIError
	if !errors.As(err, &api) || api.Status != 400 || api.Code != "INVALID_COMPOSITE_REQUEST" || countNamed(t, s, a, "P51 hdr reserved") != 0 {
		t.Fatalf("reserved header: %v", err)
	}
	other := map[string]string{"If-Match": "x"}
	comp, err := s.Composite(ctx, a, CompositeRequest{AllOrNone: true, CompositeRequest: []CompositeSubrequest{node("P51 hdr other", other)}})
	if err != nil {
		t.Fatal(err)
	}
	gr, err = s.CompositeGraph(ctx, a, CompositeGraphRequest{Graphs: []CompositeGraph{graph51("g", node("P51 hdr other", other))}})
	if err != nil || gr.Graphs[0].IsSuccessful {
		t.Fatalf("unsupported header: %v %+v", err, gr)
	}
	if want, got := stringJSON(comp), stringJSON(gr.Graphs[0].GraphResponse); want != got {
		t.Fatalf("unsupported header %s differs from composite %s", got, want)
	}
	if countNamed(t, s, a, "P51 hdr other") != 0 {
		t.Fatal("node with unsupported header wrote a row")
	}
}

// A method that the sObject path does not serve is not a supported graph
// node route (g1s), so it answers item 404 and fails its graph, where
// Composite answers 405. spec: Plan 51, D51-10
func TestCompositeGraphWrongMethod(t *testing.T) {
	s := testStore(t)
	a, _ := principals(t, s)
	ctx := context.Background()
	wrong := sub31("GET", "sobjects/Account", "w", nil)
	comp, err := s.Composite(ctx, a, CompositeRequest{CompositeRequest: []CompositeSubrequest{wrong}})
	if err != nil || comp.CompositeResponse[0].HTTPStatusCode != 405 {
		t.Fatalf("composite: %v %+v", err, comp)
	}
	gr, err := s.CompositeGraph(ctx, a, CompositeGraphRequest{Graphs: []CompositeGraph{
		graph51("g1", sub31("POST", "sobjects/Account", "a", map[string]any{"Name": "P51 wrong method"}), wrong),
	}})
	if err != nil || gr.Graphs[0].IsSuccessful || !reflect.DeepEqual(graphStatuses(gr.Graphs[0]), []int{400, 404}) {
		t.Fatalf("graph: %v %+v", err, gr)
	}
	if code := entryCode(t, gr.Graphs[0].GraphResponse.CompositeResponse[1]); code != "NOT_FOUND" {
		t.Fatalf("wrong method code: %s", code)
	}
	if countNamed(t, s, a, "P51 wrong method") != 0 {
		t.Fatal("failed graph wrote a row")
	}
}

// GET, POST and DELETE on the external-ID path are not routes (only PATCH
// upserts there), so a graph node answers item 404 NOT_FOUND and fails its
// graph, as the same subrequest does in Composite. spec: Plan 51, D51-10
func TestCompositeGraphExternalIDPathMethods(t *testing.T) {
	s := testStore(t)
	a, _ := principals(t, s)
	ctx := context.Background()
	for _, m := range []string{"GET", "POST", "DELETE"} {
		var body map[string]any
		if m == "POST" {
			body = map[string]any{"Name": "P51 extid body"}
		}
		ext := sub31(m, "sobjects/Account/Compat_Key__c/p51-extid-"+a.Tenant, "x", body)
		comp, err := s.Composite(ctx, a, CompositeRequest{CompositeRequest: []CompositeSubrequest{ext}})
		if err != nil || comp.CompositeResponse[0].HTTPStatusCode != 404 {
			t.Fatalf("%s composite: %v %+v", m, err, comp)
		}
		name := "P51 extid " + m
		gr, err := s.CompositeGraph(ctx, a, CompositeGraphRequest{Graphs: []CompositeGraph{
			graph51("g1", sub31("POST", "sobjects/Account", "a", map[string]any{"Name": name}), ext),
		}})
		if err != nil || len(gr.Graphs) != 1 || gr.Graphs[0].IsSuccessful || !reflect.DeepEqual(graphStatuses(gr.Graphs[0]), []int{400, 404}) {
			t.Fatalf("%s graph: %v %+v", m, err, gr)
		}
		if code := entryCode(t, gr.Graphs[0].GraphResponse.CompositeResponse[1]); code != "NOT_FOUND" {
			t.Fatalf("%s code: %s", m, code)
		}
		if countNamed(t, s, a, name) != 0 || countNamed(t, s, a, "P51 extid body") != 0 {
			t.Fatalf("%s: failed graph wrote a row", m)
		}
	}
}
