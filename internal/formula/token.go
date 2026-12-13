package formula

// Pos is a one-based line and character column.
type Pos struct{ Line, Col int }
type tokenKind uint8

const (
	end tokenKind = iota
	invalid
	number
	quoted
	identifier
	operator
	punctuation
)

type token struct {
	kind tokenKind
	text string
	pos  Pos
}
