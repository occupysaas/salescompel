package platform

import (
	"errors"
	"fmt"
	"strings"
	"testing"
)

func graphJSON(graphs ...string) string { return `{"graphs":[` + strings.Join(graphs, ",") + `]}` }

func graphOf(id string, nodes ...string) string {
	return `{"graphId":"` + id + `","compositeRequest":[` + strings.Join(nodes, ",") + `]}`
}

func graphNode(method, path, ref, body string) string {
	n := `{"method":"` + method + `","url":"/services/data/` + path + `","referenceId":"` + ref + `"`
	if body != "" {
		n += `,"body":` + body
	}
	return n + `}`
}

func create(ref, name string) string {
	return graphNode("POST", "v65.0/sobjects/Account", ref, `{"Name":"`+name+`"}`)
}

func graphCreates(prefix string, n int) []string {
	nodes := make([]string, n)
	for i := range nodes {
		nodes[i] = create(fmt.Sprintf("%s%d", prefix, i), "G")
	}
	return nodes
}

// graphChain is an Account, then n-1 Contacts each referencing the one before.
func graphChain(n int) []string {
	nodes := []string{create("n0", "Chain")}
	for i := 1; i < n; i++ {
		body := fmt.Sprintf(`{"LastName":"x","AccountId":"@{n%d.id}"}`, i-1)
		nodes = append(nodes, graphNode("POST", "v65.0/sobjects/Contact", fmt.Sprintf("n%d", i), body))
	}
	return nodes
}

// kindNodes creates one node per kind K<i>__c for i in from..to.
func kindNodes(prefix string, from, to int) []string {
	var nodes []string
	for i := from; i <= to; i++ {
		nodes = append(nodes, graphNode("POST", fmt.Sprintf("v65.0/sobjects/K%d__c", i), fmt.Sprintf("%s%d", prefix, i), `{"Name":"k"}`))
	}
	return nodes
}

// fifteenKinds spreads K1__c..K15__c over three graphs, each node twice.
func fifteenKinds(extra ...string) []string {
	g1 := append(kindNodes("a", 1, 5), kindNodes("b", 1, 5)...)
	g2 := append(kindNodes("a", 6, 10), kindNodes("b", 6, 10)...)
	g3 := append(append(kindNodes("a", 11, 15), kindNodes("b", 11, 15)...), extra...)
	return []string{graphOf("g1", g1...), graphOf("g2", g2...), graphOf("g3", g3...)}
}

