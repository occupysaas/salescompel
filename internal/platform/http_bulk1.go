package platform

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"io"
	"mime"
	"net/http"
	"strings"

	"salescompel/internal/bulk"
)

// bulk1Prefix is the Bulk API 1.0 base path. Only 65.0 is served (R3).
const bulk1Prefix = "/services/async/"

// bulk1UploadRoute reports whether the request may carry an upload-sized body:
// a batch POST.
func bulk1UploadRoute(r *http.Request, path string) bool {
	return r.Method == "POST" && strings.HasPrefix(path, bulk1Prefix) && strings.HasSuffix(strings.TrimSuffix(path, "/"), "/batch")
}

// v1FaultOf maps an error to a 1.0 status and exception code.
func v1FaultOf(e error) (int, string, string) {
	var be *bulk.Error
	if errors.As(e, &be) {
		return be.Status, v1ExceptionCode(be.Code), be.Message
	}
	var api *APIError
	if errors.As(e, &api) {
		return api.Status, v1ExceptionCode(api.Code), api.Message
	}
	return 500, "ServerError", "Request failed"
}

// v1ExceptionCode maps the candidate's error codes to the guide's 1.0 ones.
func v1ExceptionCode(code string) string {
	switch code {
	case "NOT_FOUND", "INVALIDJOB", "MALFORMED_ID":
		return "InvalidJob"
	case "INVALIDJOBSTATE":
		return "InvalidJobState"
	case "INVALIDOPERATION":
		return "InvalidOperation"
	case "INVALID_SESSION_ID":
		return "InvalidSessionId"
	case "API_ERROR":
		return "ClientInputError"
	}
	return code
}

