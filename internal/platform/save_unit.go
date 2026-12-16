package platform

import (
	"errors"
	"salescompel/internal/records"
)

// collectionItemsKey retains item IDs for the unit-wide limit error response.
type collectionItemsKey struct{}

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

func compositeLimitResponse(req CompositeRequest, collections [][]collectionsItem, err error) CompositeResponse {
	out := haltAll(req, -1, 0, nil, nil)
	api := unitAPI(err)
	for i := range out.CompositeResponse {
		entry := &out.CompositeResponse[i]
		entry.Body = api.List()
		if items := collections[i]; items != nil {
			results := make([]any, len(items))
			for j, it := range items {
				results[j] = itemFailure(api, it.id)
			}
			entry.Body = results
		}
	}
	return out
}
