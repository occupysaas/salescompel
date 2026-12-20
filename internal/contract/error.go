package contract

import "net/http"

type APIError struct {
	Status     int         `json:"-"`
	Code       string      `json:"errorCode"`
	Message    string      `json:"message"`
	Fields     []string    `json:"fields,omitempty"`
	Additional []*APIError `json:"-"`
	// FormulaRuntime marks a generated diagnostic whose quotation marks are literal.
	FormulaRuntime bool `json:"-"`
	// Cause is the storage failure behind a 5xx answer, kept for callers
	// that retry on it (Bulk API lock conflicts). It is never written out.
	Cause error `json:"-"`
	// DuplicateResult describes the duplicates behind DUPLICATES_DETECTED.
	DuplicateResult any `json:"duplicateResult,omitempty"`
}

func (e *APIError) Error() string { return e.Code + ": " + e.Message }
func (e *APIError) Unwrap() error { return e.Cause }
func Problem(status int, code, message string) error {
	return &APIError{Status: status, Code: code, Message: message}
}
func Invalid(code, message string) error { return Problem(http.StatusBadRequest, code, message) }

func FieldProblem(code, message, field string) error {
	return &APIError{Status: 400, Code: code, Message: message, Fields: []string{field}}
}

// List returns the wire errors in validation order.
func (e *APIError) List() []*APIError { return append([]*APIError{e}, e.Additional...) }
