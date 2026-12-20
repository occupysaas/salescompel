package bulk

import (
	"fmt"
	"log"
	"net/http"
)

// Error is a Bulk API fault with Salesforce's status, errorCode and message
// (errors.json, D32-21). The HTTP layer writes it as
// [{"errorCode":Code,"message":Message}].
type Error struct {
	Status        int
	Code, Message string
}

func (e *Error) Error() string { return e.Code + ": " + e.Message }

func fault(status int, code, message string) *Error {
	return &Error{Status: status, Code: code, Message: message}
}

func invalidJob(format string, args ...any) *Error {
	return fault(http.StatusBadRequest, "INVALIDJOB", fmt.Sprintf(format, args...))
}

func apiError(format string, args ...any) *Error {
	return fault(http.StatusBadRequest, "API_ERROR", fmt.Sprintf(format, args...))
}

// errUnknownJob answers every unknown, malformed, deleted or invisible job id
// alike (D32-05).
func errUnknownJob() *Error {
	return fault(http.StatusNotFound, "NOT_FOUND", "The requested resource does not exist")
}

// errBadValue is a JSON enum fault. Salesforce appends the value's position
// in the request body ("at [line:1, column:44]"); only the HTTP layer has the
// body, so it adds the position.
func errBadValue() *Error { return apiError("Value does not match expected type") }

// errBadStateValue is an unknown state name in a PATCH. The observed body
// is always {"state":"..."}, so the position is fixed.
func errBadStateValue() *Error {
	return apiError("Value does not match expected type at [line:1, column:2]")
}

// errBadStateChange reproduces Salesforce's text, missing closing quote included.
func errBadStateChange(to State) *Error {
	return fault(http.StatusBadRequest, "INVALIDJOBSTATE", "Job State cannot be update to '"+string(to))
}

func errCloseNotOpen() *Error {
	return fault(http.StatusBadRequest, "CLIENTINPUTERROR", "You can only update 'Open' jobs to have 'UploadComplete' status.")
}

func errAbortFinished() *Error {
	return fault(http.StatusBadRequest, "INVALIDJOBSTATE", "Aborting already Completed Job not allowed")
}

func errNoContent(id string) *Error {
	return invalidJob("Could not find content for job: <%s>, try doing 'PUT' on 'contentUrl' corresponding to this job and once upload finished use 'PATCH' to mark Job as 'UploadComplete'", id15(id))
}

func errSecondUpload(id string) *Error {
	return fault(http.StatusBadRequest, "BULK_API_ERROR", fmt.Sprintf("Found multiple contents for job: <%s>, please 'Close' / 'Abort' / 'Delete' the current Job then create a new Job and make sure you only do 'PUT' once on a given Job.", id15(id)))
}

func errUploadNotOpen(s State) *Error {
	return fault(http.StatusBadRequest, "BULK_API_ERROR", "Failed to create batch, since the Job is not Open. Current job state is '"+string(s)+"'")
}

// errUploadTooLarge: Salesforce's status and text were not seen (D32-13).
func errUploadTooLarge(limit int64) *Error {
	return fault(http.StatusRequestEntityTooLarge, "BULK_API_ERROR", fmt.Sprintf("The upload exceeds the limit of %d bytes per upload request", limit))
}

// errUploadCutShort is a body that ended early: before its Content-Length, or
// before the closing boundary of a multipart create.
func errUploadCutShort() *Error {
	return fault(http.StatusBadRequest, "API_ERROR", "The request body ended before the upload was complete")
}

func errDeleteNotFinished() *Error {
	return apiError("Error encountered when deleting the job because the job is not terminated")
}

// errAllowanceUsed: what Salesforce answers here was not seen (C3a of the
// Plan 48 record); the text is the candidate's own.
func errAllowanceUsed(what string) *Error {
	return fault(http.StatusForbidden, "REQUEST_LIMIT_EXCEEDED", "The organization has used up its Bulk API "+what+" for the last 24 hours.")
}

// errUsageUnknown answers a create whose allowance cannot be read.
func errUsageUnknown(e error) *Error {
	log.Printf("bulk usage check failed: %v", e)
	return fault(http.StatusServiceUnavailable, "SERVER_UNAVAILABLE", "Request failed")
}

func errBadListLocator() *Error {
	return fault(http.StatusBadRequest, "INVALID_QUERY_VALUE", "Query locator value invalid")
}

func id15(id string) string {
	if len(id) > 15 {
		return id[:15]
	}
	return id
}
