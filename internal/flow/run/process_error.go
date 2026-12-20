package run

import (
	"errors"

	"salescompel/internal/records"
)

// Process action faults carry the row message under the outer process label.
// Infrastructure errors and unit-wide limits keep their original meaning.
func processError(label string, err error) error {
	var fault *FlowError
	var api *records.APIError
	var message string
	switch {
	case errors.As(err, &fault):
		message = fault.Message
	case errors.As(err, &api) && api.Status < 500:
		message = api.Message
	default:
		return err
	}
	return &records.APIError{Status: 400, Code: "CANNOT_EXECUTE_FLOW_TRIGGER", Message: flowPrefix(label) + message, Fields: []string{}}
}
