package platform

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
)

func graph51(id string, subs ...CompositeSubrequest) CompositeGraph {
	return CompositeGraph{GraphID: id, CompositeRequest: subs}
}

func namedCreates(prefix string, n int, name string) []CompositeSubrequest {
	subs := make([]CompositeSubrequest, n)
	for i := range subs {
		subs[i] = sub31("POST", "sobjects/Account", fmt.Sprintf("%s%d", prefix, i), map[string]any{"Name": name})
	}
	return subs
}

func graphSuccess(out CompositeGraphResponse) []bool {
	got := []bool{}
	for _, g := range out.Graphs {
		got = append(got, g.IsSuccessful)
	}
	return got
}

func graphStatuses(g CompositeGraphResult) []int {
	got := []int{}
	for _, e := range g.GraphResponse.CompositeResponse {
		got = append(got, e.HTTPStatusCode)
	}
	return got
}

func bogusContact(ref string) CompositeSubrequest {
	return sub31("POST", "sobjects/Contact", ref, map[string]any{"Bogus": true})
}

func TestCompositeGraphLimits(t *testing.T) {
	s := testStore(t)
	a, _ := principals(t, s)
	ctx := context.Background()
	run := func(what string, graphs ...CompositeGraph) CompositeGraphResponse {
		t.Helper()
		out, err := s.CompositeGraph(ctx, a, CompositeGraphRequest{Graphs: graphs})
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
		return out
	}
	out := run("26", graph51("g1", namedCreates("n", 26, "P51 L26")...))
	if !out.Graphs[0].IsSuccessful || len(out.Graphs[0].GraphResponse.CompositeResponse) != 26 || countNamed(t, s, a, "P51 L26") != 26 {
		t.Fatalf("26 nodes: %+v", graphStatuses(out.Graphs[0]))
	}
	for _, st := range graphStatuses(out.Graphs[0]) {
		if st != 201 {
			t.Fatalf("26 nodes: status %d", st)
		}
	}
	out = run("500", graph51("g1", namedCreates("n", 500, "P51 L500")...))
	if !out.Graphs[0].IsSuccessful || countNamed(t, s, a, "P51 L500") != 500 {
		t.Fatal("500 nodes not committed")
	}
	var five []CompositeGraph
	for i := 0; i < 5; i++ {
		five = append(five, graph51(fmt.Sprintf("g%d", i), namedCreates("n", 100, "P51 L5x100")...))
	}
	out = run("5x100", five...)
	if !reflect.DeepEqual(graphSuccess(out), []bool{true, true, true, true, true}) || countNamed(t, s, a, "P51 L5x100") != 500 {
		t.Fatalf("5x100: %v", graphSuccess(out))
	}

	// D51-10: query and Collections nodes are item 404 and fail only their graph.
	out = run("sobject-only",
		graph51("g1", sub31("POST", "sobjects/Account", "a", map[string]any{"Name": "P51 gq"}), sub31("GET", seamQueryPath, "q", nil)),
		graph51("g2", sub31("POST", "composite/sobjects/Account", "r", map[string]any{"ids": []any{"001000000000000AAA"}, "fields": []any{"Nope__c"}})),
		graph51("g3", sub31("POST", "sobjects/Account", "ok", map[string]any{"Name": "P51 gok"})))
	if !reflect.DeepEqual(graphSuccess(out), []bool{false, false, true}) {
		t.Fatalf("sobject-only: %v", graphSuccess(out))
	}
	g1, g2 := out.Graphs[0].GraphResponse.CompositeResponse, out.Graphs[1].GraphResponse.CompositeResponse
	if entryCode(t, g1[0]) != "PROCESSING_HALTED" || g1[1].HTTPStatusCode != 404 || entryCode(t, g1[1]) != "NOT_FOUND" ||
		g2[0].HTTPStatusCode != 404 || entryCode(t, g2[0]) != "NOT_FOUND" {
		t.Fatalf("sobject-only entries: %+v %+v", g1, g2)
	}
	if countNamed(t, s, a, "P51 gq") != 0 || countNamed(t, s, a, "P51 gok") != 1 {
		t.Fatal("sobject-only rows")
	}

	// A planning error passed straight to executeGraph stays a 400.
	_, err := s.CompositeGraph(ctx, a, CompositeGraphRequest{Graphs: []CompositeGraph{
		graph51("g1", sub31("POST", "sobjects/Account", "acct", map[string]any{"Name": "P51 cross"})),
		graph51("g2", sub31("POST", "sobjects/Contact", "c", map[string]any{"LastName": "x", "AccountId": "@{acct.id}"})),
	}})
	wantInvalidComposite(t, "cross-graph reference", err)
	if countNamed(t, s, a, "P51 cross") != 0 {
		t.Fatal("cross-graph request wrote a row")
	}
}

