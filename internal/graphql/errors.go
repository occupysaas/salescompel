package graphql

import "fmt"

// SyntaxError is a lexer or parser error with its document position.
type SyntaxError struct {
	Pos     Pos
	Message string
}

func (e *SyntaxError) Error() string {
	return fmt.Sprintf("syntax error at %d:%d: %s", e.Pos.Line, e.Pos.Column, e.Message)
}

// Location is a document position in a response error.
type Location struct {
	Line   int `json:"line"`
	Column int `json:"column"`
}

// Error is one entry of the response's errors list.
type Error struct {
	Message    string         `json:"message"`
	Locations  []Location     `json:"locations,omitempty"`
	Path       []any          `json:"path,omitempty"`
	Extensions map[string]any `json:"extensions,omitempty"`
}

func (e *Error) Error() string { return e.Message }

// Coded is an error that carries a GraphQL extensions map, such as a
// Salesforce error code. The executor copies it into the response error.
type Coded interface {
	error
	Extensions() map[string]any
}

func errorAt(pos Pos, message string) *Error {
	return &Error{Message: message, Locations: []Location{{Line: pos.Line, Column: pos.Column}}}
}

// Response is the executed result: data (nil for a request error) and errors.
type Response struct {
	Data   any      `json:"data"`
	Errors []*Error `json:"errors,omitempty"`
}
