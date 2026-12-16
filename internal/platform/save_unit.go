package platform

import (
	"errors"
	"salescompel/internal/records"
)

// Subrequests, including Collections, contribute to the enclosing unit's
// queue under their Composite row index.
type compositeRowKey struct{}

func isLimit(err error) bool { var limit *records.LimitError; return errors.As(err, &limit) }
func unitAPI(err error) *APIError {
	var api *APIError
	if errors.As(err, &api) {
		return api
	}
	var limit *records.LimitError
	if errors.As(err, &limit) {
		return limit.APIError()
	}
	return &APIError{Status: 500, Code: "SERVER_UNAVAILABLE", Message: "Request failed"}
}

func firstUnitFailure(err error) error {
	var chunk *records.ChunkError
	if errors.As(err, &chunk) && len(chunk.Failures) > 0 {
		return chunk.Failures[0].Err
	}
	if isLimit(err) {
		return unitAPI(err)
	}
	return err
}

// Keep subrequest indexes for ordinary writes. Each nested collection item
// gets a distinct index across the entire Composite request and its retries.
type compositeRows struct {
	count       int
	skip        map[int]error
	collections map[int][]collectionsItem
}
type compositeRow struct {
	*compositeRows
	index int
}

func newCompositeRows(count int) *compositeRows {
	return &compositeRows{count: count, skip: map[int]error{}, collections: map[int][]collectionsItem{}}
}
func (r compositeRow) item(i int) int { return r.index + (i+1)*r.count }

// failRemaining marks every subrequest and Collections item without a
// failure with reason.
func (r *compositeRows) failRemaining(req CompositeRequest, reason error) {
	for i := range req.CompositeRequest {
		if r.skip[i] == nil {
			r.skip[i] = reason
		}
		for j := range r.collections[i] {
			if k := (compositeRow{r, i}).item(j); r.skip[k] == nil {
				r.skip[k] = reason
			}
		}
	}
}

func (r *compositeRows) response(req CompositeRequest, limit error) CompositeResponse {
	out := haltAll(req, -1, 0, nil, nil)
	for i := range out.CompositeResponse {
		entry := &out.CompositeResponse[i]
		reason := r.skip[i]
		if limit != nil {
			reason = limit
		}
		if items, ok := r.collections[i]; ok {
			results := make([]any, len(items))
			refused := false
			for j, it := range items {
				err := r.skip[(compositeRow{r, i}).item(j)]
				if limit != nil {
					err = limit
				}
				if err != nil {
					refused = true
					results[j] = itemFailure(unitAPI(err), it.id)
				} else {
					results[j] = rolledBack(it.id, true)
				}
			}
			if refused {
				entry.Body = results
				entry.HTTPStatusCode = 400
				continue
			}
		}
		if reason != nil {
			api := unitAPI(reason)
			entry.HTTPStatusCode = api.Status
			entry.Body = api.List()
		}
	}
	return out
}