func TestCompositeGraphIndependent(t *testing.T) {
	s := testStore(t)
	a, _ := principals(t, s)
	ctx := context.Background()
	out, err := s.CompositeGraph(ctx, a, CompositeGraphRequest{Graphs: []CompositeGraph{
		graph51("g1", sub31("POST", "sobjects/Account", "acct", map[string]any{"Name": "P51 g1"}),
			sub31("POST", "sobjects/Contact", "c1", map[string]any{"LastName": "P51 c1", "AccountId": "@{acct.id}"})),
		graph51("g2", sub31("POST", "sobjects/Account", "a2", map[string]any{"Name": "P51 g2"}), bogusContact("bad")),
		graph51("g3", sub31("POST", "sobjects/Account", "a3", map[string]any{"Name": "P51 g3"})),
	}})
	if err != nil {
		t.Fatal(err)
	}
	ids := []string{}
	for _, g := range out.Graphs {
		ids = append(ids, g.GraphID)
		for _, e := range g.GraphResponse.CompositeResponse {
			if e.HTTPHeaders == nil || len(e.HTTPHeaders) != 0 {
				t.Fatalf("headers: %+v", e)
			}
		}
	}
	if !reflect.DeepEqual(ids, []string{"g1", "g2", "g3"}) || !reflect.DeepEqual(graphSuccess(out), []bool{true, false, true}) {
		t.Fatalf("graphs: %v %v", ids, graphSuccess(out))
	}
	g2 := out.Graphs[1].GraphResponse.CompositeResponse
	if !reflect.DeepEqual(graphStatuses(out.Graphs[0]), []int{201, 201}) || !reflect.DeepEqual(graphStatuses(out.Graphs[1]), []int{400, 400}) ||
		!reflect.DeepEqual(graphStatuses(out.Graphs[2]), []int{201}) || entryCode(t, g2[0]) != "PROCESSING_HALTED" || entryCode(t, g2[1]) != "INVALID_FIELD" {
		t.Fatalf("entries: %+v", out)
	}
	if countNamed(t, s, a, "P51 g1") != 1 || countNamed(t, s, a, "P51 g3") != 1 || countNamed(t, s, a, "P51 g2") != 0 {
		t.Fatal("rows of independent graphs")
	}
	g1 := out.Graphs[0].GraphResponse.CompositeResponse
	contact := g1[1].Body.(map[string]any)["id"].(string)
	row, err := s.Read(ctx, a, "Contact", contact)
	if err != nil || row["AccountId"] != g1[0].Body.(map[string]any)["id"] {
		t.Fatalf("reference not resolved: %v %v", err, row)
	}
}