func TestDecodeCompositeGraph(t *testing.T) {
	manyGraphs := func(n int) string {
		gs := make([]string, n)
		for i := range gs {
			gs[i] = graphOf(fmt.Sprintf("g%d", i), create("a", "G"))
		}
		return graphJSON(gs...)
	}
	contact := graphNode("POST", "v65.0/sobjects/Contact", "c", `{"LastName":"x","AccountId":"@{acct.id}"}`)
	query := graphNode("GET", "v65.0/query?q=SELECT+Id+FROM+Account", "q", "")
	coll := graphNode("POST", "v65.0/composite/sobjects", "coll", `{"records":[{"attributes":{"type":"Account"},"Name":"x"}]}`)
	k1 := "001000000000000AAA"
	thirteen := append(kindNodes("a", 1, 13),
		graphNode("GET", "v65.0/sobjects/K1__c/"+k1, "byMethod", ""),
		graphNode("POST", "v64.0/sobjects/K1__c", "byVersion", `{"Name":"k"}`))
	accepted := map[string]string{
		"same-ref-two-graphs": graphJSON(graphOf("g1", create("a", "A")), graphOf("g2", create("a", "B"))),
		"reference":           graphJSON(graphOf("g1", create("acct", "A"), contact)),
		"75-graphs":           manyGraphs(75),
		"26-nodes":            graphJSON(graphOf("g1", graphCreates("n", 26)...)),
		"500-nodes":           graphJSON(graphOf("g1", graphCreates("n", 500)...)),
		"depth-15":            graphJSON(graphOf("g1", graphChain(15)...)),
		"query-and-coll":      graphJSON(graphOf("g1", query, coll)),
		"15-kinds":            graphJSON(fifteenKinds()...),
		"15-kinds-method-ver": graphJSON(graphOf("g1", thirteen...)),
	}
	for name, input := range accepted {
		t.Run("ok-"+name, func(t *testing.T) {
			if _, err := decodeCompositeGraph(strings.NewReader(input)); err != nil {
				t.Fatal(err)
			}
		})
	}
	req, err := decodeCompositeGraph(strings.NewReader(accepted["query-and-coll"]))
	if err != nil {
		t.Fatal(err)
	}
	plans, err := planGraph(req)
	if err != nil || len(plans) != 1 || plans[0][0].route.kind != routeUnsupported || plans[0][1].route.kind != routeUnsupported {
		t.Fatalf("query and Collections nodes must plan as routeUnsupported: %+v %v", plans, err)
	}

	valid := graphJSON(graphOf("g1", create("a", "A")))
	parser := "JSON_PARSER_ERROR"
	compo := "INVALID_COMPOSITE_REQUEST"
	rejected := map[string]struct{ input, code string }{
		"empty-object":   {`{}`, compo},
		"no-graphs":      {`{"graphs":[]}`, compo},
		"null-graphs":    {`{"graphs":null}`, compo},
		"null-graph":     {`{"graphs":[null]}`, compo},
		"top-allOrNone":  {strings.Replace(valid, `{"graphs"`, `{"allOrNone":true,"graphs"`, 1), compo},
		"top-private":    {strings.Replace(valid, `{"graphs"`, `{"private_marker":1,"graphs"`, 1), compo},
		"graph-collate":  {strings.Replace(valid, `"graphId"`, `"collateSubrequests":false,"graphId"`, 1), compo},
		"no-graphId":     {strings.Replace(valid, `"graphId":"g1",`, ``, 1), compo},
		"graphId-empty":  {strings.Replace(valid, `"g1"`, `""`, 1), compo},
		"graphId-bad":    {strings.Replace(valid, `"g1"`, `"bad-id"`, 1), compo},
		"graphId-number": {strings.Replace(valid, `"g1"`, `123`, 1), compo},
		"graphId-dup":    {graphJSON(graphOf("g1", create("a", "A")), graphOf("g1", create("a", "B"))), compo},
		"no-nodes":       {graphJSON(graphOf("g1")), compo},
		"76-graphs":      {manyGraphs(76), compo},
		"501-nodes":      {graphJSON(graphOf("g1", graphCreates("n", 501)...)), compo},
		"300-plus-201":   {graphJSON(graphOf("g1", graphCreates("n", 300)...), graphOf("g2", graphCreates("n", 201)...)), compo},
		"depth-16":       {graphJSON(graphOf("g1", graphChain(16)...)), compo},
		"16-kinds":       {graphJSON(graphOf("g1", kindNodes("a", 1, 8)...), graphOf("g2", kindNodes("a", 9, 16)...)), compo},
		"15-kinds-patch": {graphJSON(fifteenKinds(graphNode("PATCH", "v65.0/sobjects/K1__c/"+k1, "patch", `{"Name":"k"}`))...), compo},
		"15-kinds-ver":   {graphJSON(fifteenKinds(graphNode("POST", "v64.0/sobjects/K1__c", "ver", `{"Name":"k"}`))...), compo},
		"15-kinds-query": {graphJSON(fifteenKinds(query)...), compo},
		"15-kinds-case":  {graphJSON(fifteenKinds(graphNode("POST", "v65.0/sobjects/k1__c", "lower", `{"Name":"k"}`))...), compo},
		"cross-graph":    {graphJSON(graphOf("g1", create("acct", "A")), graphOf("g2", contact)), compo},
		"forward-ref":    {graphJSON(graphOf("g1", contact, create("acct", "A"))), compo},
		"dup-ref":        {graphJSON(graphOf("g1", create("a", "A"), create("a", "B"))), compo},
		"bad-ref":        {graphJSON(graphOf("g1", create("bad-ref", "A"))), parser},
		"bad-json":       {`{`, parser},
		"trailing":       {valid + ` {}`, parser},
	}
	for name, c := range rejected {
		t.Run("reject-"+name, func(t *testing.T) {
			_, err := decodeCompositeGraph(strings.NewReader(c.input))
			var api *APIError
			if !errors.As(err, &api) || api.Status != 400 || api.Code != c.code || strings.Contains(api.Message, "private_marker") {
				t.Fatalf("got %v, want 400 %s", err, c.code)
			}
		})
	}
}

// planGraph holds the limits also for a request that skipped the decoder.
func TestPlanGraphDirect(t *testing.T) {
	g := func(id string, n int) CompositeGraph {
		return CompositeGraph{GraphID: id, CompositeRequest: seamCreates(n)}
	}
	if _, err := planGraph(CompositeGraphRequest{Graphs: []CompositeGraph{g("g1", 26)}}); err != nil {
		t.Fatalf("26 nodes: %v", err)
	}
	for name, req := range map[string]CompositeGraphRequest{
		"none":       {},
		"dup-id":     {Graphs: []CompositeGraph{g("g1", 1), g("g1", 1)}},
		"bad-id":     {Graphs: []CompositeGraph{g("bad-id", 1)}},
		"501-nodes":  {Graphs: []CompositeGraph{g("g1", 300), g("g2", 201)}},
		"empty-node": {Graphs: []CompositeGraph{g("g1", 0)}},
		"76-graphs":  {Graphs: manyDirect(76)},
		"16-kinds":   {Graphs: []CompositeGraph{{GraphID: "g1", CompositeRequest: kindSubs(16)}}},
		"depth-16":   {Graphs: []CompositeGraph{{GraphID: "g1", CompositeRequest: seamChain("n", 16)}}},
	} {
		_, err := planGraph(req)
		wantInvalidComposite(t, name, err)
	}
}

func manyDirect(n int) []CompositeGraph {
	gs := make([]CompositeGraph, n)
	for i := range gs {
		gs[i] = CompositeGraph{GraphID: fmt.Sprintf("g%d", i), CompositeRequest: seamCreates(1)}
	}
	return gs
}

func kindSubs(n int) []CompositeSubrequest {
	subs := make([]CompositeSubrequest, n)
	for i := range subs {
		subs[i] = sub31("POST", fmt.Sprintf("sobjects/K%d__c", i+1), fmt.Sprintf("k%d", i), map[string]any{"Name": "k"})
	}
	return subs
}
