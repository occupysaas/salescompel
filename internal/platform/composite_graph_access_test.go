package platform

import (
	"context"
	"testing"
)

func graphEntries(t *testing.T, body any) [][]map[string]any {
	t.Helper()
	graphs, _ := body.(map[string]any)["graphs"].([]any)
	out := [][]map[string]any{}
	for _, g := range graphs {
		gm, _ := g.(map[string]any)
		if gm["isSuccessful"] != false {
			t.Fatalf("graph succeeded: %v", gm)
		}
		out = append(out, compositeEntries(t, gm["graphResponse"]))
	}
	return out
}

// Same access on every path: an unreadable object answers like an unknown
// one, and another tenant's record like an unknown ID.
func TestCompositeGraphPermissions(t *testing.T) {
	f := newReadFixture(t)
	f.profile("Standard User")
	f.revoke("Standard User", "Account")
	body := graphJSON(
		graphOf("g1", graphNode("GET", "v65.0/sobjects/Account/"+f.account, "a", "")),
		graphOf("g2", graphNode("GET", "v65.0/sobjects/Nope__c/"+f.account, "a", "")))
	code, out := f.do("POST", "composite/graph", body, false)
	if code != 200 {
		t.Fatalf("graph: %d %v", code, out)
	}
	gs := graphEntries(t, out)
	if len(gs) != 2 || gs[0][0]["httpStatusCode"] != float64(404) || stringJSON(gs[0][0]["body"]) != stringJSON(gs[1][0]["body"]) {
		t.Fatalf("hidden object differs from unknown object: %v", out)
	}
	if code, _ := failure(gs[0][0]["body"]); code != "NOT_FOUND" {
		t.Fatalf("hidden object: %v", gs[0][0])
	}

	s := f.s
	_, b := principals(t, s)
	ctx := context.Background()
	res, err := s.CompositeGraph(ctx, b, CompositeGraphRequest{Graphs: []CompositeGraph{
		graph51("other", sub31("GET", "sobjects/Account/"+f.account, "a", nil)),
		graph51("unknown", sub31("GET", "sobjects/Account/001000000000999AAA", "a", nil)),
	}})
	if err != nil {
		t.Fatal(err)
	}
	other, unknown := res.Graphs[0].GraphResponse.CompositeResponse[0], res.Graphs[1].GraphResponse.CompositeResponse[0]
	if res.Graphs[0].IsSuccessful || other.HTTPStatusCode != 404 || entryCode(t, other) != "NOT_FOUND" || stringJSON(other.Body) != stringJSON(unknown.Body) {
		t.Fatalf("other tenant's record %+v differs from unknown %+v", other, unknown)
	}
}

// Regression pin: Composite resources never nest, in /composite or in a graph.
func TestCompositeNoNesting(t *testing.T) {
	s := testStore(t)
	a, _ := principals(t, s)
	ctx := context.Background()
	nested := []CompositeSubrequest{
		sub31("POST", "composite", "c", map[string]any{"compositeRequest": []any{}}),
		sub31("POST", "composite/graph", "g", map[string]any{"graphs": []any{}}),
		sub31("POST", "composite/batch", "b", map[string]any{"batchRequests": []any{}}),
	}
	out, err := s.Composite(ctx, a, partial(nested...))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range out.CompositeResponse {
		if e.HTTPStatusCode != 404 || entryCode(t, e) != "NOT_FOUND" {
			t.Fatalf("nested in /composite: %+v", e)
		}
	}
	var graphs []CompositeGraph
	for _, sub := range nested {
		graphs = append(graphs, graph51("g"+sub.ReferenceID, sub))
	}
	res, err := s.CompositeGraph(ctx, a, CompositeGraphRequest{Graphs: graphs})
	if err != nil {
		t.Fatal(err)
	}
	for _, g := range res.Graphs {
		e := g.GraphResponse.CompositeResponse[0]
		if g.IsSuccessful || e.HTTPStatusCode != 404 || entryCode(t, e) != "NOT_FOUND" {
			t.Fatalf("nested in a graph: %+v", g)
		}
	}
	batch, err := s.CompositeBatch(ctx, a, CompositeBatchRequest{BatchRequests: nested})
	if err != nil {
		t.Fatal(err)
	}
	if len(batch.Results) != len(nested) || !batch.HasErrors {
		t.Fatalf("nested in a batch: %+v", batch)
	}
	for _, r := range batch.Results {
		if r.StatusCode != 404 || batchCode(t, r) != "NOT_FOUND" {
			t.Fatalf("nested in a batch: %+v", r)
		}
	}
}