func TestCompositeGraphFailureLimit(t *testing.T) {
	s := testStore(t)
	a, _ := principals(t, s)
	ctx := context.Background()
	build := func(failing int, name string) CompositeGraphRequest {
		var req CompositeGraphRequest
		for i := 1; i <= failing; i++ {
			req.Graphs = append(req.Graphs, graph51(fmt.Sprintf("f%d", i), bogusContact("bad")))
		}
		req.Graphs = append(req.Graphs, graph51("last", sub31("POST", "sobjects/Account", "ok", map[string]any{"Name": name}), sub31("POST", "sobjects/Account", "ok2", map[string]any{"Name": name})))
		return req
	}
	out, err := s.CompositeGraph(ctx, a, build(15, "P51 halted"))
	if err != nil {
		t.Fatal(err)
	}
	for i, g := range out.Graphs {
		if g.IsSuccessful {
			t.Fatalf("graph %d succeeded", i)
		}
		for _, e := range g.GraphResponse.CompositeResponse {
			want := "INVALID_FIELD"
			if i == 15 {
				want = "PROCESSING_HALTED"
			}
			if e.HTTPStatusCode != 400 || entryCode(t, e) != want || e.ReferenceID == "" || len(e.HTTPHeaders) != 0 || e.HTTPHeaders == nil {
				t.Fatalf("graph %d entry: %+v, want 400 %s", i, e, want)
			}
		}
	}
	if len(out.Graphs[15].GraphResponse.CompositeResponse) != 2 || countNamed(t, s, a, "P51 halted") != 0 {
		t.Fatal("graph after 15 failures ran")
	}
	out, err = s.CompositeGraph(ctx, a, build(14, "P51 after 14"))
	if err != nil || !out.Graphs[14].IsSuccessful || !reflect.DeepEqual(graphStatuses(out.Graphs[14]), []int{201, 201}) || countNamed(t, s, a, "P51 after 14") != 2 {
		t.Fatalf("graph after 14 failures: %v %+v", err, out.Graphs[14])
	}
}

func TestCompositeGraphNodeResultsMatchComposite(t *testing.T) {
	s := testStore(t)
	a, _ := principals(t, s)
	ctx := context.Background()
	subs := []CompositeSubrequest{
		sub31("POST", "sobjects/Account", "acct", map[string]any{"Name": "P51 same"}),
		sub31("POST", "sobjects/Contact", "c", map[string]any{"LastName": "P51 same", "AccountId": "@{acct.id}"}),
	}
	comp, err := s.Composite(ctx, a, CompositeRequest{AllOrNone: true, CompositeRequest: subs})
	if err != nil {
		t.Fatal(err)
	}
	gr, err := s.CompositeGraph(ctx, a, CompositeGraphRequest{Graphs: []CompositeGraph{graph51("g", subs...)}})
	if err != nil {
		t.Fatal(err)
	}
	blank := func(r CompositeResponse) string {
		for i := range r.CompositeResponse {
			if m, ok := r.CompositeResponse[i].Body.(map[string]any); ok {
				m["id"] = ""
			}
		}
		return stringJSON(r)
	}
	if want, got := blank(comp), blank(gr.Graphs[0].GraphResponse); want != got {
		t.Fatalf("graph node results %s differ from composite %s", got, want)
	}
}

func TestCompositeGraphStorageFailure(t *testing.T) {
	s := testStore(t)
	a, _ := principals(t, s)
	ctx := context.Background()
	// run calls executeGraph in the tenant scope, with a request transaction
	// whose savepoints fail after the first `after`.
	run := func(name string, after int) (res CompositeGraphResponse, err error) {
		req := CompositeGraphRequest{Graphs: []CompositeGraph{
			graph51("g1", namedCreates("n", 1, name)...), graph51("g2", namedCreates("n", 1, name)...),
		}}
		err = s.within(ctx, a, func(st *Store, p Principal) error {
			var e error
			res, e = executeGraph(ctx, st, p, req, func(ctx context.Context) (pgx.Tx, error) {
				tx, e := st.begin(ctx)
				return &failingSavepointTx{Tx: tx, after: after}, e
			})
			return e
		})
		return res, err
	}
	// Control: the same setup writes both graphs when no savepoint fails.
	ok, err := run("P51 storage control", 10)
	if err != nil || !reflect.DeepEqual(graphSuccess(ok), []bool{true, true}) || countNamed(t, s, a, "P51 storage control") != 2 {
		t.Fatalf("control run: %v %+v", err, ok)
	}
	res, err := run("P51 storage", 1)
	var api *APIError
	if !errors.As(err, &api) || api.Status != 500 || api.Code != "SERVER_UNAVAILABLE" || len(res.Graphs) != 0 || countNamed(t, s, a, "P51 storage") != 0 {
		t.Fatalf("storage failure: %v %+v", err, res)
	}
}

