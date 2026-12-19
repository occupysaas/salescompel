package formula

type Node interface{ Pos() Pos }
type location struct{ at Pos }

func (l location) Pos() Pos { return l.at }

type Number struct {
	location
	Text string
}
type String struct {
	location
	Value string
}
type Bool struct {
	location
	Value bool
}
type Null struct{ location }
type Ref struct {
	location
	Parts []string
}

// Global is a $Name.Field reference; Parts holds the names after the $.
type Global struct {
	location
	Parts []string
}
type Call struct {
	location
	Name string
	Args []Node
}
type Unary struct {
	location
	Op string
	X  Node
}
type Binary struct {
	location
	Op   string
	L, R Node
}
