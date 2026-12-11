package platform

import (
	"context"
	"net/http"
)

type CompositeTreeResponse struct {
	HasErrors bool         `json:"hasErrors"`
	Results   []treeResult `json:"results"`
}

// CompositeTree creates the planned records atomically in the caller's tenant.
func (s *Store) CompositeTree(ctx context.Context, p Principal, object string, roots []treeNode, version string) (CompositeTreeResponse, int, error) {
	var out CompositeTreeResponse
	status := http.StatusCreated
	err := s.within(ctx, p, func(s *Store, p Principal) error {
		if p.Catalog == nil {
			return compositeUnavailable()
		}
		plan, failure, err := planTree(*p.Catalog, object, version, roots, p)
		if err != nil {
			return err
		}
		if failure != nil {
			out = CompositeTreeResponse{HasErrors: true, Results: failure.Results}
			status = http.StatusBadRequest
			return nil
		}
		resp, halted, err := runComposite(ctx, s, p, plan.Req, plan.Plans, s.begin)
		if err != nil {
			return compositeUnavailable()
		}
		if halted {
			for i, entry := range resp.CompositeResponse {
				api := entry.Body.([]*APIError)[0]
				if api.Code == "PROCESSING_HALTED" {
					continue
				}
				r := treeProblem(plan.RefIDs[i], api.Code, api.Message)
				if api.Fields != nil {
					r.Errors[0].Fields = api.Fields
				}
				out = CompositeTreeResponse{HasErrors: true, Results: []treeResult{r}}
				status = http.StatusBadRequest
				return nil
			}
			return compositeUnavailable()
		}
		out.Results = make([]treeResult, len(resp.CompositeResponse))
		for i, entry := range resp.CompositeResponse {
			out.Results[i] = treeResult{ReferenceID: plan.RefIDs[i], ID: entry.Body.(map[string]any)["id"].(string)}
		}
		return nil
	})
	if err != nil {
		return CompositeTreeResponse{}, 0, err
	}
	return out, status, nil
}
