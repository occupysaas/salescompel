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

// Error returns "openapi: <code>", followed by " at <pointer>" when the
// pointer is not the root.
func (e *Error) Error() string {
	if e.Pointer == "" {
		return "openapi: " + string(e.Code)
	}
	return "openapi: " + string(e.Code) + " at " + e.Pointer
}
