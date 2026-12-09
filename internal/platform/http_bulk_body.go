package platform

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"

	"salescompel/internal/bulk"
)

// jobBody is a decoded create or PATCH request body. The wire faults carry
// Jackson's position suffix, which only the handler can compute (R15).
type jobBody struct {
	spec  bulk.JobSpec
	state string
	has   map[string]bool
}

var (
	bodyDelimiters  = map[string]bool{"BACKQUOTE": true, "CARET": true, "COMMA": true, "PIPE": true, "SEMICOLON": true, "TAB": true}
	bodyLineEndings = map[string]bool{"LF": true, "CRLF": true}
	bodyStates      = map[string]bool{"Open": true, "UploadComplete": true, "InProgress": true, "JobComplete": true, "Failed": true, "Aborted": true}
)

func bulkErr(status int, code, format string, args ...any) *bulk.Error {
	return &bulk.Error{Status: status, Code: code, Message: fmt.Sprintf(format, args...)}
}

// positionAt renders the 0-based byte offset idx as " at [line:L, column:C]".
func positionAt(data []byte, idx int) string {
	if idx > len(data) {
		idx = len(data)
	}
	line, start := 1, 0
	for i := 0; i < idx; i++ {
		if data[i] == '\n' {
			line++
			start = i + 1
		}
	}
	return fmt.Sprintf(" at [line:%d, column:%d]", line, idx-start+1)
}

// decodeJobBody reads a job JSON object. patch bodies accept only "state".
// Members are checked in body order, as the parser would meet them.
func decodeJobBody(data []byte, patch bool) (jobBody, error) {
	out := jobBody{has: map[string]bool{}}
	out.spec.APIVersion = "65.0"
	trimmed := bytes.TrimLeft(data, " \t\r\n")
	lead := len(data) - len(trimmed)
	if len(trimmed) == 0 {
		return out, bulkErr(400, "API_ERROR", "No content to map due to end-of-input at [line:1, column:0]")
	}
	if trimmed[0] != '{' {
		return out, badLeadingToken(data, lead)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	if _, e := dec.Token(); e != nil {
		return out, bulkErr(400, "API_ERROR", "Unexpected end-of-input%s", positionAt(data, len(data)))
	}
	for dec.More() {
		prevEnd := int(dec.InputOffset())
		tok, e := dec.Token()
		key, ok := tok.(string)
		if e != nil || !ok {
			return out, bulkErr(400, "API_ERROR", "Unexpected character%s", positionAt(data, int(dec.InputOffset())))
		}
		vs := int(dec.InputOffset())
		for vs < len(data) && bytes.IndexByte([]byte(" \t\r\n:"), data[vs]) >= 0 {
			vs++
		}
		var raw json.RawMessage
		if e = dec.Decode(&raw); e != nil {
			return out, bulkErr(400, "API_ERROR", "Unexpected character%s", positionAt(data, int(dec.InputOffset())))
		}
		field := map[string]*string{"state": &out.state}
		if !patch {
			s := &out.spec
			field = map[string]*string{"object": &s.Object, "operation": &s.Operation, "externalIdFieldName": &s.ExternalIDField, "query": &s.Query,
				"contentType": &s.ContentType, "columnDelimiter": &s.ColumnDelimiter, "lineEnding": &s.LineEnding, "assignmentRuleId": &s.AssignmentRuleID}
		}
		dst := field[key]
		if dst == nil {
			return out, bulkErr(400, "API_ERROR", "Unrecognized field %q%s", key, positionAt(data, vs+1))
		}
		var v *string
		if e = json.Unmarshal(raw, &v); e != nil {
			return out, bulkErr(400, "API_ERROR", "Value does not match expected type%s", positionAt(data, prevEnd))
		}
		if v == nil {
			continue
		}
		*dst = *v
		out.has[key] = true
		if key == "columnDelimiter" && !bodyDelimiters[*v] || key == "lineEnding" && !bodyLineEndings[*v] || key == "state" && !bodyStates[*v] {
			return out, bulkErr(400, "API_ERROR", "Value does not match expected type%s", positionAt(data, prevEnd))
		}
	}
	if _, e := dec.Token(); e != nil {
		return out, bulkErr(400, "API_ERROR", "Unexpected end-of-input%s", positionAt(data, len(data)))
	}
	if dec.More() {
		return out, bulkErr(400, "API_ERROR", "Unexpected character%s", positionAt(data, int(dec.InputOffset())+1))
	}
	return out, nil
}

// badLeadingToken is Jackson's answer to a body that is not an object.
func badLeadingToken(data []byte, at int) error {
	end := at
	for end < len(data) && (data[end] >= 'a' && data[end] <= 'z' || data[end] >= 'A' && data[end] <= 'Z') {
		end++
	}
	if end > at {
		return bulkErr(400, "API_ERROR", "Unrecognized token '%s': was expecting 'null', 'true', 'false' or NaN%s", data[at:end], positionAt(data, end+1))
	}
	return bulkErr(400, "API_ERROR", "Cannot deserialize instance of `JobInfo` out of %s token%s", map[byte]string{'[': "START_ARRAY", '"': "VALUE_STRING"}[data[at]], positionAt(data, at+1))
}

// mediaTypeError answers a request body type the job routes do not take.
func mediaTypeError(ct string) error {
	return bulkErr(http.StatusBadRequest, "API_ERROR", "MediaType of '%s' is not supported by this resource", ct)
}
