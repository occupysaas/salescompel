package uiapi

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"

	"salescompel/internal/contract"
)

// WriteRequest is a checked UI API write: the body of POST records or PATCH
// records/{id} and the query parameters that change the save (D99-23 to
// D99-28).
type WriteRequest struct {
	APIName string          // the object to create; create only
	Fields  json.RawMessage // the raw "fields" object, decoded later as REST decodes a body

	AllowSaveOnDuplicate bool // query or body: save despite a duplicate rule's alert
	UseDefaultRule       bool // run the object's active assignment rule
	HandleOwnerChange    bool // 204 instead of 404 when the saved record can't be read
	IncludeFieldsInBody  bool // answer with the body's fields as well
}

// refusedWriteHeaders are headers whose meaning a write would silently drop
// (D99-29, D99-30): a client must not believe its write was guarded.
var refusedWriteHeaders = []string{"Idempotency-Key", "If-Match", "If-None-Match", "If-Modified-Since", "If-Unmodified-Since"}

// RefuseWriteHeaders answers 400 BAD_HEADER when h carries a header that
// would make a write idempotent or conditional, also with an empty value.
// The message never names the header (D99-04).
func RefuseWriteHeaders(h http.Header) error {
	for _, name := range refusedWriteHeaders {
		if len(h.Values(name)) > 0 {
			return contract.Problem(http.StatusBadRequest, "BAD_HEADER", "Header not supported by this candidate")
		}
	}
	return nil
}

// ParseWriteOptions reads the query parameters of a write. Each is true or
// false in any case; another value is refused, and a repeated one keeps its
// last value. triggerUserEmail and triggerOtherEmail are checked and then
// ignored (D99-28). Other parameters are ignored.
func ParseWriteOptions(q url.Values) (WriteRequest, error) {
	var w WriteRequest
	var ignored bool
	for _, o := range []struct {
		name string
		to   *bool
	}{
		{"allowSaveOnDuplicate", &w.AllowSaveOnDuplicate},
		{"handleOwnerChange", &w.HandleOwnerChange},
		{"includeFieldsInBody", &w.IncludeFieldsInBody},
		{"useDefaultRule", &w.UseDefaultRule},
		{"triggerUserEmail", &ignored},
		{"triggerOtherEmail", &ignored},
	} {
		for _, v := range q[o.name] {
			switch strings.ToLower(v) {
			case "true":
				*o.to = true
			case "false":
				*o.to = false
			default:
				return WriteRequest{}, illegalValue()
			}
		}
	}
	return w, nil
}

// Body refusals. None repeats request text (D99-04).
func bodyNotObject() error   { return contract.Invalid("JSON_PARSER_ERROR", "Expected a JSON object") }
func bodyInvalid() error     { return contract.Invalid("INVALID_INPUT", "Invalid request body") }
func apiNameRequired() error { return contract.Invalid("INVALID_INPUT", "apiName is required") }
func apiNameRefused() error {
	return contract.Invalid("INVALID_INPUT", "apiName is not allowed on update")
}
func fieldsNotObject() error { return contract.Invalid("INVALID_INPUT", "fields must be an object") }

// ParseWrite reads the query parameters and the body of a write (D99-23).
// The body is one JSON object whose members are apiName (create only, a
// non-empty string), fields (an object) and allowSaveOnDuplicate (a
// boolean), matched exactly; any other member is refused. A repeated member
// keeps its last value. allowSaveOnDuplicate is true when the query or the
// body sets it. The body is read as it comes: the server bounds its size, as
// for every REST body.
func ParseWrite(r *http.Request, create bool) (WriteRequest, error) {
	w, err := ParseWriteOptions(r.URL.Query())
	if err != nil {
		return WriteRequest{}, err
	}
	if r.Body == nil {
		return WriteRequest{}, bodyNotObject()
	}
	members, err := readMembers(r.Body)
	if err != nil {
		return WriteRequest{}, err
	}
	for name := range members {
		if name != "apiName" && name != "fields" && name != "allowSaveOnDuplicate" {
			return WriteRequest{}, bodyInvalid()
		}
	}
	raw, has := members["apiName"]
	switch {
	case create:
		var name any
		if !has || json.Unmarshal(raw, &name) != nil {
			return WriteRequest{}, apiNameRequired()
		}
		s, ok := name.(string)
		if !ok || s == "" {
			return WriteRequest{}, apiNameRequired()
		}
		w.APIName = s
	case has:
		return WriteRequest{}, apiNameRefused()
	}
	fields := bytes.TrimSpace(members["fields"])
	if len(fields) == 0 || fields[0] != '{' {
		return WriteRequest{}, fieldsNotObject()
	}
	w.Fields = fields
	if raw, has := members["allowSaveOnDuplicate"]; has {
		var allow any
		if json.Unmarshal(raw, &allow) != nil {
			return WriteRequest{}, bodyInvalid()
		}
		b, ok := allow.(bool)
		if !ok {
			return WriteRequest{}, bodyInvalid()
		}
		w.AllowSaveOnDuplicate = w.AllowSaveOnDuplicate || b
	}
	return w, nil
}

// readMembers reads one JSON object from body and returns its members' raw
// values by exact name; a repeated name keeps the last value. Anything but a
// single well-formed object is JSON_PARSER_ERROR.
func readMembers(body io.Reader) (map[string]json.RawMessage, error) {
	members, _, err := readMemberSet(body)
	return members, err
}

// readMemberSet is readMembers that also reports whether a name was given
// more than once, for a body that refuses a repeated member.
func readMemberSet(body io.Reader) (map[string]json.RawMessage, bool, error) {
	repeated := false
	dec := json.NewDecoder(body)
	dec.UseNumber()
	if start, err := dec.Token(); err != nil || start != json.Delim('{') {
		return nil, false, bodyNotObject()
	}
	members := map[string]json.RawMessage{}
	for dec.More() {
		token, err := dec.Token()
		if err != nil {
			return nil, false, bodyNotObject()
		}
		name, ok := token.(string)
		if !ok {
			return nil, false, bodyNotObject()
		}
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return nil, false, bodyNotObject()
		}
		if _, seen := members[name]; seen {
			repeated = true
		}
		members[name] = raw
	}
	if end, err := dec.Token(); err != nil || end != json.Delim('}') {
		return nil, false, bodyNotObject()
	}
	var trailing json.RawMessage
	if dec.Decode(&trailing) != io.EOF {
		return nil, false, bodyNotObject()
	}
	return members, repeated, nil
}

// FieldNames are the names, as object.Field, of the members of a write's
// fields for includeFieldsInBody (D99-25), sorted. A member name that is not
// a field name's syntax is left out: the write path has already refused any
// name it does not know.
func FieldNames(object string, data map[string]any) []string {
	var out []string
	for key := range data {
		name := object + "." + key
		if n, err := nameSegments(name); err == nil && n == 2 {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}
