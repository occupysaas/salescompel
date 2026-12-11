package platform

import (
	"encoding/json"
	"fmt"
	"io"
	"regexp"
	"strings"
)

// Composite Batch envelope: independent subrequests, no references, an
// optional haltOnError. spec: Plan 51, Decisions 4 to 9

// CompositeBatchRequest holds the subrequests with a synthetic, never
// returned ReferenceID (b0 to b24), so the Plan 31 planner accepts them.
type CompositeBatchRequest struct {
	HaltOnError   bool
	BatchRequests []CompositeSubrequest
}
type CompositeBatchResponse struct {
	HasErrors bool                   `json:"hasErrors"`
	Results   []CompositeBatchResult `json:"results"`
}
type CompositeBatchResult struct {
	StatusCode int `json:"statusCode"`
	Result     any `json:"result"`
}

const maxBatchSubrequests = 25

// batchLimits: no query sub-cap, no references, Collections request errors
// become that subrequest's own failure (Decision 9).
var batchLimits = planLimits{
	subrequests:     maxBatchSubrequests,
	queries:         maxBatchSubrequests,
	depth:           0,
	references:      false,
	itemCollections: true,
}

var batchVersion = regexp.MustCompile(`^v[0-9]+\.[0-9]+/`)

// batchURL turns a Batch URL (relative to /services/data/) into the
// subrequest URL form; a URL already under /services/data/ is kept.
func batchURL(raw string) (string, bool) {
	switch {
	case strings.HasPrefix(raw, compositeVersionPrefix):
		return raw, true
	case batchVersion.MatchString(raw):
		return compositeVersionPrefix + raw, true
	}
	return "", false
}

// decodeCompositeBatch decodes and prevalidates a Composite Batch body.
func decodeCompositeBatch(r io.Reader) (CompositeBatchRequest, error) {
	var raw json.RawMessage
	d := json.NewDecoder(r)
	if err := d.Decode(&raw); err != nil {
		return CompositeBatchRequest{}, compositeJSONError()
	}
	var trailing any
	if d.Decode(&trailing) != io.EOF {
		return CompositeBatchRequest{}, compositeJSONError()
	}
	fail := func() (CompositeBatchRequest, error) { return CompositeBatchRequest{}, compositeInvalid() }
	var top map[string]json.RawMessage
	if json.Unmarshal(raw, &top) != nil || top == nil {
		return fail()
	}
	var req CompositeBatchRequest
	for k, v := range top {
		switch k {
		case "batchRequests":
		case "haltOnError":
			if !decodeBool(v, &req.HaltOnError) {
				return fail()
			}
		default:
			return fail()
		}
	}
	var subs []map[string]json.RawMessage
	if json.Unmarshal(top["batchRequests"], &subs) != nil || len(subs) < 1 || len(subs) > maxBatchSubrequests {
		return fail()
	}
	for i, rawSub := range subs {
		sub, ok := decodeBatchSubrequest(rawSub)
		if !ok {
			return fail()
		}
		sub.ReferenceID = fmt.Sprintf("b%d", i)
		req.BatchRequests = append(req.BatchRequests, sub)
	}
	if _, err := planSubrequests(req.BatchRequests, batchLimits); err != nil {
		return CompositeBatchRequest{}, err
	}
	return req, nil
}

// decodeBatchSubrequest reads method, url and richInput. richInput follows
// Plan 31's body rule: a required object for POST and PATCH, absent for GET
// and DELETE.
func decodeBatchSubrequest(raw map[string]json.RawMessage) (CompositeSubrequest, bool) {
	sub := CompositeSubrequest{}
	if raw == nil {
		return sub, false
	}
	for k := range raw {
		if k != "method" && k != "url" && k != "richInput" {
			return sub, false
		}
	}
	var rawURL string
	if json.Unmarshal(raw["method"], &sub.Method) != nil || json.Unmarshal(raw["url"], &rawURL) != nil {
		return sub, false
	}
	u, ok := batchURL(rawURL)
	if !ok {
		return sub, false
	}
	sub.URL = u
	b, present := raw["richInput"]
	switch sub.Method {
	case "GET", "DELETE":
		return sub, !present
	case "POST", "PATCH":
		if !present || decodeExact(b, &sub.Body) != nil || sub.Body == nil {
			return sub, false
		}
		return sub, true
	}
	return sub, false
}
