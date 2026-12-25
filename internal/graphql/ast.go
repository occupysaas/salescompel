// Package graphql is a small GraphQL read-side engine: a lexer, a parser, a
// typed schema and an executor with introspection. It has no database or
// metadata dependency, so the API layer owns what the schema means.
package graphql

// Pos is a 1-based line and column in the request document.
type Pos struct {
	Line   int
	Column int
}

// OperationType is the kind of an operation definition.
type OperationType string

const (
	Query        OperationType = "query"
	Mutation     OperationType = "mutation"
	Subscription OperationType = "subscription"
)

// Document is one parsed request: its operations and fragments.
type Document struct {
	Operations []*Operation
	Fragments  map[string]*FragmentDefinition
}

// Operation is one operation definition. An anonymous shorthand query has an
// empty Name.
type Operation struct {
	Type       OperationType
	Name       string
	Variables  []*VariableDefinition
	Directives []*Directive
	Selections []Selection
	Pos        Pos
}

// VariableDefinition declares one operation variable, e.g. $first: Int = 10.
type VariableDefinition struct {
	Name       string
	Type       *TypeNode
	Default    Value
	Directives []*Directive
	Pos        Pos
}

// TypeNode is a written type: Name, wrapped in lists and non-null marks.
type TypeNode struct {
	Name    string
	Elem    *TypeNode // non-nil when this is a list of Elem
	NonNull bool
}

// Selection is a field, a fragment spread or an inline fragment.
type Selection interface{ selectionNode() }

// Field selects one field, optionally aliased, with arguments.
type Field struct {
	Alias      string
	Name       string
	Arguments  []*Argument
	Directives []*Directive
	Selections []Selection
	Pos        Pos
}

// ResponseKey is the alias when set, otherwise the field name.
func (f *Field) ResponseKey() string {
	if f.Alias != "" {
		return f.Alias
	}
	return f.Name
}

// FragmentSpread refers to a named fragment.
type FragmentSpread struct {
	Name       string
	Directives []*Directive
	Pos        Pos
}

// InlineFragment is a selection set with an optional type condition.
type InlineFragment struct {
	TypeCondition string
	Directives    []*Directive
	Selections    []Selection
	Pos           Pos
}

// FragmentDefinition is a named reusable selection set.
type FragmentDefinition struct {
	Name          string
	TypeCondition string
	Directives    []*Directive
	Selections    []Selection
	Pos           Pos
}

func (*Field) selectionNode()          {}
func (*FragmentSpread) selectionNode() {}
func (*InlineFragment) selectionNode() {}

// Argument is one written argument.
type Argument struct {
	Name  string
	Value Value
	Pos   Pos
}

// Directive is one written directive such as @include(if: true).
type Directive struct {
	Name      string
	Arguments []*Argument
	Pos       Pos
}

// Value is an input value written in the document or a variable reference.
type Value interface{ valueNode() }

// Variable is a $name reference.
type Variable struct {
	Name string
	Pos  Pos
}

// IntValue is a written integer, kept as its source text.
type IntValue struct {
	Raw string
	Pos Pos
}

// FloatValue is a written float, kept as its source text.
type FloatValue struct {
	Raw string
	Pos Pos
}

// StringValue is a written string, already unescaped.
type StringValue struct {
	Text string
	Pos  Pos
}

// BooleanValue is a written true or false.
type BooleanValue struct {
	Value bool
	Pos   Pos
}

// NullValue is a written null.
type NullValue struct{ Pos Pos }

// EnumValue is a written bare name used as a value.
type EnumValue struct {
	Name string
	Pos  Pos
}

// ListValue is a written list.
type ListValue struct {
	Values []Value
	Pos    Pos
}

// ObjectValue is a written input object.
type ObjectValue struct {
	Fields []*ObjectField
	Pos    Pos
}

// ObjectField is one member of a written input object.
type ObjectField struct {
	Name  string
	Value Value
	Pos   Pos
}

func (*Variable) valueNode()     {}
func (*IntValue) valueNode()     {}
func (*FloatValue) valueNode()   {}
func (*StringValue) valueNode()  {}
func (*BooleanValue) valueNode() {}
func (*NullValue) valueNode()    {}
func (*EnumValue) valueNode()    {}
func (*ListValue) valueNode()    {}
func (*ObjectValue) valueNode()  {}