// serveBulk1 handles /services/async/{version}/... The caller has
// authenticated, counted the request and checked that the API is enabled.
// It reports whether path is a Bulk API 1.0 path at all.
func serveBulk1(s *Store, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, path string) bool {
	if !strings.HasPrefix(path, bulk1Prefix) {
		return false
	}
	rest := strings.TrimPrefix(path, bulk1Prefix)
	parts := strings.Split(rest, "/")
	if parts[0] != "65.0" {
		writeV1Fault(w, r, 404, "InvalidUrl", "Unsupported API version or resource")
		return true
	}
	parts = parts[1:]
	svc := s.Bulk()
	fail := func(e error) {
		status, code, msg := v1FaultOf(e)
		writeV1Fault(w, r, status, code, msg)
	}
	switch {
	case len(parts) == 1 && parts[0] == "job":
		if !v1Method(w, r, "POST") {
			return true
		}
		createV1Job(svc, ctx, p, w, r, fail)
	case len(parts) == 2 && parts[0] == "job":
		switch r.Method {
		case "GET":
			getV1Job(svc, ctx, p, w, r, parts[1], fail)
		case "POST":
			updateV1Job(svc, ctx, p, w, r, parts[1], fail)
		case "DELETE":
			if e := svc.DeleteV1(ctx, p, parts[1]); e != nil {
				fail(e)
				return true
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			v1Method(w, r, "GET", "POST", "DELETE")
		}
	case len(parts) == 3 && parts[0] == "job" && parts[2] == "batch":
		switch r.Method {
		case "GET":
			listV1Batches(svc, ctx, p, w, r, parts[1], fail)
		case "POST":
			addV1Batch(svc, ctx, p, w, r, parts[1], fail)
		default:
			v1Method(w, r, "GET", "POST")
		}
	case len(parts) == 4 && parts[0] == "job" && parts[2] == "batch":
		if !v1Method(w, r, "GET") {
			return true
		}
		getV1Batch(svc, ctx, p, w, r, parts[1], parts[3], fail)
	case len(parts) == 5 && parts[0] == "job" && parts[2] == "batch" && parts[4] == "request":
		if !v1Method(w, r, "GET") {
			return true
		}
		getV1Request(svc, ctx, p, w, r, parts[1], parts[3], fail)
	case len(parts) == 5 && parts[0] == "job" && parts[2] == "batch" && parts[4] == "result":
		if !v1Method(w, r, "GET") {
			return true
		}
		getV1Result(svc, ctx, p, w, r, parts[1], parts[3], "", fail)
	case len(parts) == 6 && parts[0] == "job" && parts[2] == "batch" && parts[4] == "result":
		if !v1Method(w, r, "GET") {
			return true
		}
		getV1Result(svc, ctx, p, w, r, parts[1], parts[3], parts[5], fail)
	default:
		writeV1Fault(w, r, 404, "InvalidUrl", "The requested resource does not exist")
	}
	return true
}

// bulk1SessionToken fills a 1.0 request's session from X-SFDC-Session, with
// an optional Bearer prefix.
func bulk1SessionToken(r *http.Request, path, token string) string {
	if token != "" || !strings.HasPrefix(path, bulk1Prefix) {
		return token
	}
	t := strings.TrimSpace(r.Header.Get("X-SFDC-Session"))
	return strings.TrimPrefix(t, "Bearer ")
}

// writeAuthError writes an authentication failure: in the 1.0 shape for a
// 1.0 path, as JSON otherwise.
func writeAuthError(w http.ResponseWriter, r *http.Request, path string, err error) {
	if strings.HasPrefix(path, bulk1Prefix) {
		status, code, msg := v1FaultOf(err)
		writeV1Fault(w, r, status, code, msg)
		return
	}
	writeError(w, err)
}

// writePathError writes e in the shape of path's API family: a 1.0 fault under
// /services/async/, the REST JSON error otherwise.
func writePathError(w http.ResponseWriter, r *http.Request, path string, e error) {
	if strings.HasPrefix(path, bulk1Prefix) {
		status, code, msg := v1FaultOf(e)
		writeV1Fault(w, r, status, code, msg)
		return
	}
	writeError(w, e)
}

// v1Method writes the 405 of a wrong method, as the guide's HTTP status table
// says.
func v1Method(w http.ResponseWriter, r *http.Request, allowed ...string) bool {
	for _, m := range allowed {
		if r.Method == m {
			return true
		}
	}
	w.Header().Set("Allow", strings.Join(allowed, ", "))
	writeV1Fault(w, r, 405, "InvalidUrl", "Unsupported method")
	return false
}

// v1JobInfoIn is a 1.0 jobInfo request: create reads every field, a state
// change only state.
type v1JobInfoIn struct {
	Operation           string `xml:"operation" json:"operation"`
	Object              string `xml:"object" json:"object"`
	ExternalIDFieldName string `xml:"externalIdFieldName" json:"externalIdFieldName"`
	AssignmentRuleID    string `xml:"assignmentRuleId" json:"assignmentRuleId"`
	ContentType         string `xml:"contentType" json:"contentType"`
	ConcurrencyMode     string `xml:"concurrencyMode" json:"concurrencyMode"`
	State               string `xml:"state" json:"state"`
}

// readV1JobInfo decodes a jobInfo body by its Content-Type (XML or JSON).
func readV1JobInfo(w http.ResponseWriter, r *http.Request) (v1JobInfoIn, error) {
	var in v1JobInfoIn
	mt, _, e := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if e != nil {
		mt = ""
	}
	data, e := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if e != nil {
		return in, invalid("JSON_PARSER_ERROR", "Request body too large")
	}
	switch mt {
	case "application/xml", "text/xml", "":
		if len(strings.TrimSpace(string(data))) == 0 {
			return in, v1Fault(400, "ClientInputError", "The request has no content")
		}
		if e := xml.Unmarshal(data, &in); e != nil {
			return in, v1Fault(400, "ClientInputError", "Failed to parse jobInfo: "+e.Error())
		}
	case "application/json":
		if e := json.Unmarshal(data, &in); e != nil {
			return in, v1Fault(400, "ClientInputError", "Failed to parse jobInfo: "+e.Error())
		}
	default:
		return in, v1Fault(415, "InvalidUrl", "Content-Type not supported: "+mt)
	}
	return in, nil
}

// v1Fault is a 1.0 error with an exception code.
func v1Fault(status int, code, msg string) error {
	return &bulk.Error{Status: status, Code: code, Message: msg}
}

func createV1Job(svc *bulk.Service, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, fail func(error)) {
	in, e := readV1JobInfo(w, r)
	if e != nil {
		fail(e)
		return
	}
	j, e := svc.CreateV1(ctx, p, bulk.V1JobSpec{Operation: in.Operation, Object: in.Object, ExternalIDField: in.ExternalIDFieldName,
		AssignmentRuleID: in.AssignmentRuleID, ContentType: in.ContentType, ConcurrencyMode: in.ConcurrencyMode})
	if e != nil {
		fail(e)
		return
	}
	writeV1Job(w, 200, bulk.V1Job{Job: j})
}

func getV1Job(svc *bulk.Service, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, id string, fail func(error)) {
	v, e := svc.GetV1(ctx, p, id)
	if e != nil {
		fail(e)
		return
	}
	writeV1Job(w, 200, v)
}

func updateV1Job(svc *bulk.Service, ctx context.Context, p Principal, w http.ResponseWriter, r *http.Request, id string, fail func(error)) {
	in, e := readV1JobInfo(w, r)
	if e != nil {
		fail(e)
		return
	}
	if in.State == "" {
		fail(v1Fault(400, "InvalidJobState", "Job state not specified"))
		return
	}
	v, e := svc.UpdateV1(ctx, p, id, in.State)
	if e != nil {
		fail(e)
		return
	}
	writeV1Job(w, 200, v)
}
