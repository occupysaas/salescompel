package platform

import (
	"encoding/json"
	"io"
	"strings"
)

// Composite Graph envelope: several graphs per request, each all or nothing,
// references only within a graph. spec: Plan 51, Decisions 1 to 3, D51-10, D51-11

type CompositeGraphRequest struct {
	Graphs []CompositeGraph `json:"graphs"`
}
type CompositeGraph struct {
	GraphID          string                `json:"graphId"`
	CompositeRequest []CompositeSubrequest `json:"compositeRequest"`
}

// Field order gives the key order graphId, graphResponse, isSuccessful.
type CompositeGraphResponse struct {
	Graphs []CompositeGraphResult `json:"graphs"`
}
type CompositeGraphResult struct {
	GraphID       string            `json:"graphId"`
	GraphResponse CompositeResponse `json:"graphResponse"`
	IsSuccessful  bool              `json:"isSuccessful"`
}

const (
	maxGraphs            = 75
	maxGraphNodes        = 500
	maxGraphRequestNodes = 500
	maxGraphDepth        = 15
	maxGraphNodeKinds    = 15
)

// graphLimits are the planning limits of one graph. queries is unused: with
// sobjectOnly no graph plan counts toward it.
var graphLimits = planLimits{
	subrequests: maxGraphNodes,
	queries:     0,
	depth:       maxGraphDepth,
	references:  true,
	sobjectOnly: true,
}

// decodeCompositeGraph decodes and prevalidates a Composite Graph body. Raw
// maps preserve exact property spelling and distinguish absent and null.
func decodeCompositeGraph(r io.Reader) (CompositeGraphRequest, error) {
	var raw json.RawMessage
	d := json.NewDecoder(r)
	if err := d.Decode(&raw); err != nil {
		return CompositeGraphRequest{}, compositeJSONError()
	}
	var trailing any
	if d.Decode(&trailing) != io.EOF {
		return CompositeGraphRequest{}, compositeJSONError()
	}
	fail := func() (CompositeGraphRequest, error) { return CompositeGraphRequest{}, compositeInvalid() }
	var top map[string]json.RawMessage
	if json.Unmarshal(raw, &top) != nil || top == nil || len(top) != 1 {
		return fail()
	}
	var graphs []map[string]json.RawMessage
	if json.Unmarshal(top["graphs"], &graphs) != nil || len(graphs) < 1 || len(graphs) > maxGraphs {
		return fail()
	}
	var req CompositeGraphRequest
	ids := map[string]bool{}
	nodes := 0
	for _, rawGraph := range graphs {
		if rawGraph == nil || len(rawGraph) != 2 {
			return fail()
		}
		var g CompositeGraph
		if json.Unmarshal(rawGraph["graphId"], &g.GraphID) != nil || !compositeRefID.MatchString(g.GraphID) || ids[g.GraphID] {
			return fail()
		}
		ids[g.GraphID] = true
		var subs []map[string]json.RawMessage
		if json.Unmarshal(rawGraph["compositeRequest"], &subs) != nil || len(subs) < 1 {
			return fail()
		}
		if nodes += len(subs); nodes > maxGraphRequestNodes {
			return fail()
		}
		for _, rawSub := range subs {
			var ref string
			if rawSub != nil && (json.Unmarshal(rawSub["referenceId"], &ref) != nil || ref == "") {
				return CompositeGraphRequest{}, compositeRefIDError()
			}
			sub, ok := decodeSubrequest(rawSub)
			if !ok {
				return fail()
			}
			g.CompositeRequest = append(g.CompositeRequest, sub)
		}
		req.Graphs = append(req.Graphs, g)
	}
	if _, err := planGraph(req); err != nil {
		return CompositeGraphRequest{}, err
	}
	return req, nil
}

// planGraph plans each graph on its own, so referenceId uniqueness and
// reference resolution are per graph, then checks the request-wide limits.
func planGraph(req CompositeGraphRequest) ([][]subPlan, error) {
	if len(req.Graphs) < 1 || len(req.Graphs) > maxGraphs {
		return nil, compositeInvalid()
	}
	plans := make([][]subPlan, len(req.Graphs))
	ids := map[string]bool{}
	kinds := map[string]bool{}
	nodes := 0
	for i, g := range req.Graphs {
		if !compositeRefID.MatchString(g.GraphID) || ids[g.GraphID] {
			return nil, compositeInvalid()
		}
		ids[g.GraphID] = true
		if nodes += len(g.CompositeRequest); nodes > maxGraphRequestNodes {
			return nil, compositeInvalid()
		}
		p, err := planSubrequests(g.CompositeRequest, graphLimits)
		if err != nil {
			return nil, err
		}
		plans[i] = p
		for _, sub := range g.CompositeRequest {
			kinds[graphNodeKind(sub)] = true
		}
	}
	if len(kinds) > maxGraphNodeKinds {
		return nil, compositeInvalid()
	}
	return plans, nil
}

// graphNodeKind is the URL's version segment, the method and, for an sObject
// route, the object type; any other route uses the first path segment after
// the version. D51-11. The URL has already passed parseSubrequestURL.
func graphNodeKind(sub CompositeSubrequest) string {
	path, _, _ := strings.Cut(strings.TrimPrefix(sub.URL, compositeVersionPrefix), "?")
	segs := strings.Split(path, "/")
	target := ""
	if len(segs) > 1 {
		target = segs[1]
	}
	if route, ok := parseSubrequestURL(sub.Method, sub.URL); ok && isSObjectRoute(route) {
		target = "sobjects/" + route.object
	}
	return segs[0] + " " + sub.Method + " " + target
}
