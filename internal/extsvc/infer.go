package extsvc

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"
	"unicode/utf8"

	"salescompel/internal/openapi"
)

// CalloutForm is the form of a flow HTTP Callout (S14): a SchemaInferred
// registration of one operation, inferred from sample JSON.
type CalloutForm struct {
	// Service is the registration name: an ASCII letter, then ASCII letters
	// and digits (S14; ASCII assumed).
	Service string
	// Label is the action label, free text. It is the operationId, so its flow
	// name is encoded (S8): "Get Order" is the operation Getx20Order (S14).
	Label string
	// NamedCredential is the credential the registration is bound to. The
	// document leaves it out, and has no servers: the credential gives the
	// URL. Infer does not check it; the caller resolves it.
	NamedCredential string
	// Method is GET, POST, PUT, PATCH or DELETE, in upper case.
	Method string
	// Path starts with "/" and holds only ASCII letters, digits, "_", "/" and
	// variables "{name}" of letters, digits and "_"; each variable is a
	// required String path input.
	Path string
	// Query are the query inputs, after the path inputs.
	Query []QueryParam
	// RequestSample is the sample request body; empty or blank means none. A
	// GET takes none (get-body); a DELETE may have one.
	RequestSample []byte
	// ResponseSample is the sample body of a 2XX response; it is required.
	ResponseSample []byte
	// Overrides change the inferred type of a scalar of a sample. A key is
	// "request" or "response" followed by the RFC 6901 JSON pointer of the
	// value in that sample: "response/items/0/price", or "response" alone for
	// a body that is one scalar. Within an array only the first element is a
	// place, as it alone gives the list its type. A value is one of
	// CalloutString, CalloutInteger, CalloutDouble and CalloutBoolean. Any
	// other key or value, and a key that names an object or an array, is
	// refused (override).
	Overrides map[string]string
}

// QueryParam is one query input of an HTTP Callout.
type QueryParam struct {
	Name string
	// Type is one of CalloutString, CalloutInteger, CalloutDouble and
	// CalloutBoolean.
	Type     string
	Required bool
}

// The types an HTTP Callout offers for a query input or an override (S14:
// float and long aren't offered).
const (
	CalloutString  = "String"
	CalloutInteger = "Integer"
	CalloutDouble  = "Double"
	CalloutBoolean = "Boolean"
)

// The codes of an InferError. A code of the document check (see Infer) is an
// openapi.Code, such as "type-name-length", passed through unchanged.
const (
	InferServiceName  = "service-name"
	InferLabel        = "label"
	InferMethod       = "method"
	InferPath         = "path"
	InferQuery        = "query"
	InferGetBody      = "get-body"
	InferNoResponse   = "response-missing"
	InferJSON         = "json"
	InferDepth        = "depth"
	InferSize         = "size"
	InferBodyEmpty    = "body-empty"
	InferMixedArray   = "mixed-array"
	InferPropertyName = "property-name"
	InferOverride     = "override"
	InferDocument     = "document"
)

// InferError is a refusal of an HTTP Callout form. Pointer names the place:
// "service", "label", "method", "path", "query/<index>"; "request" or
// "response" followed by the JSON pointer inside that sample; an override
// key; or "document" followed by the pointer in the inferred document. It
// never holds a value of a sample, only keys as parts of a pointer, cut as
// openapi cuts its pointers.
type InferError struct {
	Code, Pointer string
}

// Error returns "extsvc: http callout: <code> at <pointer>".
func (e *InferError) Error() string {
	return "extsvc: http callout: " + e.Code + " at " + e.Pointer
}

// inferErr returns the refusal code at the place prefix followed by ptr.
func inferErr(code, prefix, ptr string) *InferError {
	return &InferError{Code: code, Pointer: openapi.ClipPointer(prefix + ptr)}
}

// maxCalloutDepth is the deepest nesting of a sample (S14: 15 levels). Each
// object and each array is one level and the outermost one is level 1, as
// openapi counts depth; a scalar adds none. So 15 nested objects, the
// innermost holding a scalar, are accepted, and a 16th object or array
// inside them is refused (depth).
const maxCalloutDepth = 15

// calloutMethods maps the methods of an HTTP Callout to their path item key.
var calloutMethods = map[string]string{
	"GET": "get", "POST": "post", "PUT": "put", "PATCH": "patch", "DELETE": "delete",
}

// CalloutOperationName returns the operation name Build gives the HTTP
// Callout labelled label: the encoded label, the key of its Active entry.
func CalloutOperationName(label string) string {
	return encodeName(label)
}

