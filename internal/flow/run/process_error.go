package run

import (
	"errors"

	"salescompel/internal/records"
)

type processContextKey struct{}

// Process action faults carry the row message under the outer process label.
// Infrastructure errors and unit-wide limits keep their original meaning.
func processError(label string, err error, nested bool) error {
	var limit *records.LimitError
	var fault *FlowError
	var api *records.APIError
	var message string
	switch {
	case errors.As(err, &limit):
		if nested {
			return limit
		} // The outer process supplies the label.
		return &records.LimitError{Message: flowPrefix(label) + limit.Message}
	case errors.As(err, &fault):
		message = fault.Message
	case errors.As(err, &api) && api.Status < 500:
		message = api.Message
	default:
		return err
	}
	return &records.APIError{Status: 400, Code: "CANNOT_EXECUTE_FLOW_TRIGGER", Message: flowPrefix(label) + message, Fields: []string{}}
}
