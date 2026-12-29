package openapi

import (
	"strings"
	"unicode/utf8"
)

// Code names why a document was refused.
type Code string

// The codes of the readers.
const (
	CodeSyntax       Code = "syntax"
	CodeDepth        Code = "depth"
	CodeNodes        Code = "nodes"
	CodeDuplicateKey Code = "duplicate-key"
	CodeYAMLTag      Code = "yaml-tag"
	CodeSize         Code = "size"
)

// The codes of Read and of the reference check.
const (
	// CodeEncoding refuses a document that is not valid UTF-8.
	CodeEncoding Code = "encoding"
	// CodeVersion refuses a document whose version is missing, given twice or
	// not one of 2.0, 3.0.x and 3.2.x.
	CodeVersion Code = "version"
	// CodeExternalRef refuses a reference that is not a local "#" pointer.
	CodeExternalRef Code = "external-ref"
	// CodeRefMissing refuses a local reference whose target does not exist.
	CodeRefMissing Code = "ref-missing"
	// CodeRefCycle refuses a loop of references that never passes through a
	// named schema, or that never reaches a schema at all.
	CodeRefCycle Code = "ref-cycle"
)

// The codes of conversion blockers. A blocker refuses one place of a document
// that converted; conversion goes on past it, so every blocker is reported.
const (
	// CodeRefTarget refuses a local reference whose target conversion moves,
	// reshapes or copies unchecked, so the reference could point somewhere
	// else or carry content no check saw. A 2.0 document may name a whole
	// definition or a schema below one, a whole parameter or a whole
	// response, and no path item by reference. A 3.x reference must name a
	// place walked as its own kind: a schema under /components/schemas, a
	// whole component of its section, or a path item under /paths.
	CodeRefTarget Code = "ref-target"
	// CodeCollectionFormat refuses an array parameter or header whose
	// collectionFormat has no 3.x style in its place.
	CodeCollectionFormat Code = "collection-format"
	// CodeKeyword refuses a keyword, or a value of one, that has no
	// conversion: an unknown parameter location, a body and form parameters
	// in one operation, or a key of a 3.x document outside the vocabulary
	// External Services takes.
	CodeKeyword Code = "keyword"
	// CodeBinary refuses binary content: a file parameter or a form body that
	// only multipart/form-data may carry; in the common pass, a schema of
	// format binary (at "format") and application/octet-stream content (at its
	// media type), which a service binding never lifts.
	CodeBinary Code = "binary"
	// CodeServerVariable refuses a server URL that holds a variable.
	CodeServerVariable Code = "server-variable"
	// CodeOperationServers refuses servers given on a path item or an
	// operation.
	CodeOperationServers Code = "operation-servers"
	// CodeParameterContent refuses a parameter given by media type (content)
	// rather than by schema.
	CodeParameterContent Code = "parameter-content"
)

// The codes of the common pass, which checks the converted 3.2 document
// whatever the source's version. Its blockers point into that document.
const (
	// CodeComposition refuses allOf, oneOf and anyOf, at the keyword.
	CodeComposition Code = "composition"
	// CodeDiscriminator refuses a discriminator, at the keyword.
	CodeDiscriminator Code = "discriminator"
	// CodeCallback refuses the callbacks of an operation, and each entry of
	// components/callbacks.
	CodeCallback Code = "callback"
	// CodeAnyType refuses a schema that has no type and no composition or not
	// keyword, at that schema. A reference is followed to its target, and an
	// untyped target is refused once, at the target; additionalProperties of
	// true or of a schema without a type is not refused.
	CodeAnyType Code = "any-type"
	// CodeNot refuses the not keyword.
	CodeNot Code = "not"
	// CodeCookieParameter refuses a parameter in a cookie.
	CodeCookieParameter Code = "cookie-parameter"
	// CodeGetBody refuses a request body on a GET operation.
	CodeGetBody Code = "get-body"
	// CodeMediaType refuses request or response content whose media type is
	// neither supported (application/json, a +json suffix type, text/plain,
	// application/x-www-form-urlencoded) nor mapped to one of the three by the
	// service binding.
	CodeMediaType Code = "media-type"
)

// The codes of the External Services model (internal/extsvc), which reads the
// converted 3.2 document. Its blockers point into that document.
const (
	// CodeOperationName refuses an operation whose flow name equals an earlier
	// operation's, ignoring case, at the second operation.
	CodeOperationName Code = "operation-name"
	// CodeTypeNameLength refuses a schema whose Apex-defined type name would
	// be longer than 255 characters, at that schema.
	CodeTypeNameLength Code = "type-name-length"
	// CodeTypeName refuses a schema whose Apex-defined type name equals,
	// ignoring case, the name of another schema's type, at the second schema:
	// Apex class names ignore case.
	CodeTypeName Code = "type-name"
	// CodePropertyName refuses a property whose flow name equals, ignoring
	// case, an earlier property's of the same object schema, at the second
	// property: a flow can't tell the fields apart.
	CodePropertyName Code = "property-name"
	// CodeInputName refuses a parameter, a request body or a form property
	// whose flow name equals, ignoring case, an earlier input's of the same
	// operation, at the later one: a flow would give both one value.
	CodeInputName Code = "input-name"
)

// maxErrorPointer is the most bytes of a pointer an Error keeps.
const maxErrorPointer = 1024

// Error is a refusal with its code and the JSON pointer of the node it
// concerns. It never holds a value of the document; keys appear only as part
// of the pointer. A pointer longer than 1024 bytes is cut at a character
// boundary to at most 1024 bytes and ends in "…", so it is not an exact
// pointer; Node.Pointer always is.
type Error struct {
	Code    Code
	Pointer string
}

// errorAt returns the refusal of the child of parent at token (nil and "" for
// the root). It writes no more of the pointer than the Error keeps, so a long
// key costs no more than maxErrorPointer bytes here.
func errorAt(code Code, parent *Node, token string) *Error {
	if parent == nil {
		return &Error{Code: code}
	}
	tokens := []string{token}
	for p := parent; p.parent != nil; p = p.parent {
		tokens = append(tokens, p.token)
	}
	var b strings.Builder
	for i := len(tokens) - 1; i >= 0 && b.Len() <= maxErrorPointer; i-- {
		b.WriteByte('/')
		tok := tokens[i]
		for j := 0; j < len(tok) && b.Len() <= maxErrorPointer; j++ {
			switch tok[j] {
			case '~':
				b.WriteString("~0")
			case '/':
				b.WriteString("~1")
			default:
				b.WriteByte(tok[j])
			}
		}
	}
	s := b.String()
	if len(s) <= maxErrorPointer {
		return &Error{Code: code, Pointer: s}
	}
	cut := maxErrorPointer
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return &Error{Code: code, Pointer: s[:cut] + "…"}
}

// clippedPointer returns the pointer of the child of parent at token (nil and
// "" for the root), cut as an Error's pointer is.
func clippedPointer(parent *Node, token string) string {
	return errorAt("", parent, token).Pointer
}

// Error returns "openapi: <code>", followed by " at <pointer>" when the
// pointer is not the root.
func (e *Error) Error() string {
	if e.Pointer == "" {
		return "openapi: " + string(e.Code)
	}
	return "openapi: " + string(e.Code) + " at " + e.Pointer
}