// Infer checks the form f and returns the native OpenAPI 3.2 document of its
// one operation, as JSON: "openapi" 3.2.0, "info" with the label as title
// and the version "1" (assumed), no servers, and the path with the method's
// operation. The operation has the label as operationId; the path variables
// and query inputs as parameters; the request sample's schema as a required
// application/json requestBody; and the response sample's schema as the
// application/json content of the response "2XX". No sample value (example
// or default) enters the document.
//
// Inference: an object is an inline object schema with its properties in
// sample order and none required (assumed); an array has the items of its
// first element, and every other element must infer the same type and
// format (an object or array is compared by kind only, so later elements
// may hold other fields; assumed), else mixed-array; an empty array has
// string items (assumed); a string is string; a number without fraction or
// exponent is integer int32 when it fits, else number with no format
// (assumed); one with a fraction or exponent is number double; true and
// false are boolean; null is string (assumed). A whole body of "" is
// refused (body-empty, S14), and so is a body nested deeper than
// maxCalloutDepth, invalid JSON or UTF-8 (json), and two property names of
// one object whose flow names are equal ignoring case, or an empty one
// (property-name).
//
// Infer then converts the document and builds its model as Build does for
// Registration{Name: f.Service, ProviderType: "SchemaInferred"}; the first
// blocker, such as a type name over 255 characters, is refused with its own
// code at "document" and its pointer.
func Infer(f CalloutForm) ([]byte, error) {
	if !validService(f.Service) {
		return nil, inferErr(InferServiceName, "service", "")
	}
	if strings.TrimSpace(f.Label) == "" || !utf8.ValidString(f.Label) {
		return nil, inferErr(InferLabel, "label", "")
	}
	method, ok := calloutMethods[f.Method]
	if !ok {
		return nil, inferErr(InferMethod, "method", "")
	}
	hasBody := len(bytes.TrimSpace(f.RequestSample)) > 0
	if hasBody && method == "get" {
		return nil, inferErr(InferGetBody, "request", "")
	}
	// names holds the flow name of each input, in lower case.
	names := make(map[string]bool)
	if hasBody {
		names["body"] = true
	}
	vars, ok := pathVariables(f.Path, names)
	if !ok {
		return nil, inferErr(InferPath, "path", "")
	}
	if err := checkQuery(f.Query, names); err != nil {
		return nil, err
	}
	in := &inferrer{places: make(map[string]*inferred)}
	var req *inferred
	if hasBody {
		s, err := in.sample("request", f.RequestSample)
		if err != nil {
			return nil, err
		}
		req = s
	}
	if len(bytes.TrimSpace(f.ResponseSample)) == 0 {
		return nil, inferErr(InferNoResponse, "response", "")
	}
	resp, err := in.sample("response", f.ResponseSample)
	if err != nil {
		return nil, err
	}
	if err := in.override(f.Overrides); err != nil {
		return nil, err
	}
	doc, err := json.Marshal(calloutDocument(f, method, vars, req, resp))
	if err != nil {
		return nil, inferErr(InferDocument, "document", "")
	}
	if err := checkInferred(f, doc); err != nil {
		return nil, err
	}
	return doc, nil
}

// validService reports whether s is an ASCII letter followed by ASCII
// letters and digits.
func validService(s string) bool {
	if s == "" || !isLetter(s[0]) {
		return false
	}
	for i := 1; i < len(s); i++ {
		if !isLetter(s[i]) && !isDigit(s[i]) {
			return false
		}
	}
	return true
}

// isLetter reports whether c is an ASCII letter.
func isLetter(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }

// isDigit reports whether c is an ASCII digit.
func isDigit(c byte) bool { return c >= '0' && c <= '9' }

// isWord reports whether c is a letter, a digit or "_".
func isWord(c byte) bool { return isLetter(c) || isDigit(c) || c == '_' }

// pathVariables returns the variables of path in order, or false when the
// path breaks the rules of CalloutForm.Path or a variable's flow name is in
// names ignoring case; each variable's flow name is added to names.
func pathVariables(path string, names map[string]bool) ([]string, bool) {
	if !strings.HasPrefix(path, "/") {
		return nil, false
	}
	var vars []string
	for i := 0; i < len(path); {
		c := path[i]
		switch {
		case c == '{':
			end := strings.IndexByte(path[i+1:], '}')
			if end <= 0 {
				return nil, false
			}
			name := path[i+1 : i+1+end]
			for j := 0; j < len(name); j++ {
				if !isWord(name[j]) {
					return nil, false
				}
			}
			flow := strings.ToLower(encodeName(name))
			if names[flow] {
				return nil, false
			}
			names[flow] = true
			vars = append(vars, name)
			i += end + 2
		case c == '/' || isWord(c):
			i++
		default:
			return nil, false
		}
	}
	return vars, true
}

// checkQuery refuses a query input with no name, a name that is not UTF-8,
// a type not offered, or a flow name in names ignoring case; each flow name
// is added to names.
func checkQuery(query []QueryParam, names map[string]bool) error {
	for i, q := range query {
		_, known := calloutScalar(q.Type)
		flow := strings.ToLower(encodeName(q.Name))
		if q.Name == "" || !utf8.ValidString(q.Name) || !known || names[flow] {
			return inferErr(InferQuery, "query/", strconv.Itoa(i))
		}
		names[flow] = true
	}
	return nil
}
