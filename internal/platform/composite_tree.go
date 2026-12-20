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
			return compositeUnavailable(nil)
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
			return compositeUnavailable(err)
		}
		if halted {
			for i, entry := range resp.CompositeResponse {
				errors, ok := entry.Body.([]*APIError)
				if !ok || len(errors) == 0 || errors[0] == nil {
					return compositeUnavailable(nil)
				}
				api := errors[0]
				if api.Code == "PROCESSING_HALTED" {
					continue
				}
				r := treeResult{ReferenceID: plan.RefIDs[i]}
				for _, problem := range errors {
					fields := problem.Fields
					if fields == nil {
						fields = []string{}
					}
					r.Errors = append(r.Errors, treeError{problem.Code, problem.WireMessage(), fields, problem.DuplicateResult})
				}
				out.Results = append(out.Results, r)
			}
			if len(out.Results) > 0 {
				out.HasErrors = true
				status = http.StatusBadRequest
				return nil
			}
			// A halted create always carries the error that triggered the rollback.
			return compositeUnavailable(nil)
		}
		out.Results = make([]treeResult, len(resp.CompositeResponse))
		for i, entry := range resp.CompositeResponse {
			body, ok := entry.Body.(map[string]any)
			if !ok {
				return compositeUnavailable(nil)
			}
			id, ok := body["id"].(string)
			if !ok {
				return compositeUnavailable(nil)
			}
			out.Results[i] = treeResult{ReferenceID: plan.RefIDs[i], ID: id}
		}
		return nil
	})
	if err != nil {
		return CompositeTreeResponse{}, 0, err
	}
	return out, status, nil
}