// graphRaw posts a Composite Graph body through the real handler.
func graphRaw(f readFixture, method, body string) (int, string) {
	f.t.Helper()
	r := httptest.NewRequest(method, apiBase+"composite/graph", strings.NewReader(body))
	r.Header.Set("Authorization", "Bearer "+f.token)
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, r)
	return w.Code, w.Body.String()
}

func TestHTTPCompositeGraphLarge(t *testing.T) {
	f := newReadFixture(t)
	var gs []string
	for i := 0; i < 5; i++ {
		var nodes []string
		for j := 0; j < 100; j++ {
			nodes = append(nodes, graphNode("POST", "v65.0/sobjects/Account", fmt.Sprintf("n%d", j), `{"Name":"P51 http large"}`))
		}
		gs = append(gs, graphOf(fmt.Sprintf("g%d", i), nodes...))
	}
	start := time.Now()
	code, body := f.do("POST", "composite/graph", graphJSON(gs...), false)
	t.Logf("5 graphs of 100 nodes through the handler: %v", time.Since(start)) // recorded, never asserted
	graphs, _ := body.(map[string]any)["graphs"].([]any)
	if code != 200 || len(graphs) != 5 {
		t.Fatalf("large graph request: %d %v", code, body)
	}
	for _, g := range graphs {
		if g.(map[string]any)["isSuccessful"] != true {
			t.Fatalf("graph failed: %v", g)
		}
	}
	_, q := f.query("SELECT COUNT() FROM Account WHERE Name = 'P51 http large'")
	if q.(map[string]any)["totalSize"] != float64(500) {
		t.Fatalf("rows: %v", q)
	}
}

func TestHTTPCompositeGraph(t *testing.T) {
	f := newReadFixture(t)
	code, raw := graphRaw(f, "POST", graphJSON(graphOf("g1", create("a", "P51 http")), graphOf("g2", create("a", "P51 http"))))
	if code != 200 || !strings.HasPrefix(raw, `{"graphs":[{"graphId":`) {
		t.Fatalf("graph: %d %s", code, raw)
	}
	if i, j, k := strings.Index(raw, `"graphId"`), strings.Index(raw, `"graphResponse"`), strings.Index(raw, `"isSuccessful"`); !(i < j && j < k) {
		t.Fatalf("key order: %s", raw)
	}
	var parsed struct {
		Graphs []struct {
			GraphResponse map[string]json.RawMessage `json:"graphResponse"`
		} `json:"graphs"`
	}
	if err := json.Unmarshal([]byte(raw), &parsed); err != nil || len(parsed.Graphs) != 2 {
		t.Fatalf("parse: %v %s", err, raw)
	}
	for _, g := range parsed.Graphs {
		if _, ok := g.GraphResponse["compositeResponse"]; !ok || len(g.GraphResponse) != 1 {
			t.Fatalf("graphResponse keys: %v", g.GraphResponse)
		}
	}
	c, body := f.do("POST", "composite/batch", `{}`, false)
	wantFailure(t, "batch without batchRequests", c, body, 400, "INVALID_COMPOSITE_REQUEST")
	c, body = f.do("GET", "composite/graph", "", false)
	wantFailure(t, "GET graph", c, body, 405, "METHOD_NOT_ALLOWED")
	c, body = f.do("POST", "composite/graph", "{", false)
	wantFailure(t, "bad JSON", c, body, 400, "JSON_PARSER_ERROR")
	contact := graphNode("POST", "v65.0/sobjects/Contact", "c", `{"LastName":"x","AccountId":"@{acct.id}"}`)
	c, body = f.do("POST", "composite/graph", graphJSON(graphOf("g1", create("acct", "P51 http cross")), graphOf("g2", contact)), false)
	wantFailure(t, "cross-graph", c, body, 400, "INVALID_COMPOSITE_REQUEST")
	_, q := f.query("SELECT COUNT() FROM Account WHERE Name = 'P51 http cross'")
	if q.(map[string]any)["totalSize"] != float64(0) {
		t.Fatalf("cross-graph rows: %v", q)
	}
}
